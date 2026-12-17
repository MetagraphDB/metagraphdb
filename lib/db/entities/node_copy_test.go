package entities

import (
	"bytes"
	"testing"

	"metagraph-db/lib/db/graphid"
)

func TestNodeCopyForReadPreservesRecordAndIsolatesRuntime(t *testing.T) {
	original := NewNode()
	original.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1}
	original.SetAssignedFragment(&Fragment{Id: graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 2}})
	original.SetFirstAttributeId(graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 3})
	from := NewNode()
	from.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 4}
	edge := NewEdge(from, original)
	original.EdgesFetched = true
	cloned := original.CopyForRead()
	originalRecord, err := original.ToRecord()
	if err != nil {
		t.Fatal(err)
	}
	clonedRecord, err := cloned.ToRecord()
	if err != nil {
		t.Fatal(err)
	}
	if originalRecord.Id() != clonedRecord.Id() || !bytes.Equal(originalRecord.Data(), clonedRecord.Data()) {
		t.Fatal("persistent node record changed")
	}
	if cloned.AssignedFragment != nil || cloned.AssignedFragmentFetched || cloned.EdgesFetched {
		t.Fatal("copy retained loaded runtime state")
	}
	if len(cloned.GetEdgesFrom())+len(cloned.GetEdgesTo()) != 0 {
		t.Fatal("copy retained mounted edges")
	}
	cloned.Clear()
	if len(original.GetEdgesTo()) != 1 || original.GetEdgesTo()[0] != edge || original.AssignedFragment == nil {
		t.Fatal("copy Clear changed original runtime")
	}
	if err := cloned.MountEdge(edge); err != nil {
		t.Fatal(err)
	}
	if err := cloned.UnmountEdge(edge); err != nil {
		t.Fatal(err)
	}
	if len(original.GetEdgesTo()) != 1 {
		t.Fatal("copy mounting changed original runtime")
	}
}
