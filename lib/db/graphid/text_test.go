package graphid_test

import (
	"testing"

	"metagraph-db/lib/db/graphid"
)

func TestParseGraphID(t *testing.T) {
	for _, id := range []graphid.GraphID{
		{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 23, MachineId: 2},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: graphid.MaxEntityId - 1, MachineId: graphid.MaxMachineID - 1},
		{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 2, MachineId: 3},
	} {
		t.Run(id.Text(), func(t *testing.T) {
			got, err := graphid.Parse(id.Text())
			if err != nil || got != id {
				t.Fatalf("Parse(%q) = %v, %v, want %v", id.Text(), got, err, id)
			}
		})
	}
	for _, text := range []string{
		"", "node-1", "Node-1:1", "unknown-1:1", " node-1:1", "node-1:1 ",
		"node-01:1", "node-1:01", "node-+1:1", "node-1:+1", "node--1:1",
		"node-0:1", "node-1:0", "node-4294967295:1", "node-4294967296:1",
		"node-1:255", "node-1:256", "node-1:1:2",
	} {
		t.Run(text, func(t *testing.T) {
			if got, err := graphid.Parse(text); err == nil || got != (graphid.GraphID{}) {
				t.Fatalf("Parse(%q) = %v, %v, want invalid GraphID", text, got, err)
			}
		})
	}
}
