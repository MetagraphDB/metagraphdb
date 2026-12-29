package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math/bits"

	"github.com/cockroachdb/pebble"
)

// Track offsets into the immutable local batch, without copying keys. Only
// identical keys can make an earlier mutation redundant. Fall back to the
// original encoding if memory or probe limits would be exceeded. Validation
// in the encoder still applies to every entry, even a skipped one.
func redundantMutations(b *pebble.Batch) []bool {
	const maxEntries = 64 << 10
	n := int(b.Count())
	if n < 2 || n > maxEntries {
		return nil
	}
	type slot struct {
		remaining uint32
		index     uint32
	}
	var small [128]slot
	slots := small[:]
	if n > len(small)/2 {
		slots = make([]slot, 1<<bits.Len(uint(2*n-1)))
	}
	var skip []bool
	all := b.Reader()
	rd := all
	for i := 0; len(rd) > 0; i++ {
		remaining := len(rd)
		_, key, _, ok, err := rd.Next()
		if !ok || err != nil || i >= n {
			return nil
		}
		bucket := int(crc32.ChecksumIEEE(key)) & (len(slots) - 1)
		for probes := 0; ; probes++ {
			if probes == 32 {
				return nil
			}
			entry := &slots[bucket]
			if entry.remaining != 0 {
				prev := all[len(all)-int(entry.remaining):]
				_, other, _, _, _ := prev.Next() // already decoded in this pass
				if !bytes.Equal(key, other) {
					bucket = (bucket + 1) & (len(slots) - 1)
					continue
				}
				if skip == nil {
					skip = make([]bool, n)
				}
				skip[entry.index] = true
			}
			*entry = slot{remaining: uint32(remaining), index: uint32(i)}
			break
		}
	}
	return skip
}

func (r *Replication) encodeBatch(b *pebble.Batch) ([]byte, error) {
	if b.Len() > maxTransactionBytes {
		return nil, ErrReplicationSize
	}
	skip := redundantMutations(b)
	capacity := b.Len()
	if skip != nil || r.attributeDeltas {
		capacity = min(capacity, 4096)
	}
	out := make([]byte, 0, capacity)
	rd := b.Reader()
	for i := 0; len(rd) != 0; i++ {
		kind, k, v, ok, err := rd.Next()
		if err != nil {
			return nil, err
		}
		if !ok || !graphKey(k) || (kind != pebble.InternalKeyKindSet && kind != pebble.InternalKeyKindDelete) {
			return nil, ErrBadReplicationData
		}
		if skip != nil && skip[i] {
			continue
		}
		if r.attributeDeltas && k[0] == PebbleAttributes && len(v) >= minDeltaBytes {
			delta, err := r.db.attributeDelta(out, k, v)
			if err != nil {
				return nil, err
			}
			if delta != nil {
				out = delta
				continue
			}
		}
		out = appendMutation(out, k, v, kind == pebble.InternalKeyKindDelete)
	}
	if len(out) > maxTransactionBytes {
		return nil, ErrReplicationSize
	}
	return out, nil
}

// Replication v2 only. Attribute records have a 32-byte header followed by
// their name and value. Replacing the first bytes is valid for any byte
// sequence with the same suffix, independent of the attribute's logical type.
// The reserved length cannot collide with a legal v1 mutation.
const (
	attributeDeltaTag = maxTransactionBytes + 2
	minDeltaBytes     = 4096
	deltaPrefix       = 32
)

// Every participant still owns its exclusive physical key locks, so a key
// cannot have changed in a preceding transaction of the same commit group.
// Both encoder and receiver use the state *before* this transaction.
func (db *PebbleDB) attributeDelta(out, key, value []byte) ([]byte, error) {
	prev, closer, err := db.handle.Get(key)
	if errors.Is(err, pebble.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	match := len(prev) == len(value) && bytes.Equal(prev[deltaPrefix:], value[deltaPrefix:])
	if err := closer.Close(); err != nil || !match {
		return nil, err
	}
	out = binary.AppendUvarint(out, uint64(len(key)))
	out = append(out, key...)
	out = binary.AppendUvarint(out, attributeDeltaTag)
	out = append(out, value[:deltaPrefix]...)
	digest := sha256.Sum256(value)
	return append(out, digest[:]...), nil
}

func (db *PebbleDB) applyAttributeDelta(in io.Reader, b *pebble.Batch, key []byte) error {
	var patch [deltaPrefix + sha256.Size]byte
	if _, err := io.ReadFull(in, patch[:]); err != nil {
		return err
	}
	prev, closer, err := db.handle.Get(key)
	if errors.Is(err, pebble.ErrNotFound) {
		return ErrBadReplicationData
	}
	if err != nil {
		return err
	}
	if len(prev) < minDeltaBytes || len(prev) > maxTransactionBytes-b.Len() {
		return errors.Join(ErrBadReplicationData, closer.Close())
	}
	value := bytes.Clone(prev)
	if err := closer.Close(); err != nil {
		return err
	}
	copy(value, patch[:deltaPrefix])
	digest := sha256.Sum256(value)
	if !bytes.Equal(digest[:], patch[deltaPrefix:]) {
		return ErrBadReplicationData
	}
	return b.Set(key, value, nil)
}
