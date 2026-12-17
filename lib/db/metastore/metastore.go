package metastore

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"strings"
	"sync"

	log "github.com/sirupsen/logrus"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

var (
	ErrMetastoreKeyNotFound = errors.New("metastore key not founf")
)

type MetastoreKey struct {
	Keys []string `json:"keys"`
}

// NewMetastoreKey creates a new MetastoreKey from a given key interface.
func NewMetastoreKey(keySequence ...string) (MetastoreKey, error) {
	return MetastoreKey{Keys: keySequence}, nil
}

// ToBytes converts the MetastoreKey to a byte slice using raw UTF-8 encoding.
// Keys are joined with "/" as a separator — no gob overhead for simple strings.
func (k MetastoreKey) ToBytes() ([]byte, error) {
	return []byte(strings.Join(k.Keys, "/")), nil
}

// ValueType represents the type of the stored value.
type ValueType string

const (
	StringType     ValueType = "string"
	Int64Type      ValueType = "int64"
	Uint64Type     ValueType = "uint64"
	BytesType      ValueType = "bytes"
	GraphIDSetType ValueType = "graphid_set"
)

// 1-byte type tags prefixed to every serialized value so FromBytes can decode
// without a gob type envelope.
const (
	tagString     byte = 0x01
	tagInt64      byte = 0x02
	tagUint64     byte = 0x03
	tagBytes      byte = 0x04
	tagGraphIDSet byte = 0x05
)

// Value represents the stored value with its type.
type Value struct {
	Type  ValueType `json:"type"`
	Value any       `json:"value"`
}

// ToBytes serializes the Value to a byte slice.
// Primitive types (string, int64, uint64, bytes) use direct binary encoding
// with a 1-byte type tag prefix. GraphIDSetType retains gob encoding.
func (v Value) ToBytes() ([]byte, error) {
	switch v.Type {
	case StringType:
		s := v.Value.(string)
		out := make([]byte, 1+len(s))
		out[0] = tagString
		copy(out[1:], s)
		return out, nil

	case Int64Type:
		n := v.Value.(int64)
		out := make([]byte, 9) // 1 tag + 8 data
		out[0] = tagInt64
		binary.LittleEndian.PutUint64(out[1:], uint64(n))
		return out, nil

	case Uint64Type:
		n := v.Value.(uint64)
		out := make([]byte, 9) // 1 tag + 8 data
		out[0] = tagUint64
		binary.LittleEndian.PutUint64(out[1:], n)
		return out, nil

	case BytesType:
		b := v.Value.([]byte)
		out := make([]byte, 1+len(b))
		out[0] = tagBytes
		copy(out[1:], b)
		return out, nil

	case GraphIDSetType:
		// Gob retained for the complex map type.
		var buf bytes.Buffer
		enc := gob.NewEncoder(&buf)
		if err := enc.Encode(v.Value); err != nil {
			return nil, err
		}
		data := buf.Bytes()
		out := make([]byte, 1+len(data))
		out[0] = tagGraphIDSet
		copy(out[1:], data)
		return out, nil

	default:
		return nil, fmt.Errorf("ToBytes: unsupported value type %q", v.Type)
	}
}

// FromBytes deserializes a byte slice produced by ToBytes into this Value.
// The first byte is the type tag; the remaining bytes are the payload.
func (v *Value) FromBytes(valueBytes []byte) error {
	if len(valueBytes) == 0 {
		return fmt.Errorf("FromBytes: empty byte slice")
	}

	tag := valueBytes[0]
	payload := valueBytes[1:]

	switch tag {
	case tagString:
		v.Type = StringType
		v.Value = string(payload)

	case tagInt64:
		if len(payload) < 8 {
			return fmt.Errorf("FromBytes: int64 payload too short (%d bytes)", len(payload))
		}
		v.Type = Int64Type
		v.Value = int64(binary.LittleEndian.Uint64(payload))

	case tagUint64:
		if len(payload) < 8 {
			return fmt.Errorf("FromBytes: uint64 payload too short (%d bytes)", len(payload))
		}
		v.Type = Uint64Type
		v.Value = binary.LittleEndian.Uint64(payload)

	case tagBytes:
		v.Type = BytesType
		cp := make([]byte, len(payload))
		copy(cp, payload)
		v.Value = cp

	case tagGraphIDSet:
		var ids map[graphid.GraphID]struct{}
		buf := bytes.NewBuffer(payload)
		dec := gob.NewDecoder(buf)
		if err := dec.Decode(&ids); err != nil {
			return fmt.Errorf("FromBytes: graphid_set gob decode: %w", err)
		}
		v.Type = GraphIDSetType
		v.Value = ids

	default:
		return fmt.Errorf("FromBytes: unknown type tag 0x%02x", tag)
	}

	return nil
}

