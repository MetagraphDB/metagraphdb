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

// setupAddNodeInclusionTest creates a test repository and cleanup function
func setupAddNodeInclusionTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "add_node_inclusion_test")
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

// createTestFragment creates a fragment and returns its ID
func createTestFragment(t *testing.T, repo *FragmentRepository) graphid.GraphID {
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

// ============================================================================
// TEST CASES
// ============================================================================

// TestAddNodeInclusion_FirstNode_SavesMembership verifies that adding
// the first node to an empty fragment correctly saves membership
func TestAddNodeInclusion_FirstNode_SavesMembership(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Create empty fragment
	fragmentId := createTestFragment(t, repo)

	// Create node ID
	nodeId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   1,
		MachineId:  1,
	}

	// Add first node
	err := repo.AddNodeInclusion(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Verify membership recorded
	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}
	if !exists {
		t.Error("Node should exist in fragment")
	}

	// Verify reverse relation added
	fragments, err := repo.GetFragmentsContainingEntity(nodeId)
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
		t.Error("Reverse relation should include fragmentId")
	}
}

// TestAddNodeInclusion_MultipleNodes_AllMembershipsExist verifies that adding
// multiple nodes correctly saves all membership records
func TestAddNodeInclusion_MultipleNodes_AllMembershipsExist(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragment(t, repo)

	// Create node IDs
	node1 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	node2 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}
	node3 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 3, MachineId: 1}

	// Add all nodes
	for _, nodeId := range []graphid.GraphID{node1, node2, node3} {
		if err := repo.AddNodeInclusion(fragmentId, nodeId); err != nil {
			t.Fatalf("AddNodeInclusion(%v) failed: %v", nodeId, err)
		}
	}

	// Verify all nodes have membership entries
	for _, nodeId := range []graphid.GraphID{node1, node2, node3} {
		exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("NodeExistsInFragment failed: %v", err)
		}
		if !exists {
			t.Errorf("Node %v should exist in fragment", nodeId)
		}
	}

	// Verify GetNodeIds returns all three
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}
	if len(nodeIds) != 3 {
		t.Errorf("Expected 3 nodes, got %d", len(nodeIds))
	}
}

// TestAddNodeInclusion_DuplicateNode_ReturnsError verifies that attempting
// to add the same node twice returns an error
func TestAddNodeInclusion_DuplicateNode_ReturnsError(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragment(t, repo)

	// Create node ID
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}

	// Add node first time
	err := repo.AddNodeInclusion(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("AddNodeInclusion (first) failed: %v", err)
	}

	// Attempt to add same node again
	err = repo.AddNodeInclusion(fragmentId, nodeId)
	if err == nil {
		t.Error("Expected error when adding duplicate node, got nil")
	}

	// Verify membership store still has single entry
	exists, _ := repo.NodeExistsInFragment(fragmentId, nodeId)
	if !exists {
		t.Error("Node should still exist in fragment")
	}

	// Verify only one node in GetNodeIds
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}
	if len(nodeIds) != 1 {
		t.Errorf("Expected 1 node, got %d", len(nodeIds))
	}
}

// TestAddNodeInclusion_SavesMembership verifies that the membership store
// is correctly updated for O(1) lookups
func TestAddNodeInclusion_SavesMembership(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragment(t, repo)

	// Create node IDs
	node1 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	otherNode := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 999, MachineId: 1}

	// Add node1
	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Verify NodeExistsInFragment returns true for node1
	exists, err := repo.NodeExistsInFragment(fragmentId, node1)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}
	if !exists {
		t.Error("NodeExistsInFragment should return true for added node")
	}

	// Verify NodeExistsInFragment returns false for other node
	exists, err = repo.NodeExistsInFragment(fragmentId, otherNode)
	if err != nil {
		t.Fatalf("NodeExistsInFragment failed: %v", err)
	}
	if exists {
		t.Error("NodeExistsInFragment should return false for non-added node")
	}

	// Verify membership key format
	membershipKey := encodeKey(fragmentId.Marshall(), node1.Marshall())
	if !repo.nodeMembershipStore.HasBytes(membershipKey) {
		t.Error("Membership key should exist in nodeMembershipStore")
	}
}

// TestAddNodeInclusion_AddsReverseRelation verifies that reverse index
// is updated for entity→fragments queries
func TestAddNodeInclusion_AddsReverseRelation(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Create two fragments
	frag1 := createTestFragment(t, repo)
	frag2 := createTestFragment(t, repo)

	// Create node ID
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}

	// Add node to both fragments
	err := repo.AddNodeInclusion(frag1, nodeId)
	if err != nil {
		t.Fatalf("AddNodeInclusion(frag1) failed: %v", err)
	}

	err = repo.AddNodeInclusion(frag2, nodeId)
	if err != nil {
		t.Fatalf("AddNodeInclusion(frag2) failed: %v", err)
	}

	// Query fragments containing node
	fragments, err := repo.GetFragmentsContainingEntity(nodeId)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	// Verify both fragments returned
	if len(fragments) != 2 {
		t.Errorf("Expected 2 fragments, got %d", len(fragments))
	}

	// Build map for order-independent check
	fragmentMap := make(map[uint64]bool)
	for _, fid := range fragments {
		fragmentMap[fid.Marshall()] = true
	}

	if !fragmentMap[frag1.Marshall()] {
		t.Error("Expected frag1 in results")
	}
	if !fragmentMap[frag2.Marshall()] {
		t.Error("Expected frag2 in results")
	}

	// Verify reverse key format
	reverseKey1 := encodeKey(nodeId.Marshall(), frag1.Marshall())
	reverseKey2 := encodeKey(nodeId.Marshall(), frag2.Marshall())

	if !repo.reverseStore.HasBytes(reverseKey1) {
		t.Error("Reverse relation for frag1 should exist")
	}
	if !repo.reverseStore.HasBytes(reverseKey2) {
		t.Error("Reverse relation for frag2 should exist")
	}
}

// TestAddNodeInclusion_NonExistentFragment_ReturnsError verifies error
// handling when fragment doesn't exist
func TestAddNodeInclusion_NonExistentFragment_ReturnsError(t *testing.T) {
	repo, cleanup := setupAddNodeInclusionTest(t)
	defer cleanup()

	// Use non-existent fragment ID
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   999999,
		MachineId:  1,
	}

	// Create node ID
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}

	// Attempt to add node to non-existent fragment
	err := repo.AddNodeInclusion(nonExistentFragmentId, nodeId)
	if err == nil {
		t.Error("Expected error for non-existent fragment, got nil")
	}

	// Verify no membership record created
	exists, _ := repo.NodeExistsInFragment(nonExistentFragmentId, nodeId)
	if exists {
		t.Error("Node should not exist in non-existent fragment")
	}

	// Verify no membership key
	membershipKey := encodeKey(nonExistentFragmentId.Marshall(), nodeId.Marshall())
	if repo.nodeMembershipStore.HasBytes(membershipKey) {
		t.Error("Membership key should not exist for non-existent fragment")
	}

	// Verify no reverse relation created
	fragments, err := repo.GetFragmentsContainingEntity(nodeId)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	if len(fragments) != 0 {
		t.Error("No reverse relations should exist for failed addition")
	}
}
