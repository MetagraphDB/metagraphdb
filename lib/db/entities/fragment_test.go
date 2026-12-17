package entities

import (
	"testing"

	"metagraph-db/lib/db/graphid"
)

func TestFragment_RoundTrip(t *testing.T) {
	original := &Fragment{
		Id: graphid.GraphID{
			EntityType: graphid.ENTITY_TYPE_FRAGMENT,
			EntityId:   999,
			MachineId:  1,
		},
		assignedEntityId: graphid.GraphID{
			EntityType: graphid.ENTITY_TYPE_EDGE,
			EntityId:   888,
			MachineId:  1,
		},
	}

	rec, err := original.ToRecord()
	if err != nil {
		t.Fatalf("ToRecord failed: %v", err)
	}

	restored, err := FragmentFromRecord(rec)
	if err != nil {
		t.Fatalf("FragmentFromRecord failed: %v", err)
	}

	if restored.Id.Marshall() != original.Id.Marshall() {
		t.Errorf("Id mismatch after round trip")
	}
	if restored.assignedEntityId.Marshall() != original.assignedEntityId.Marshall() {
		t.Errorf("assignedEntityId mismatch after round trip")
	}
}
