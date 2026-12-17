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

// setupDeleteInclusionsTest creates a test repository and cleanup function
func setupDeleteInclusionsTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "delete_inclusions_test")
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

// createTestFragmentDeleteInclusions creates a fragment and returns its ID
func createTestFragmentDeleteInclusions(t *testing.T, repo *FragmentRepository) graphid.GraphID {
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

// createTestNodeDeleteInclusions creates a node GraphID with the given entity ID
func createTestNodeDeleteInclusions(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// createTestEdgeDeleteInclusions creates an edge GraphID with the given entity ID
func createTestEdgeDeleteInclusions(entityId uint32) graphid.GraphID {
	return graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_EDGE,
		EntityId:   graphid.EntityId(entityId),
		MachineId:  1,
	}
}

// createFragmentWithInclusions creates a fragment with specified number of nodes and edges
func createFragmentWithInclusions(t *testing.T, repo *FragmentRepository, nodeCount, edgeCount int) (graphid.GraphID, []graphid.GraphID, []graphid.GraphID) {
	t.Helper()

	fragmentId := createTestFragmentDeleteInclusions(t, repo)

	var nodeIds []graphid.GraphID
	for i := 0; i < nodeCount; i++ {
		nodeId := createTestNodeDeleteInclusions(uint32(100 + i))
		err := repo.AddNodeInclusion(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("Failed to add node %d: %v", i, err)
		}
		nodeIds = append(nodeIds, nodeId)
	}

	var edgeIds []graphid.GraphID
	for i := 0; i < edgeCount; i++ {
		edgeId := createTestEdgeDeleteInclusions(uint32(200 + i))
		err := repo.AddEdgeInclusion(fragmentId, edgeId)
		if err != nil {
			t.Fatalf("Failed to add edge %d: %v", i, err)
		}
		edgeIds = append(edgeIds, edgeId)
	}

	return fragmentId, nodeIds, edgeIds
}

// verifyNoNodeMembership checks that no nodes exist in fragment membership
func verifyNoNodeMembership(t *testing.T, repo *FragmentRepository, fragmentId graphid.GraphID, nodeIds []graphid.GraphID) {
	t.Helper()

	for _, nodeId := range nodeIds {
		exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("NodeExistsInFragment failed for node %v: %v", nodeId, err)
		}
		if exists {
			t.Errorf("Node %v should not exist in fragment membership", nodeId)
		}
	}
}

// verifyNoEdgeMembership checks that no edges exist in fragment membership
func verifyNoEdgeMembership(t *testing.T, repo *FragmentRepository, fragmentId graphid.GraphID, edgeIds []graphid.GraphID) {
	t.Helper()

	for _, edgeId := range edgeIds {
		exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
		if err != nil {
			t.Fatalf("EdgeExistsInFragment failed for edge %v: %v", edgeId, err)
		}
		if exists {
			t.Errorf("Edge %v should not exist in fragment membership", edgeId)
		}
	}
}

// verifyNoReverseRelations checks that entities no longer have reverse relations to fragment
func verifyNoReverseRelations(t *testing.T, repo *FragmentRepository, entityIds []graphid.GraphID, fragmentId graphid.GraphID) {
	t.Helper()

	for _, entityId := range entityIds {
		fragments, err := repo.GetFragmentsContainingEntity(entityId)
		if err != nil {
			t.Fatalf("GetFragmentsContainingEntity failed for entity %v: %v", entityId, err)
		}

		for _, fid := range fragments {
			if fid == fragmentId {
				t.Errorf("Entity %v should not have reverse relation to fragment %v", entityId, fragmentId)
			}
		}
	}
}

// ============================================================================
// TEST CASES
// ============================================================================

func TestDeleteInclusions_EmptyFragment_Succeeds(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId := createTestFragmentDeleteInclusions(t, repo)

	// Delete inclusions from empty fragment
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Errorf("DeleteInclusions should succeed on empty fragment, got error: %v", err)
	}
}

func TestDeleteInclusions_OnlyNodes_RemovesAll(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, nodeIds, _ := createFragmentWithInclusions(t, repo, 3, 0)

	// Delete all inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify all nodes removed
	verifyNoNodeMembership(t, repo, fragmentId, nodeIds)
}

