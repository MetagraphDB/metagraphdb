package entities

import (
	"encoding/binary"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// The low byte marks a binary entity record and the high byte carries its version.
const binaryRecordHeader = 0x0100

const (
	nodeAssignedFragmentOffset = 10
	edgeAssignedFragmentOffset = 18
)

func validateRecordHeader(data []byte, minimumSize int) error {
	if len(data) < minimumSize {
		return fmt.Errorf("invalid entity record size: got %d bytes, want at least %d", len(data), minimumSize)
	}
	if header := binary.LittleEndian.Uint16(data); header != binaryRecordHeader {
		return fmt.Errorf("unsupported entity record header: %02x %02x", data[0], data[1])
	}
	return nil
}

func fixedRecordData(record *storage.Record, size int) ([]byte, error) {
	data := record.Data()
	if len(data) != size {
		return nil, fmt.Errorf("invalid entity record size: got %d bytes, want %d", len(data), size)
	}
	if err := validateRecordHeader(data, size); err != nil {
		return nil, err
	}
	if id := binary.LittleEndian.Uint64(data[2:]); id != record.Id() {
		return nil, fmt.Errorf("entity record ID %x does not match its key %x", id, record.Id())
	}
	return data, nil
}

func decodeOptionalID(data []byte) (graphid.GraphID, error) {
	id := binary.LittleEndian.Uint64(data)
	if id == 0 {
		return graphid.GraphID{}, nil
	}
	return graphid.Unmarshall(id)
}

// AssignedFragmentFromRecord validates a member record and its optional fragment reference.
func AssignedFragmentFromRecord(record *storage.Record, kind graphid.EntityType) (graphid.GraphID, error) {
	var fragment graphid.GraphID
	var offset int
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		node, err := decodeNodeRecord(record)
		if err != nil {
			return graphid.GraphID{}, err
		}
		fragment, offset = node.GetAssignedFragmentId(), nodeAssignedFragmentOffset
	case graphid.ENTITY_TYPE_EDGE:
		edge, err := decodeEdgeRecord(record)
		if err != nil {
			return graphid.GraphID{}, err
		}
		fragment, offset = edge.GetAssignedFragmentId(), edgeAssignedFragmentOffset
	default:
		return graphid.GraphID{}, fmt.Errorf("invalid member kind %d", kind)
	}
	raw := binary.LittleEndian.Uint64(record.Data()[offset:])
	if raw != 0 && (fragment.EntityType != graphid.ENTITY_TYPE_FRAGMENT || fragment.Marshall() != raw) {
		return graphid.GraphID{}, fmt.Errorf("invalid assigned fragment %d", raw)
	}
	return fragment, nil
}
