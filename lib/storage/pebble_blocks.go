package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sort"

	"github.com/cockroachdb/pebble"
)

// Limit the number of unflushed values held alongside the indexed batch.
const maxPendingMemberBlocks = 128

type memberBlockKey struct {
	space byte
	block [16]byte
}

var ErrInvalidMemberIndex = errors.New("invalid Pebble member index")

func (s *PebbleStore) usesBlocks() bool {
	if !s.view.blocks {
		return false
	}
	switch s.space {
	case PebbleEdgesFrom, PebbleEdgesTo, PebbleFragmentNodes, PebbleFragmentEdges:
		return true
	default:
		return false
	}
}

// Each block is addressed by (owner, member ID >> 16). The low 16 bits
// of each member ID are stored in ascending order inside the block.
func blockAddress(key []byte) ([16]byte, uint16) {
	var block [16]byte
	copy(block[:8], key[:8])
	member := binary.BigEndian.Uint64(key[8:])
	binary.BigEndian.PutUint64(block[8:], member>>16)
	return block, uint16(member)
}

func (s *PebbleStore) readBlock(key memberBlockKey) ([]byte, error) {
	if data, dirty := s.view.memberBlocks[key]; dirty {
		return data, s.view.useWork()
	}
	data, err := s.pebbleGet(key.block[:])
	if errors.Is(err, ErrKeyNotFound) {
		return nil, nil
	}
	if err == nil && (len(data)%2 != 0 || len(data) > 2<<16) {
		err = s.view.fail(ErrInvalidMemberIndex)
	}
	return data, err
}

func blockIndex(data []byte, suffix uint16) (int, bool) {
	offset := 2 * sort.Search(len(data)/2, func(i int) bool {
		return binary.BigEndian.Uint16(data[2*i:]) >= suffix
	})
	return offset, offset < len(data) && binary.BigEndian.Uint16(data[offset:]) == suffix
}

func (s *PebbleStore) blockGet(key []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, s.view.fail(errors.New("invalid Pebble member key"))
	}
	block, suffix := blockAddress(key)
	data, err := s.readBlock(memberBlockKey{s.space, block})
	if err != nil {
		return nil, err
	}
	if _, found := blockIndex(data, suffix); !found {
		return nil, ErrKeyNotFound
	}
	return []byte{1}, nil
}

func (s *PebbleStore) blockChange(key []byte, add bool) error {
	if len(key) != 16 {
		return s.view.fail(errors.New("invalid Pebble member key"))
	}
	block, suffix := blockAddress(key)
	if err := s.lock(block[:], exclusive); err != nil {
		return err
	}
	blockKey := memberBlockKey{s.space, block}
	data, err := s.readBlock(blockKey)
	if err != nil {
		return err
	}
	offset, found := blockIndex(data, suffix)
	if add == found {
		return nil
	}
	if err := s.view.useWork(); err != nil {
		return err
	}
	if s.view.batch == nil {
		return s.view.fail(errors.New("write outside Pebble write request"))
	}
	if _, dirty := s.view.memberBlocks[blockKey]; !dirty && len(s.view.memberBlocks) == maxPendingMemberBlocks {
		if err := s.view.flushMemberBlocks(0, nil); err != nil {
			return err
		}
	}
	if add {
		data = append(data, 0, 0)
		copy(data[offset+2:], data[offset:])
		binary.BigEndian.PutUint16(data[offset:], suffix)
	} else {
		copy(data[offset:], data[offset+2:])
		data = data[:len(data)-2]
	}
	if s.view.memberBlocks == nil {
		s.view.memberBlocks = make(map[memberBlockKey][]byte)
	}
	s.view.memberBlocks[blockKey] = data
	return nil
}

// Flush only the blocks an iterator may see. At commit, flush all namespaces.
// The work was charged when the logical mutations were made.
func (v *PebbleView) flushMemberBlocks(space byte, prefix []byte) error {
	for key, data := range v.memberBlocks {
		if space != 0 && (key.space != space || !bytes.HasPrefix(key.block[:], prefix)) {
			continue
		}
		var physical [17]byte
		physical[0] = key.space
		copy(physical[1:], key.block[:])
		var err error
		if len(data) == 0 {
			err = v.batch.Delete(physical[:], nil)
		} else {
			err = v.batch.Set(physical[:], data, nil)
		}
		if err != nil {
			return v.fail(err)
		}
		delete(v.memberBlocks, key)
	}
	return nil
}

