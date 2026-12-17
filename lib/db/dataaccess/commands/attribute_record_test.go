package commands

import (
	"context"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func TestSetAttributeRejectsUnsupportedValueBeforeLinking(t *testing.T) {
	mdb, _, _ := newBatchReadFixture(t, true, 0)
	nodeID := graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1}
	cmd := &SetAttribute{
		ToEntityId:    nodeID,
		AttrName:      "number",
		AttributeType: entities.AttributeTypeInt,
		Value:         "invalid",
	}
	if err := cmd.Execute(mdb, context.Background()); err == nil {
		t.Fatal("SetAttribute accepted a string as an integer")
	}
	node, err := mdb.NodeRepo.GetByID(nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if !node.GetFirstAttributeId().Undefined() {
		t.Fatal("the invalid attribute was linked to the node")
	}
}
