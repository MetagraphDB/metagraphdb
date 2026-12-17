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

// setupFragmentDeleteTest creates a test repository and cleanup function
func setupFragmentDeleteTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "fragment_delete_test")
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

// createTestFragmentDelete creates a fragment for testing
func createTestFragmentDelete(t *testing.T, repo *FragmentRepository) graphid.GraphID {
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

// createTestNodeFragmentDelete creates a node ID for testing
func createTestNodeFragmentDelete(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// createTestEdgeFragmentDelete creates an edge ID for testing
func createTestEdgeFragmentDelete(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_EDGE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// ============================================================================
// TESTS
// ============================================================================

func TestDelete_FragmentWithNodesAndEdges_DeletesEverything(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment
	fragmentId := createTestFragmentDelete(t, repo)

	// Add 2 nodes
	node1 := createTestNodeFragmentDelete(1001)
	node2 := createTestNodeFragmentDelete(1002)
	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}
	err = repo.AddNodeInclusion(fragmentId, node2)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Add 2 edges
	edge1 := createTestEdgeFragmentDelete(2001)
	edge2 := createTestEdgeFragmentDelete(2002)
	err = repo.AddEdgeInclusion(fragmentId, edge1)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}
	err = repo.AddEdgeInclusion(fragmentId, edge2)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify fragment metadata deleted
	key := fragmentId.Marshall()
	if repo.fragmentStore.Has(key) {
		t.Error("Fragment metadata should be deleted")
	}

	// Verify node memberships deleted
	exists, _ := repo.NodeExistsInFragment(fragmentId, node1)
	if exists {
		t.Error("Node1 membership should be deleted")
	}
	exists, _ = repo.NodeExistsInFragment(fragmentId, node2)
	if exists {
		t.Error("Node2 membership should be deleted")
	}

	// Verify edge memberships deleted
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge1)
	if exists {
		t.Error("Edge1 membership should be deleted")
	}
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge2)
	if exists {
		t.Error("Edge2 membership should be deleted")
	}

	// Verify reverse relations deleted
	fragments, _ := repo.GetFragmentsContainingEntity(node1)
	if len(fragments) > 0 {
		t.Error("Node1 reverse relations should be deleted")
	}
	fragments, _ = repo.GetFragmentsContainingEntity(edge1)
	if len(fragments) > 0 {
		t.Error("Edge1 reverse relations should be deleted")
	}
}

func TestDelete_EmptyFragment_DeletesMetadata(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with no inclusions
	fragmentId := createTestFragmentDelete(t, repo)

	// Delete fragment
	err := repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify metadata deleted
	key := fragmentId.Marshall()
	if repo.fragmentStore.Has(key) {
		t.Error("Fragment metadata should be deleted")
	}

	// Verify GetByID fails
	_, err = repo.GetByID(fragmentId)
	if err == nil {
		t.Error("GetByID should fail after deletion")
	}
	var notFoundErr ErrEntityNotFound
	if _, ok := err.(ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound, got: %v", err)
	}
	_ = notFoundErr
}

func TestDelete_NonExistentFragment_IsIdempotent(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Delete a non-existent fragment — must succeed silently (idempotent)
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(999999),
		MachineId:  1,
	}
	err := repo.Delete(nonExistentFragmentId)
	if err != nil {
		t.Fatalf("Delete of non-existent fragment should return nil, got: %v", err)
	}

	// Second call must also succeed
	err = repo.Delete(nonExistentFragmentId)
	if err != nil {
		t.Fatalf("Second delete of non-existent fragment should return nil, got: %v", err)
	}
}