// SnapshotMemberCheck reads membership for a fixed owner and caches one validated block.
// The returned check belongs to one iterator and may not be called concurrently.
func (s *PebbleStore) SnapshotMemberCheck(owner uint64) (func(uint64) (bool, error), error) {
	if !s.view.IsSnapshot() {
		return nil, errors.New("member check requires a snapshot")
	}
	var previous [16]byte
	var cached []byte
	loaded := false
	var key [16]byte
	binary.BigEndian.PutUint64(key[:8], owner)
	blocked := s.usesBlocks()
	return func(member uint64) (bool, error) {
		binary.BigEndian.PutUint64(key[8:], member)
		if !blocked {
			_, err := s.pebbleGet(key[:])
			if errors.Is(err, ErrKeyNotFound) {
				return false, nil
			}
			return err == nil, err
		}
		block, suffix := blockAddress(key[:])
		if !loaded || block != previous {
			data, err := s.pebbleGet(block[:])
			if err != nil && !errors.Is(err, ErrKeyNotFound) {
				return false, err
			}
			if err == nil && !validMemberBlock(data) {
				return false, s.view.fail(ErrInvalidMemberIndex)
			}
			previous, cached, loaded = block, data, true
		}
		_, found := blockIndex(cached, suffix)
		return found, nil
	}, nil
}

func validMemberBlock(data []byte) bool {
	if len(data) == 0 || len(data)%2 != 0 || len(data) > 2<<16 {
		return false
	}
	previous := binary.BigEndian.Uint16(data)
	for offset := 2; offset < len(data); offset += 2 {
		current := binary.BigEndian.Uint16(data[offset:])
		if current <= previous {
			return false
		}
		previous = current
	}
	return true
}

// PebbleMemberIDs reads an adjacency or membership index in either layout.
func (s *PebbleStore) PebbleMemberIDs(parent uint64) ([]uint64, error) {
	ids := make([]uint64, 0, 8)
	if err := s.visitMemberIDs(parent, s.view.checkWork != nil, func(id uint64) error {
		ids = append(ids, id)
		return nil
	}); err != nil {
		return nil, err
	}
	return ids, nil
}

// VisitMemberIDs validates one index prefix and stops on the first error.
func (s *PebbleStore) VisitMemberIDs(parent uint64, visit func(uint64) error) error {
	return s.visitMemberIDs(parent, true, visit)
}

func (s *PebbleStore) visitMemberIDs(parent uint64, strict bool, visit func(uint64) error) error {
	if err := s.view.useWork(); err != nil {
		return err
	}
	prefix := binary.BigEndian.AppendUint64(nil, parent)
	it, err := s.pebbleIter(prefix)
	if err != nil {
		return s.view.fail(err)
	}
	defer it.Close()
	return s.scanMemberIDs(it.Iterator, it.First(), nil, strict, visit)
}

// VisitMemberIDs reuses the iterator to scan one index prefix within a snapshot.
func (r *RecordBatchReader) VisitMemberIDs(parent uint64, visit func(uint64) error) error {
	s := r.store
	if err := s.view.useWork(); err != nil {
		return err
	}
	if r.iter == nil {
		var err error
		r.iter, err = s.pebbleIter(nil)
		if err != nil {
			return s.view.fail(err)
		}
	}
	var prefix [9]byte
	prefix[0] = s.space
	binary.BigEndian.PutUint64(prefix[1:], parent)
	return s.scanMemberIDs(r.iter.Iterator, r.iter.SeekGE(prefix[:]), prefix[:], true, visit)
}

func (s *PebbleStore) scanMemberIDs(it *pebble.Iterator, ok bool, prefix []byte, strict bool, visit func(uint64) error) error {
	blocked := s.usesBlocks()
	for ; ok; ok = it.Next() {
		key := it.Key()
		if !bytes.HasPrefix(key, prefix) {
			return nil
		}
		if len(key) != 17 {
			return s.view.fail(ErrInvalidMemberIndex)
		}
		id := binary.BigEndian.Uint64(key[9:])
		if !blocked {
			if err := s.view.useWork(); err != nil {
				return err
			}
			if err := visit(id); err != nil {
				return err
			}
			continue
		}
		data, err := it.ValueAndErr()
		if err != nil {
			return s.view.fail(err)
		}
		if len(data)%2 != 0 || len(data) > 2<<16 || id > ^uint64(0)>>16 || (strict && len(data) == 0) {
			return s.view.fail(ErrInvalidMemberIndex)
		}
		var previous uint16
		for offset := 0; offset < len(data); offset += 2 {
			if err := s.view.useWork(); err != nil {
				return err
			}
			suffix := binary.BigEndian.Uint16(data[offset:])
			if strict && offset != 0 && suffix <= previous {
				return s.view.fail(ErrInvalidMemberIndex)
			}
			previous = suffix
			if err := visit(id<<16 | uint64(suffix)); err != nil {
				return err
			}
		}
	}
	return s.view.fail(it.Error())
}
