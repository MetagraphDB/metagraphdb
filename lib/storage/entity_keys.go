package storage

import (
	"bytes"
	"encoding/binary"
	"errors"

	"metagraph-db/lib/db/graphid"
)

var ErrInvalidRecordKey = errors.New("invalid entity_id record key")

// Each primary namespace supplies the type, and its layout marker supplies the
// machine ID. Only the entity number is stored in the ordered key.
type entityKeys struct {
	kind    graphid.EntityType
	machine uint8
}

func (s *PebbleStore) entityKeys() entityKeys {
	var kind graphid.EntityType
	switch s.space {
	case PebbleNodes:
		kind = graphid.ENTITY_TYPE_NODE
	case PebbleEdges:
		kind = graphid.ENTITY_TYPE_EDGE
	case PebbleFragments:
		kind = graphid.ENTITY_TYPE_FRAGMENT
	case PebbleAttributes:
		kind = graphid.ENTITY_TYPE_ATTRIBUTE
	}
	return entityKeys{kind: kind, machine: s.view.entityKeyMachineID}
}

func (k entityKeys) enabled() bool { return k.kind != 0 && k.machine != 0 }

func (k entityKeys) appendKey(dst []byte, id uint64) ([]byte, bool) {
	if !k.enabled() {
		return binary.LittleEndian.AppendUint64(dst, id), true
	}
	number := uint32(id >> graphid.EntityIdOffsetLeft)
	if id>>graphid.EntityTypeOffsetLeft != uint64(k.kind) || uint8(id) != k.machine ||
		number == 0 || number == uint32(graphid.MaxEntityId) {
		return nil, false
	}
	return binary.BigEndian.AppendUint32(dst, number), true
}

func (k entityKeys) decode(key []byte) (uint64, bool) {
	if len(key) != 4 {
		return 0, false
	}
	number := binary.BigEndian.Uint32(key)
	if number == 0 || number == uint32(graphid.MaxEntityId) {
		return 0, false
	}
	return uint64(k.kind)<<graphid.EntityTypeOffsetLeft | uint64(number)<<graphid.EntityIdOffsetLeft | uint64(k.machine), true
}

func (v *PebbleView) EntityIDKeys() bool { return v.entityKeyMachineID != 0 }

// SeekAfterEntity positions an iterator after a local GraphID in entity number
// order. The caller must use an entity_id-keyed primary namespace.
func (it *StoreIterator) SeekAfterEntity(id uint64) (*StoreEntry, error) {
	if it.err != nil {
		return nil, it.err
	}
	if !it.entityKeys.enabled() {
		return nil, ErrInvalidRecordKey
	}
	var physical [5]byte
	physical[0] = it.space
	key, ok := it.entityKeys.appendKey(physical[:1], id)
	if !ok {
		return nil, ErrInvalidRecordKey
	}
	it.first = false
	found := it.pebble.SeekGE(key)
	if found && bytes.Equal(it.pebble.Key(), key) {
		found = it.pebble.Next()
	}
	return it.pebbleEntry(found)
}
