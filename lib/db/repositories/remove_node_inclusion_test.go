package repositories

import (
	"math/rand"
	"os"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

// ============================================================================
// HELPER FUNCTIONS
// ============================================================================

// setupRemoveNodeInclusionTest creates a test repository and cleanup function
func setupRemoveNodeInclusionTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "remove_node_inclusion_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		os.RemoveAll(tempDir)
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}

	cleanup := func() {
		repo.Close()
		os.RemoveAll(tempDir)
	}

	return repo, cleanup
}

// createTestFragmentForRemoval creates a fragment and returns its ID
func createTestFragmentForRemoval(t *testing.T, repo *FragmentRepository) graphid.GraphID {
	t.Helper()

	fragment := entities.NewFragment(nil, nil)
	fragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(rand.Int31()),
		MachineId:  1,
	}
	fragment.SetGraphId(fragmentId)

	err := repo.Set(fragment)
	if err != nil {
		t.Fatalf("Failed to create test fragment: %v", err)
	}

	return fragmentId
}

// createTestNode creates a node GraphID with the given entity ID
func createTestNode(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// addNodeToFragment adds a node to a fragment
func addNodeToFragment(t *testing.T, repo *FragmentRepository, fragmentId, nodeId graphid.GraphID) {
	t.Helper()

	err := repo.AddNodeInclusion(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to add node to fragment: %v", err)
	}
}

// verifyNodeNotInMembership verifies that a node is not in the membership store
func verifyNodeNotInMembership(t *testing.T, repo *FragmentRepository, fragmentId, nodeId graphid.GraphID) {
	t.Helper()

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}

	if exists {
		t.Errorf("Node %v should not exist in fragment %v membership, but it does", nodeId, fragmentId)
	}
}

// verifyNodeInMembership verifies that a node is in the membership store
func verifyNodeInMembership(t *testing.T, repo *FragmentRepository, fragmentId, nodeId graphid.GraphID) {
	t.Helper()

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}

	if !exists {
		t.Errorf("Node %v should exist in fragment %v membership, but it doesn't", nodeId, fragmentId)
	}
}

// verifyReverseRelationNotExists verifies that reverse relation does not exist
func verifyReverseRelationNotExists(t *testing.T, repo *FragmentRepository, entityId, fragmentId graphid.GraphID) {
	t.Helper()

	fragments, err := repo.GetFragmentsContainingEntity(entityId)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	for _, fid := range fragments {
		if fid.Marshall() == fragmentId.Marshall() {
			t.Errorf("Fragment %v should not be in reverse relation for entity %v, but it is", fragmentId, entityId)
		}
	}
}

// verifyReverseRelationExists verifies that reverse relation exists
func verifyReverseRelationExists(t *testing.T, repo *FragmentRepository, entityId, fragmentId graphid.GraphID) {
	t.Helper()

	fragments, err := repo.GetFragmentsContainingEntity(entityId)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	found := false
	for _, fid := range fragments {
		if fid.Marshall() == fragmentId.Marshall() {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("Fragment %v should be in reverse relation for entity %v, but it isn't", fragmentId, entityId)
	}
}

// ============================================================================
// TEST CASES
// ============================================================================

// TestRemoveNodeInclusion_OnlyNode_RemovesMembership verifies that removing
// the only node from a fragment correctly removes its membership
func TestRemoveNodeInclusion_OnlyNode_RemovesMembership(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentForRemoval(t, repo)

	// Create and add a single node
	node1 := createTestNode(100)
	addNodeToFragment(t, repo, fragmentId, node1)

	// Verify node exists in membership
	verifyNodeInMembership(t, repo, fragmentId, node1)

	// Remove the only node
	err := repo.RemoveNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("RemoveNodeInclusion failed: %v", err)
	}

	// Verify node no longer in membership
	verifyNodeNotInMembership(t, repo, fragmentId, node1)

	// Verify reverse relation removed
	verifyReverseRelationNotExists(t, repo, node1, fragmentId)
}

// TestRemoveNodeInclusion_MultipleNodes_RemovesOnlyTarget verifies that removing
// one node from a multi-node fragment only removes that node
func TestRemoveNodeInclusion_MultipleNodes_RemovesOnlyTarget(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentForRemoval(t, repo)

	// Add three nodes
	node1 := createTestNode(100)
	node2 := createTestNode(101)
	node3 := createTestNode(102)

	addNodeToFragment(t, repo, fragmentId, node1)
	addNodeToFragment(t, repo, fragmentId, node2)
	addNodeToFragment(t, repo, fragmentId, node3)

	// Remove middle node (node2)
	err := repo.RemoveNodeInclusion(fragmentId, node2)
	if err != nil {
		t.Fatalf("RemoveNodeInclusion failed: %v", err)
	}

	// Verify node2 membership removed
	verifyNodeNotInMembership(t, repo, fragmentId, node2)

	// Verify node2 reverse relation removed
	verifyReverseRelationNotExists(t, repo, node2, fragmentId)

	// Verify remaining nodes still in membership
	verifyNodeInMembership(t, repo, fragmentId, node1)
	verifyNodeInMembership(t, repo, fragmentId, node3)
}

