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

// setupGetNodeIdsTest creates a test repository and cleanup function
func setupGetNodeIdsTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "get_node_ids_test")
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

// createTestFragmentGetNodeIds creates a fragment and returns its ID
func createTestFragmentGetNodeIds(t *testing.T, repo *FragmentRepository) graphid.GraphID {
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

// createTestNodeGetNodeIds creates a node GraphID with the given entity ID
func createTestNodeGetNodeIds(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// addNodeToFragmentGetNodeIds adds a node to a fragment
func addNodeToFragmentGetNodeIds(t *testing.T, repo *FragmentRepository, fragmentId, nodeId graphid.GraphID) {
	t.Helper()

	err := repo.AddNodeInclusion(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to add node to fragment: %v", err)
	}
}

// removeNodeFromFragmentGetNodeIds removes a node from a fragment
func removeNodeFromFragmentGetNodeIds(t *testing.T, repo *FragmentRepository, fragmentId, nodeId graphid.GraphID) {
	t.Helper()

	err := repo.RemoveNodeInclusion(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to remove node from fragment: %v", err)
	}
}

// ============================================================================
// TEST CASES
// ============================================================================

func TestGetNodeIds_EmptyFragment_ReturnsEmptySlice(t *testing.T) {
	repo, cleanup := setupGetNodeIdsTest(t)
	defer cleanup()

	fragmentId := createTestFragmentGetNodeIds(t, repo)

	// Get node IDs from empty fragment
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}

	// Verify empty slice returned
	if len(nodeIds) != 0 {
		t.Errorf("Expected empty slice, got %d elements", len(nodeIds))
	}
}

func TestGetNodeIds_SingleNode_ReturnsOneId(t *testing.T) {
	repo, cleanup := setupGetNodeIdsTest(t)
	defer cleanup()

	fragmentId := createTestFragmentGetNodeIds(t, repo)
	node := createTestNodeGetNodeIds(100)

	// Add one node to fragment
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node)

	// Get node IDs
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}

	// Verify one ID returned
	if len(nodeIds) != 1 {
		t.Fatalf("Expected 1 node ID, got %d", len(nodeIds))
	}

	// Verify correct node ID returned
	if nodeIds[0] != node {
		t.Errorf("Expected node ID %v, got %v", node, nodeIds[0])
	}
}

func TestGetNodeIds_MultipleNodes_ReturnsAll(t *testing.T) {
	repo, cleanup := setupGetNodeIdsTest(t)
	defer cleanup()

	fragmentId := createTestFragmentGetNodeIds(t, repo)
	node1 := createTestNodeGetNodeIds(100)
	node2 := createTestNodeGetNodeIds(200)
	node3 := createTestNodeGetNodeIds(300)

	// Add nodes
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node1)
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node2)
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node3)

	// Get node IDs
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}

	// Verify three IDs returned
	if len(nodeIds) != 3 {
		t.Fatalf("Expected 3 node IDs, got %d", len(nodeIds))
	}
}

func TestGetNodeIds_AfterRemoval_ReflectsChanges(t *testing.T) {
	repo, cleanup := setupGetNodeIdsTest(t)
	defer cleanup()

	fragmentId := createTestFragmentGetNodeIds(t, repo)
	node1 := createTestNodeGetNodeIds(100)
	node2 := createTestNodeGetNodeIds(200)
	node3 := createTestNodeGetNodeIds(300)

	// Add nodes
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node1)
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node2)
	addNodeToFragmentGetNodeIds(t, repo, fragmentId, node3)

	// Remove middle node
	removeNodeFromFragmentGetNodeIds(t, repo, fragmentId, node2)

	// Get node IDs
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}

	// Verify two IDs returned
	if len(nodeIds) != 2 {
		t.Fatalf("Expected 2 node IDs after removal, got %d", len(nodeIds))
	}
}

func TestGetNodeIds_NonExistentFragment_ReturnsError(t *testing.T) {
	repo, cleanup := setupGetNodeIdsTest(t)
	defer cleanup()

	// Create non-existent fragment ID
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(999999),
		MachineId:  1,
	}

	// Try to get node IDs from non-existent fragment
	_, err := repo.GetNodeIds(nonExistentFragmentId)
	if err == nil {
		t.Error("Expected error for non-existent fragment, got nil")
	}
}