func TestDelete_VerifiesFragmentMetadataRemoved(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with one node
	fragmentId := createTestFragmentDelete(t, repo)
	node1 := createTestNodeFragmentDelete(3001)
	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Verify fragment exists before deletion
	key := fragmentId.Marshall()
	if !repo.fragmentStore.Has(key) {
		t.Fatal("Fragment should exist before deletion")
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify fragment metadata removed
	if repo.fragmentStore.Has(key) {
		t.Error("Fragment metadata should be removed from fragmentStore")
	}

	// Verify GetByID fails
	_, err = repo.GetByID(fragmentId)
	if err == nil {
		t.Error("GetByID should fail after deletion")
	}
}

func TestDelete_VerifiesNodeMembershipsRemoved(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with 3 nodes
	fragmentId := createTestFragmentDelete(t, repo)
	node1 := createTestNodeFragmentDelete(4001)
	node2 := createTestNodeFragmentDelete(4002)
	node3 := createTestNodeFragmentDelete(4003)

	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}
	err = repo.AddNodeInclusion(fragmentId, node2)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}
	err = repo.AddNodeInclusion(fragmentId, node3)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Verify nodes exist before deletion
	exists, _ := repo.NodeExistsInFragment(fragmentId, node1)
	if !exists {
		t.Fatal("Node1 should exist before deletion")
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify all node memberships removed
	exists, _ = repo.NodeExistsInFragment(fragmentId, node1)
	if exists {
		t.Error("Node1 membership should be removed")
	}
	exists, _ = repo.NodeExistsInFragment(fragmentId, node2)
	if exists {
		t.Error("Node2 membership should be removed")
	}
	exists, _ = repo.NodeExistsInFragment(fragmentId, node3)
	if exists {
		t.Error("Node3 membership should be removed")
	}
}

func TestDelete_VerifiesEdgeMembershipsRemoved(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with 3 edges
	fragmentId := createTestFragmentDelete(t, repo)
	edge1 := createTestEdgeFragmentDelete(5001)
	edge2 := createTestEdgeFragmentDelete(5002)
	edge3 := createTestEdgeFragmentDelete(5003)

	err := repo.AddEdgeInclusion(fragmentId, edge1)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}
	err = repo.AddEdgeInclusion(fragmentId, edge2)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}
	err = repo.AddEdgeInclusion(fragmentId, edge3)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Verify edges exist before deletion
	exists, _ := repo.EdgeExistsInFragment(fragmentId, edge1)
	if !exists {
		t.Fatal("Edge1 should exist before deletion")
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify all edge memberships removed
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge1)
	if exists {
		t.Error("Edge1 membership should be removed")
	}
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge2)
	if exists {
		t.Error("Edge2 membership should be removed")
	}
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge3)
	if exists {
		t.Error("Edge3 membership should be removed")
	}
}

func TestDelete_VerifiesReverseRelationsRemoved(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with node and edge
	fragmentId := createTestFragmentDelete(t, repo)
	node1 := createTestNodeFragmentDelete(6001)
	edge1 := createTestEdgeFragmentDelete(6002)

	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}
	err = repo.AddEdgeInclusion(fragmentId, edge1)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Verify reverse relations exist before deletion
	fragments, _ := repo.GetFragmentsContainingEntity(node1)
	if len(fragments) == 0 {
		t.Fatal("Node1 should have reverse relation before deletion")
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify reverse relations removed
	fragments, _ = repo.GetFragmentsContainingEntity(node1)
	if len(fragments) > 0 {
		t.Error("Node1 reverse relations should be removed")
	}
	fragments, _ = repo.GetFragmentsContainingEntity(edge1)
	if len(fragments) > 0 {
		t.Error("Edge1 reverse relations should be removed")
	}
}

func TestDelete_GetNodeIdsFailsAfterDelete(t *testing.T) {
	repo, cleanup := setupFragmentDeleteTest(t)
	defer cleanup()

	// Create fragment with nodes
	fragmentId := createTestFragmentDelete(t, repo)
	node1 := createTestNodeFragmentDelete(7001)
	node2 := createTestNodeFragmentDelete(7002)

	err := repo.AddNodeInclusion(fragmentId, node1)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}
	err = repo.AddNodeInclusion(fragmentId, node2)
	if err != nil {
		t.Fatalf("AddNodeInclusion failed: %v", err)
	}

	// Verify GetNodeIds works before deletion
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds should work before deletion: %v", err)
	}
	if len(nodeIds) != 2 {
		t.Fatalf("Expected 2 nodes, got %d", len(nodeIds))
	}

	// Delete fragment
	err = repo.Delete(fragmentId)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Verify GetNodeIds fails after deletion
	_, err = repo.GetNodeIds(fragmentId)
	if err == nil {
		t.Error("GetNodeIds should fail after fragment deletion")
	}
	if _, ok := err.(ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound, got: %v", err)
	}

	// Verify GetEdgeIds also fails
	_, err = repo.GetEdgeIds(fragmentId)
	if err == nil {
		t.Error("GetEdgeIds should fail after fragment deletion")
	}
}
