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

// setupEdgeInclusionTest creates a test repository and cleanup function
func setupEdgeInclusionTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "edge_inclusion_test")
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

// createTestFragmentEdgeInclusion creates a fragment and returns its ID
func createTestFragmentEdgeInclusion(t *testing.T, repo *FragmentRepository) graphid.GraphID {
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

// createTestEdgeEdgeInclusion creates an edge GraphID with the given entity ID
func createTestEdgeEdgeInclusion(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_EDGE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// addEdgeToFragmentEdgeInclusion adds an edge to a fragment
func addEdgeToFragmentEdgeInclusion(t *testing.T, repo *FragmentRepository, fragmentId, edgeId graphid.GraphID) {
	t.Helper()

	err := repo.AddEdgeInclusion(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to add edge to fragment: %v", err)
	}
}

// removeEdgeFromFragmentEdgeInclusion removes an edge from a fragment
func removeEdgeFromFragmentEdgeInclusion(t *testing.T, repo *FragmentRepository, fragmentId, edgeId graphid.GraphID) {
	t.Helper()

	err := repo.RemoveEdgeInclusion(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to remove edge from fragment: %v", err)
	}
}

// verifyEdgeNotInMembership verifies that an edge is not in the membership store
func verifyEdgeNotInMembership(t *testing.T, repo *FragmentRepository, fragmentId, edgeId graphid.GraphID) {
	t.Helper()

	exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment failed: %v", err)
	}

	if exists {
		t.Error("Edge should not exist in membership store")
	}
}

// ============================================================================
// ADD EDGE INCLUSION TEST CASES
// ============================================================================

func TestAddEdgeInclusion_FirstEdge_SavesMembership(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add first edge to fragment
	err := repo.AddEdgeInclusion(fragmentId, edge)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Verify edge exists in membership
	exists, err := repo.EdgeExistsInFragment(fragmentId, edge)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment failed: %v", err)
	}
	if !exists {
		t.Error("Edge should exist in fragment after AddEdgeInclusion")
	}
}

func TestAddEdgeInclusion_MultipleEdges_AllMembershipsExist(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge1 := createTestEdgeEdgeInclusion(100)
	edge2 := createTestEdgeEdgeInclusion(200)
	edge3 := createTestEdgeEdgeInclusion(300)

	// Add three edges
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge1)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge2)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge3)

	// Verify all edges have membership
	for _, edge := range []graphid.GraphID{edge1, edge2, edge3} {
		exists, err := repo.EdgeExistsInFragment(fragmentId, edge)
		if err != nil {
			t.Fatalf("EdgeExistsInFragment failed: %v", err)
		}
		if !exists {
			t.Errorf("Edge %v should exist in fragment", edge)
		}
	}

	// Verify GetEdgeIds returns all three
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}
	if len(edgeIds) != 3 {
		t.Errorf("Expected 3 edges, got %d", len(edgeIds))
	}
}

func TestAddEdgeInclusion_DuplicateEdge_ReturnsError(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add edge first time
	err := repo.AddEdgeInclusion(fragmentId, edge)
	if err != nil {
		t.Fatalf("AddEdgeInclusion (first) failed: %v", err)
	}

	// Try to add same edge again
	err = repo.AddEdgeInclusion(fragmentId, edge)
	if err == nil {
		t.Error("Expected error when adding duplicate edge, got nil")
	}
}

func TestAddEdgeInclusion_SavesMembership(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add edge to fragment
	err := repo.AddEdgeInclusion(fragmentId, edge)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Verify membership exists
	exists, err := repo.EdgeExistsInFragment(fragmentId, edge)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment failed: %v", err)
	}
	if !exists {
		t.Error("Edge should exist in membership store")
	}
}

func TestAddEdgeInclusion_AddsReverseRelation(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add edge to fragment
	err := repo.AddEdgeInclusion(fragmentId, edge)
	if err != nil {
		t.Fatalf("AddEdgeInclusion failed: %v", err)
	}

	// Verify reverse relation exists
	fragments, err := repo.GetFragmentsContainingEntity(edge)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	found := false
	for _, fid := range fragments {
		if fid == fragmentId {
			found = true
			break
		}
	}

	if !found {
		t.Error("Reverse relation not found for edge")
	}
}

func TestAddEdgeInclusion_NonExistentFragment_ReturnsError(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	// Create non-existent fragment ID
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(999999),
		MachineId:  1,
	}
	edge := createTestEdgeEdgeInclusion(100)

	// Try to add edge to non-existent fragment
	err := repo.AddEdgeInclusion(nonExistentFragmentId, edge)
	if err == nil {
		t.Error("Expected error when adding edge to non-existent fragment, got nil")
	}
}

// ============================================================================
// REMOVE EDGE INCLUSION TEST CASES
// ============================================================================

