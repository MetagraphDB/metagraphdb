package entities

import (
	"bytes"
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

func TestBinaryEntityRecords(t *testing.T) {
	nodeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 2}
	otherNodeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 6, MachineId: 2}
	edgeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 2, MachineId: 2}
	fragmentID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 3, MachineId: 2}
	attrID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 4, MachineId: 2}
	nextAttrID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 5, MachineId: 2}

	tests := []struct {
		name   string
		entity storage.Recordable
		id     graphid.GraphID
		hex    string
		decode func(*storage.Record) (storage.Recordable, error)
	}{
		{
			name: "node", id: nodeID,
			entity: &Node{Id: nodeID, assignedFragmentId: fragmentID, firstAttributeId: attrID, incomingEdgesCount: 7},
			hex:    "0001 0201000000010000 0203000000040000 0204000000030000 0700000000000000",
			decode: func(record *storage.Record) (storage.Recordable, error) { return NodeFromRecord(record) },
		},
		{
			name: "edge", id: edgeID,
			entity: &Edge{Id: edgeID, fromId: nodeID, toId: otherNodeID, assignedFragmentId: fragmentID, firstAttributeId: attrID, Directed: true},
			hex:    "0001 0202000000020000 0204000000030000 0203000000040000 0201000000010000 0206000000010000 01",
			decode: func(record *storage.Record) (storage.Recordable, error) { return EdgeFromRecord(record) },
		},
		{
			name: "fragment", id: fragmentID,
			entity: &Fragment{Id: fragmentID, assignedEntityId: edgeID},
			hex:    "0001 0203000000040000 0202000000020000",
			decode: func(record *storage.Record) (storage.Recordable, error) { return FragmentFromRecord(record) },
		},
		{
			name: "string attribute", id: attrID,
			entity: &Attribute{Id: attrID, prevAttributeId: nextAttrID, entityId: nodeID, AttrType: AttributeTypeString, Name: "я", Value: "a\x00b"},
			hex:    "0001 0205000000030000 0000000000000000 0201000000010000 0100 02000000 d18f 610062",
			decode: func(record *storage.Record) (storage.Recordable, error) { return AttributeFromRecord(record) },
		},
		{
			name: "integer attribute", id: attrID,
			entity: &Attribute{Id: attrID, nextAttributeId: nextAttrID, entityId: edgeID, AttrType: AttributeTypeInt, Value: int64(math.MinInt64)},
			hex:    "0001 0000000000000000 0205000000030000 0202000000020000 0200 00000000 0000000000000080",
			decode: func(record *storage.Record) (storage.Recordable, error) { return AttributeFromRecord(record) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := hex.DecodeString(strings.ReplaceAll(tt.hex, " ", ""))
			if err != nil {
				t.Fatal(err)
			}
			record, err := tt.entity.ToRecord()
			if err != nil {
				t.Fatal(err)
			}
			if record.Id() != tt.id.Marshall() || !bytes.Equal(record.Data(), want) {
				t.Fatalf("record = (%x, %x), want (%x, %x)", record.Id(), record.Data(), tt.id.Marshall(), want)
			}

			entity, err := tt.decode(storage.NewRecord(tt.id.Marshall(), want))
			if err != nil {
				t.Fatal(err)
			}
			roundTrip, err := entity.ToRecord()
			if err != nil {
				t.Fatal(err)
			}
			if roundTrip.Id() != record.Id() || !bytes.Equal(roundTrip.Data(), want) {
				t.Fatalf("round trip = (%x, %x), want (%x, %x)", roundTrip.Id(), roundTrip.Data(), record.Id(), want)
			}

			for _, malformed := range [][]byte{
				nil,
				{0},
				{0, 1},
				append([]byte{1, 1}, want[2:]...),
				append([]byte{0, 2}, want[2:]...),
			} {
				if _, err := tt.decode(storage.NewRecord(tt.id.Marshall(), malformed)); err == nil {
					t.Errorf("accepted malformed record %x", malformed)
				}
			}
		})
	}
}

func TestBinaryRecordRejectsMalformedFields(t *testing.T) {
	nodeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	edgeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 1, MachineId: 1}
	attributeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 1, MachineId: 1}
	node := &Node{Id: nodeID}
	edge := &Edge{Id: edgeID}
	attr := &Attribute{Id: attributeID, AttrType: AttributeTypeInt, Value: int64(1)}
	nodeRecord, err := node.ToRecord()
	if err != nil {
		t.Fatal(err)
	}
	edgeRecord, err := edge.ToRecord()
	if err != nil {
		t.Fatal(err)
	}
	attrRecord, err := attr.ToRecord()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := NodeFromRecord(storage.NewRecord(nodeID.Marshall()+256, nodeRecord.Data())); err == nil {
		t.Error("accepted node ID that differs from the key")
	}
	edgeRecord.Data()[42] = 2
	if _, err := EdgeFromRecord(edgeRecord); err == nil {
		t.Error("accepted invalid direction flag")
	}
	if _, err := AttributeFromRecord(storage.NewRecord(attrRecord.Id(), attrRecord.Data()[:len(attrRecord.Data())-1])); err == nil {
		t.Error("accepted truncated integer attribute")
	}
	attrRecord.Data()[28] = 9
	if _, err := AttributeFromRecord(attrRecord); err == nil {
		t.Error("accepted out-of-bounds attribute name")
	}
}
