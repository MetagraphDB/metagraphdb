package storage

import (
	"context"
	"encoding/binary"
)

// PebbleStore addresses one namespace in a database view.
type PebbleStore struct {
	view  *PebbleView
	space byte
}

func NewPebbleStore(view *PebbleView, space byte) *PebbleStore {
	return &PebbleStore{view: view, space: space}
}

func recordKey(id uint64) []byte {
	return binary.LittleEndian.AppendUint64(nil, id)
}

func RecordID(key []byte) uint64 { return binary.LittleEndian.Uint64(key) }

func (s *PebbleStore) Put(record Record) error {
	key, ok := s.entityKeys().appendKey(nil, record.id)
	if !ok {
		return s.view.fail(ErrInvalidRecordKey)
	}
	return s.PutBytes(key, record.data)
}

func (s *PebbleStore) Get(id uint64) (*Record, error) {
	key, ok := s.entityKeys().appendKey(nil, id)
	if !ok {
		return nil, ErrKeyNotFound
	}
	value, err := s.GetBytes(key)
	if err != nil {
		return nil, err
	}
	return NewRecord(id, value), nil
}

func (s *PebbleStore) Delete(id uint64) error {
	key, ok := s.entityKeys().appendKey(nil, id)
	if !ok {
		return nil
	}
	return s.DeleteBytes(key)
}

func (s *PebbleStore) Has(id uint64) bool {
	key, ok := s.entityKeys().appendKey(nil, id)
	return ok && s.HasBytes(key)
}

func (s *PebbleStore) Iter() *StoreIterator {
	iter, err := s.pebbleIter(nil)
	return &StoreIterator{pebble: iter, first: true, space: s.space, entityKeys: s.entityKeys(), err: err}
}

func (s *PebbleStore) PutBytes(key, value []byte) error {
	if s.view.owner != nil {
		return s.view.owner.WithView(context.Background(), true, func(view *PebbleView) error {
			return NewPebbleStore(view, s.space).PutBytes(key, value)
		})
	}
	if s.usesBlocks() {
		return s.blockChange(key, true)
	}
	if s.space == PebbleAttributes && len(value) > s.view.attributeRecordLimit {
		return s.view.fail(&AttributeRecordSizeError{Size: len(value), Limit: s.view.attributeRecordLimit})
	}
	return s.pebblePut(key, value)
}

func (s *PebbleStore) GetBytes(key []byte) ([]byte, error) {
	if db := s.DirectDB(); db != nil {
		var data []byte
		err := db.WithView(context.Background(), false, func(v *PebbleView) error {
			var err error
			data, err = NewPebbleStore(v, s.space).GetBytes(key)
			return err
		})
		return data, err
	}
	if s.usesBlocks() {
		return s.blockGet(key)
	}
	return s.pebbleGet(key)
}

func (s *PebbleStore) HasBytes(key []byte) bool {
	_, err := s.GetBytes(key)
	return err == nil
}

func (s *PebbleStore) DeleteBytes(key []byte) error {
	if s.view.owner != nil {
		return s.view.owner.WithView(context.Background(), true, func(view *PebbleView) error {
			return NewPebbleStore(view, s.space).DeleteBytes(key)
		})
	}
	if s.usesBlocks() {
		return s.blockChange(key, false)
	}
	return s.pebbleDelete(key)
}

// PutOwned serializes changes to an attribute chain or fragment assignment
// with mutations of its owner, including through other repositories.
func (s *PebbleStore) PutOwned(record Record, owner uint64) error {
	if owner == 0 {
		return s.Put(record)
	}
	if db := s.DirectDB(); db != nil {
		return db.WithView(context.Background(), true, func(v *PebbleView) error {
			return NewPebbleStore(v, s.space).PutOwned(record, owner)
		})
	}
	if err := s.view.LockEntity(owner, true); err != nil {
		return err
	}
	return s.Put(record)
}