func TestRemoveEdgeInclusion_RemovesMembership(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add edge
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge)

	// Remove edge
	removeEdgeFromFragmentEdgeInclusion(t, repo, fragmentId, edge)

	// Verify membership is removed
	verifyEdgeNotInMembership(t, repo, fragmentId, edge)
}

func TestRemoveEdgeInclusion_RemovesReverseRelation(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add edge
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge)

	// Remove edge
	removeEdgeFromFragmentEdgeInclusion(t, repo, fragmentId, edge)

	// Verify reverse relation is removed
	fragments, err := repo.GetFragmentsContainingEntity(edge)
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}

	for _, fid := range fragments {
		if fid == fragmentId {
			t.Error("Reverse relation should be removed for edge")
		}
	}
}

func TestRemoveEdgeInclusion_NonExistentEdge_ReturnsError(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge1 := createTestEdgeEdgeInclusion(100)
	edge2 := createTestEdgeEdgeInclusion(200)

	// Add only edge1
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge1)

	// Try to remove edge2 (not in fragment)
	err := repo.RemoveEdgeInclusion(fragmentId, edge2)
	if err == nil {
		t.Error("Expected error when removing non-existent edge, got nil")
	}
}

func TestRemoveEdgeInclusion_MultipleEdges_OnlyRemovesTarget(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge1 := createTestEdgeEdgeInclusion(100)
	edge2 := createTestEdgeEdgeInclusion(200)
	edge3 := createTestEdgeEdgeInclusion(300)

	// Add three edges
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge1)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge2)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge3)

	// Remove middle edge
	removeEdgeFromFragmentEdgeInclusion(t, repo, fragmentId, edge2)

	// Verify edge2 removed
	verifyEdgeNotInMembership(t, repo, fragmentId, edge2)

	// Verify edge1 and edge3 still exist
	exists, _ := repo.EdgeExistsInFragment(fragmentId, edge1)
	if !exists {
		t.Error("Edge1 should still exist")
	}
	exists, _ = repo.EdgeExistsInFragment(fragmentId, edge3)
	if !exists {
		t.Error("Edge3 should still exist")
	}
}

// ============================================================================
// GET EDGE IDS TEST CASES
// ============================================================================

func TestGetEdgeIds_EmptyFragment_ReturnsEmptySlice(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)

	// Get edge IDs from empty fragment
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}

	// Verify empty slice returned
	if len(edgeIds) != 0 {
		t.Errorf("Expected empty slice, got %d elements", len(edgeIds))
	}
}

func TestGetEdgeIds_SingleEdge_ReturnsOneId(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge := createTestEdgeEdgeInclusion(100)

	// Add one edge to fragment
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge)

	// Get edge IDs
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}

	// Verify one ID returned
	if len(edgeIds) != 1 {
		t.Fatalf("Expected 1 edge ID, got %d", len(edgeIds))
	}

	// Verify correct edge ID returned
	if edgeIds[0] != edge {
		t.Errorf("Expected edge ID %v, got %v", edge, edgeIds[0])
	}
}

func TestGetEdgeIds_MultipleEdges_ReturnsAll(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge1 := createTestEdgeEdgeInclusion(100)
	edge2 := createTestEdgeEdgeInclusion(200)
	edge3 := createTestEdgeEdgeInclusion(300)

	// Add edges
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge1)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge2)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge3)

	// Get edge IDs
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}

	// Verify three IDs returned
	if len(edgeIds) != 3 {
		t.Fatalf("Expected 3 edge IDs, got %d", len(edgeIds))
	}
}

func TestGetEdgeIds_AfterRemoval_ReflectsChanges(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	fragmentId := createTestFragmentEdgeInclusion(t, repo)
	edge1 := createTestEdgeEdgeInclusion(100)
	edge2 := createTestEdgeEdgeInclusion(200)
	edge3 := createTestEdgeEdgeInclusion(300)

	// Add edges
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge1)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge2)
	addEdgeToFragmentEdgeInclusion(t, repo, fragmentId, edge3)

	// Remove middle edge
	removeEdgeFromFragmentEdgeInclusion(t, repo, fragmentId, edge2)

	// Get edge IDs
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}

	// Verify two IDs returned
	if len(edgeIds) != 2 {
		t.Fatalf("Expected 2 edge IDs after removal, got %d", len(edgeIds))
	}
}

func TestGetEdgeIds_NonExistentFragment_ReturnsError(t *testing.T) {
	repo, cleanup := setupEdgeInclusionTest(t)
	defer cleanup()

	// Create non-existent fragment ID
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(999999),
		MachineId:  1,
	}

	// Try to get edge IDs from non-existent fragment
	_, err := repo.GetEdgeIds(nonExistentFragmentId)
	if err == nil {
		t.Error("Expected error for non-existent fragment, got nil")
	}
}