func TestDeleteInclusions_OnlyEdges_RemovesAll(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, _, edgeIds := createFragmentWithInclusions(t, repo, 0, 3)

	// Delete all inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify all edges removed
	verifyNoEdgeMembership(t, repo, fragmentId, edgeIds)
}

func TestDeleteInclusions_MixedInclusions_RemovesAll(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, nodeIds, edgeIds := createFragmentWithInclusions(t, repo, 2, 3)

	// Delete all inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify all nodes and edges removed
	verifyNoNodeMembership(t, repo, fragmentId, nodeIds)
	verifyNoEdgeMembership(t, repo, fragmentId, edgeIds)
}

func TestDeleteInclusions_RemovesAllNodeMembership(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, nodeIds, _ := createFragmentWithInclusions(t, repo, 3, 0)

	// Verify nodes exist before deletion
	for _, nodeId := range nodeIds {
		exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("NodeExistsInFragment failed: %v", err)
		}
		if !exists {
			t.Error("Node should exist before deletion")
		}
	}

	// Delete inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify membership removed
	verifyNoNodeMembership(t, repo, fragmentId, nodeIds)
}

func TestDeleteInclusions_RemovesAllEdgeMembership(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, _, edgeIds := createFragmentWithInclusions(t, repo, 0, 3)

	// Verify edges exist before deletion
	for _, edgeId := range edgeIds {
		exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
		if err != nil {
			t.Fatalf("EdgeExistsInFragment failed: %v", err)
		}
		if !exists {
			t.Error("Edge should exist before deletion")
		}
	}

	// Delete inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify membership removed
	verifyNoEdgeMembership(t, repo, fragmentId, edgeIds)
}

func TestDeleteInclusions_RemovesReverseRelations(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, nodeIds, edgeIds := createFragmentWithInclusions(t, repo, 2, 2)

	// Combine all entity IDs
	var allEntityIds []graphid.GraphID
	allEntityIds = append(allEntityIds, nodeIds...)
	allEntityIds = append(allEntityIds, edgeIds...)

	// Verify reverse relations exist before deletion
	for _, entityId := range allEntityIds {
		fragments, err := repo.GetFragmentsContainingEntity(entityId)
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
			t.Error("Reverse relation should exist before deletion")
		}
	}

	// Delete inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify reverse relations removed
	verifyNoReverseRelations(t, repo, allEntityIds, fragmentId)
}

func TestDeleteInclusions_NonExistentFragment_ReturnsError(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	// Create non-existent fragment ID
	nonExistentFragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(999999),
		MachineId:  1,
	}

	// Try to delete inclusions from non-existent fragment
	err := repo.DeleteInclusions(nonExistentFragmentId)
	if err == nil {
		t.Error("DeleteInclusions should return error for non-existent fragment")
	}
}

func TestDeleteInclusions_Idempotent_SecondCallSucceeds(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, _, _ := createFragmentWithInclusions(t, repo, 2, 2)

	// First deletion
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("First DeleteInclusions failed: %v", err)
	}

	// Second deletion (should succeed - idempotent)
	err = repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Errorf("Second DeleteInclusions should succeed (idempotent), got error: %v", err)
	}
}

func TestDeleteInclusions_AfterCall_GetNodeIdsEmpty(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, _, _ := createFragmentWithInclusions(t, repo, 3, 2)

	// Delete inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify GetNodeIds returns empty
	nodeIds, err := repo.GetNodeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetNodeIds failed: %v", err)
	}

	if len(nodeIds) != 0 {
		t.Errorf("GetNodeIds should return empty slice, got %d nodes", len(nodeIds))
	}
}

func TestDeleteInclusions_AfterCall_GetEdgeIdsEmpty(t *testing.T) {
	repo, cleanup := setupDeleteInclusionsTest(t)
	defer cleanup()

	fragmentId, _, _ := createFragmentWithInclusions(t, repo, 2, 3)

	// Delete inclusions
	err := repo.DeleteInclusions(fragmentId)
	if err != nil {
		t.Fatalf("DeleteInclusions failed: %v", err)
	}

	// Verify GetEdgeIds returns empty
	edgeIds, err := repo.GetEdgeIds(fragmentId)
	if err != nil {
		t.Fatalf("GetEdgeIds failed: %v", err)
	}

	if len(edgeIds) != 0 {
		t.Errorf("GetEdgeIds should return empty slice, got %d edges", len(edgeIds))
	}
}