// TestRemoveNodeInclusion_RemovesMembership verifies that removing a node
// correctly clears its membership record, making NodeExistsInFragment return false
func TestRemoveNodeInclusion_RemovesMembership(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentForRemoval(t, repo)

	// Add a node
	node1 := createTestNode(100)
	addNodeToFragment(t, repo, fragmentId, node1)

	// Verify node exists in fragment
	exists, err := repo.NodeExistsInFragment(fragmentId, node1)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}
	if !exists {
		t.Fatal("Node should exist in fragment before removal")
	}

	// Remove the node
	err = repo.RemoveNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("RemoveNodeInclusion failed: %v", err)
	}

	// Verify NodeExistsInFragment now returns false
	exists, err = repo.NodeExistsInFragment(fragmentId, node1)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed after removal: %v", err)
	}
	if exists {
		t.Error("NodeExistsInFragment should return false after node removal")
	}
}

// TestRemoveNodeInclusion_RemovesReverseRelation verifies that removing a node
// from a fragment correctly removes the reverse relation
func TestRemoveNodeInclusion_RemovesReverseRelation(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create two fragments
	fragmentId1 := createTestFragmentForRemoval(t, repo)
	fragmentId2 := createTestFragmentForRemoval(t, repo)

	// Add same node to both fragments
	node1 := createTestNode(100)
	addNodeToFragment(t, repo, fragmentId1, node1)
	addNodeToFragment(t, repo, fragmentId2, node1)

	// Verify node is in both fragments via reverse relation
	fragments, err := repo.GetFragmentsContainingEntity(node1)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}
	if len(fragments) != 2 {
		t.Fatalf("Expected node to be in 2 fragments, got %d", len(fragments))
	}

	// Remove node from fragmentId1
	err = repo.RemoveNodeInclusion(fragmentId1, node1)
	if err != nil {
		t.Fatalf("RemoveNodeInclusion failed: %v", err)
	}

	// Verify reverse relation now only includes fragmentId2
	fragments, err = repo.GetFragmentsContainingEntity(node1)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed after removal: %v", err)
	}

	if len(fragments) != 1 {
		t.Errorf("Expected node to be in 1 fragment after removal, got %d", len(fragments))
	}

	if len(fragments) == 1 && fragments[0].Marshall() != fragmentId2.Marshall() {
		t.Errorf("Expected node to be in fragmentId2, got %v", fragments[0])
	}

	// Verify fragmentId1 is not in the list
	for _, fid := range fragments {
		if fid.Marshall() == fragmentId1.Marshall() {
			t.Error("fragmentId1 should not be in reverse relation after removal")
		}
	}
}

// TestRemoveNodeInclusion_NonExistentNode_ReturnsError verifies that attempting
// to remove a node that doesn't exist in the fragment returns an error
func TestRemoveNodeInclusion_NonExistentNode_ReturnsError(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentForRemoval(t, repo)

	// Add node1 but not node2
	node1 := createTestNode(100)
	node2 := createTestNode(101)
	addNodeToFragment(t, repo, fragmentId, node1)

	// Verify node1 exists
	verifyNodeInMembership(t, repo, fragmentId, node1)

	// Try to remove non-existent node2
	err := repo.RemoveNodeInclusion(fragmentId, node2)
	if err == nil {
		t.Fatal("RemoveNodeInclusion should return error for non-existent node")
	}

	// Verify fragment state unchanged for node1
	verifyNodeInMembership(t, repo, fragmentId, node1)
	verifyReverseRelationExists(t, repo, node1, fragmentId)
}

// TestRemoveNodeInclusion_GetNodeIdsReflectsRemoval verifies that GetNodeIds
// correctly reflects the removed node
func TestRemoveNodeInclusion_GetNodeIdsReflectsRemoval(t *testing.T) {
	repo, cleanup := setupRemoveNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentForRemoval(t, repo)

	// Add three nodes
	node1 := createTestNode(100)
	node2 := createTestNode(101)
	node3 := createTestNode(102)
	addNodeToFragment(t, repo, fragmentId, node1)
	addNodeToFragment(t, repo, fragmentId, node2)
	addNodeToFragment(t, repo, fragmentId, node3)

	// Remove node2
	err := repo.RemoveNodeInclusion(fragmentId, node2)
	if err != nil {
		t.Fatalf("RemoveNodeInclusion failed: %v", err)
	}

	// Verify GetNodeIds reflects the removal
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}
	if len(nodeIds) != 2 {
		t.Errorf("Expected 2 nodes after removal, got %d", len(nodeIds))
	}

	// Verify node2 is not in the result
	for _, nid := range nodeIds {
		if nid.Marshall() == node2.Marshall() {
			t.Error("node2 should not be in GetNodeIds result after removal")
		}
	}
}
