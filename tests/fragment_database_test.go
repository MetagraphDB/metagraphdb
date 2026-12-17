package tests

import (
	"context"
	"testing"

	"metagraph-db/internal/testsupport"
	pb "metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/graphid"
)

// TestDatabaseAddNodeInclusion_CallsRepositoryMethod verifies that the database layer
// properly delegates to FragmentRepo.AddNodeInclusion and the inclusion is persisted.
func TestDatabaseAddNodeInclusion_CallsRepositoryMethod(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create a fragment with one node
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fragmentId, err := graphid.Unmarshall(fragment.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall fragment ID: %v", err)
	}

	node2Id, err := graphid.Unmarshall(node2.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall node2 ID: %v", err)
	}

	// Add node2 to fragment using database layer method
	err = m.Mdb.Fragment_AddNodeInclusion(fragmentId, node2Id, context.Background())
	if err != nil {
		t.Errorf("Fragment_AddNodeInclusion failed: %v", err)
	}

	// Verify the inclusion was added by reading back
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fragmentId, context.Background())
	if err != nil {
		t.Fatalf("Fragment_GetNodeIds failed: %v", err)
	}

	// Should now have 2 nodes in the fragment
	if len(nodeIds) != 2 {
		t.Errorf("Expected 2 nodes in fragment, got %d", len(nodeIds))
	}

	// Check that node2 is in the list
	found := false
	for _, id := range nodeIds {
		if id == node2Id {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("node2 was not found in fragment inclusions")
	}
}

// TestDatabaseAddNodeInclusion_WithTransaction verifies that Fragment_AddNodeInclusion
// works correctly within a transaction context.
func TestDatabaseAddNodeInclusion_WithTransaction(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()

	// Create entities within transaction
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	node1, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	assignee, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	fragment, err := m.CreateFragment(ctx, &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fragmentId, err := graphid.Unmarshall(fragment.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall fragment ID: %v", err)
	}

	node2Id, err := graphid.Unmarshall(node2.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall node2 ID: %v", err)
	}

	// Add node2 to fragment within transaction
	err = m.Mdb.Fragment_AddNodeInclusion(fragmentId, node2Id, ctx)
	if err != nil {
		t.Errorf("Fragment_AddNodeInclusion within transaction failed: %v", err)
	}

	// Commit transaction
	err = tx.Commit(ctx)
	if err != nil {
		t.Fatalf("Transaction commit failed: %v", err)
	}

	// Verify after transaction
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fragmentId, context.Background())
	if err != nil {
		t.Fatalf("Fragment_GetNodeIds failed: %v", err)
	}

	if len(nodeIds) != 2 {
		t.Errorf("Expected 2 nodes after transaction, got %d", len(nodeIds))
	}

	// Check that node2 is in the list
	found := false
	for _, id := range nodeIds {
		if id == node2Id {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("node2 was not found in fragment after transaction")
	}
}

// TestDatabaseRemoveNodeInclusion_CallsRepositoryMethod verifies that the database layer
// properly delegates to FragmentRepo.RemoveNodeInclusion.
func TestDatabaseRemoveNodeInclusion_CallsRepositoryMethod(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create a fragment with two nodes
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fragmentId, err := graphid.Unmarshall(fragment.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall fragment ID: %v", err)
	}

	node2Id, err := graphid.Unmarshall(node2.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall node2 ID: %v", err)
	}

	// Verify initial state - should have 2 nodes
	nodeIdsBefore, err := m.Mdb.Fragment_GetNodeIds(fragmentId, context.Background())
	if err != nil {
		t.Fatalf("Fragment_GetNodeIds failed: %v", err)
	}
	if len(nodeIdsBefore) != 2 {
		t.Errorf("Expected 2 nodes initially, got %d", len(nodeIdsBefore))
	}

	// Remove node2 from fragment using database layer method
	err = m.Mdb.Fragment_RemoveNodeInclusion(fragmentId, node2Id, context.Background())
	if err != nil {
		t.Errorf("Fragment_RemoveNodeInclusion failed: %v", err)
	}

	// Verify node2 was removed
	nodeIdsAfter, err := m.Mdb.Fragment_GetNodeIds(fragmentId, context.Background())
	if err != nil {
		t.Fatalf("Fragment_GetNodeIds after removal failed: %v", err)
	}

	if len(nodeIdsAfter) != 1 {
		t.Errorf("Expected 1 node after removal, got %d", len(nodeIdsAfter))
	}

	// Check that node2 is NOT in the list
	for _, id := range nodeIdsAfter {
		if id == node2Id {
			t.Errorf("node2 should have been removed from fragment but was still found")
		}
	}
}

// TestDatabaseGetNodeIds_CallsRepositoryMethod verifies that the database layer
// properly delegates to FragmentRepo.GetNodeIds and returns correct results.
func TestDatabaseGetNodeIds_CallsRepositoryMethod(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create multiple nodes
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	node3, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node3: %v", err)
	}

	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment with all three nodes
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId, node3.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fragmentId, err := graphid.Unmarshall(fragment.EntityId)
	if err != nil {
		t.Fatalf("Failed to unmarshall fragment ID: %v", err)
	}

	// Get node IDs using database layer method
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fragmentId, context.Background())
	if err != nil {
		t.Fatalf("Fragment_GetNodeIds failed: %v", err)
	}

	// Verify count
	if len(nodeIds) != 3 {
		t.Errorf("Expected 3 nodes, got %d", len(nodeIds))
	}

	// Verify all nodes are present
	expectedNodeIds := make(map[graphid.GraphID]bool)
	for _, eid := range []uint64{node1.EntityId, node2.EntityId, node3.EntityId} {
		gid, err := graphid.Unmarshall(eid)
		if err != nil {
			t.Fatalf("Failed to unmarshall node ID: %v", err)
		}
		expectedNodeIds[gid] = true
	}

	for _, nodeId := range nodeIds {
		if !expectedNodeIds[nodeId] {
			t.Errorf("Unexpected node ID %v in fragment", nodeId)
		}
		delete(expectedNodeIds, nodeId)
	}

	if len(expectedNodeIds) > 0 {
		t.Errorf("Missing node IDs in fragment: %v", expectedNodeIds)
	}
}