// Metastore represents the database to store information.
type Metastore struct {
	store *storage.PebbleStore
	owned *storage.PebbleDB
	mu    sync.Mutex // protects FetchAndIncrement
}

func NewPebbleMetastore(view *storage.PebbleView) *Metastore {
	return &Metastore{store: storage.NewPebbleStore(view, storage.PebbleMetadata)}
}

// NewMetastore opens a standalone Pebble metastore.
func NewMetastore(path string) (*Metastore, error) {
	engine, err := storage.OpenPebble(path, "keys", false)
	if err != nil {
		return nil, err
	}
	result := NewPebbleMetastore(engine.DirectView())
	result.owned = engine
	return result, nil
}

// Store stores a value for a given key.
func (m *Metastore) Store(key MetastoreKey, value any) error {
	log.WithFields(log.Fields{
		"operation": "Store",
		"key":       key,
	}).Trace("Metastore operation")

	var valueType ValueType
	switch value.(type) {
	case string:
		valueType = StringType
	case int64:
		valueType = Int64Type
	case uint64:
		valueType = Uint64Type
	case []byte:
		valueType = BytesType
	case map[graphid.GraphID]struct{}:
		valueType = GraphIDSetType
	default:
		return fmt.Errorf("unsupported value type: %T", value)
	}

	val := Value{
		Type:  valueType,
		Value: value,
	}

	valBytes, err := val.ToBytes()
	if err != nil {
		return err
	}

	keyBytes, err := key.ToBytes()
	if err != nil {
		return err
	}

	return m.store.PutBytes(keyBytes, valBytes)
}

// Retrieve fetches the value for a given key.
func (m *Metastore) Retrieve(key MetastoreKey) (any, error) {
	log.WithFields(log.Fields{
		"operation": "Retrieve",
		"key":       key,
	}).Trace("Metastore operation")

	keyBytes, err := key.ToBytes()
	if err != nil {
		return nil, err
	}

	valBytes, err := m.store.GetBytes(keyBytes)
	if err != nil {
		if err == storage.ErrKeyNotFound {
			return nil, nil
		}
		return nil, err
	}

	val := &Value{}
	if err := val.FromBytes(valBytes); err != nil {
		return nil, err
	}

	return val.Value, nil
}

// FetchAndIncrement atomically retrieves a uint64 counter and increments it.
// If the key does not exist, the counter starts at 0 and returns 1.
func (m *Metastore) FetchAndIncrement(key MetastoreKey) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.Retrieve(key)
	if err != nil {
		return 0, err
	}
	var next uint64
	if current != nil {
		next = current.(uint64) + 1
	} else {
		next = 1
	}
	if err := m.Store(key, next); err != nil {
		return 0, err
	}
	return next, nil
}

// Delete removes the entry associated with the given key from the metastore.
func (m *Metastore) Delete(key MetastoreKey) error {
	log.WithFields(log.Fields{
		"operation": "Delete",
		"key":       key,
	}).Trace("Metastore operation")

	keyBytes, err := key.ToBytes()
	if err != nil {
		return err
	}

	return m.store.DeleteBytes(keyBytes)
}

func (m *Metastore) Close() error {
	if m.owned != nil {
		return m.owned.Close()
	}
	return nil
}

// LockForUpdate holds a metadata key until the current write request ends.
func (m *Metastore) LockForUpdate(key MetastoreKey) error {
	raw, err := key.ToBytes()
	if err != nil {
		return err
	}
	return m.store.LockForUpdate(raw)
}

// EntityTypesKey stores one owner's explicit type assignments. Keeping them
// separate from properties prevents user writes from forging membership.
func EntityTypesKey(id graphid.GraphID) MetastoreKey {
	return MetastoreKey{Keys: []string{"mdb", "query", "entity-types", id.Text()}}
}
