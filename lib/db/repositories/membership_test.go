package repositories

import (
	"metagraph-db/lib/db/graphid"
	"os"
	"testing"
)

func setupMembershipTestRepository(t *testing.T) (*FragmentRepository, func()) {
	t.Helper()

	baseDir, err := os.MkdirTemp("", "membership_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	repo, err := NewFragmentRepository(baseDir)
	if err != nil {
		os.RemoveAll(baseDir)
		t.Fatalf("Failed to create repository: %v", err)
	}

	cleanup := func() {
		repo.Close()
		os.RemoveAll(baseDir)
	}

	return repo, cleanup
}

func TestNodeExistsInFragment_ReturnsFalseForNonExistentNode(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment returned error: %v", err)
	}
	if exists {
		t.Errorf("Expected node not to exist in fragment, but it does")
	}
}

func TestNodeExistsInFragment_ReturnsTrueForExistingNode(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	err := repo.SaveNodeMembership(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment returned error: %v", err)
	}
	if !exists {
		t.Errorf("Expected node to exist in fragment, but it doesn't")
	}
}

func TestEdgeExistsInFragment_ReturnsFalseForNonExistentEdge(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	edgeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 3, MachineId: 1}

	exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment returned error: %v", err)
	}
	if exists {
		t.Errorf("Expected edge not to exist in fragment, but it does")
	}
}

func TestEdgeExistsInFragment_ReturnsTrueForExistingEdge(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	edgeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 3, MachineId: 1}

	err := repo.SaveEdgeMembership(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment returned error: %v", err)
	}
	if !exists {
		t.Errorf("Expected edge to exist in fragment, but it doesn't")
	}
}

func TestSaveNodeMembership_SavesCorrectMapping(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	err := repo.SaveNodeMembership(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment returned error: %v", err)
	}
	if !exists {
		t.Errorf("Expected node to exist after SaveNodeMembership")
	}
}

func TestSaveEdgeMembership_SavesCorrectMapping(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	edgeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 3, MachineId: 1}

	err := repo.SaveEdgeMembership(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment returned error: %v", err)
	}
	if !exists {
		t.Errorf("Expected edge to exist after SaveEdgeMembership")
	}
}

func TestMultipleNodeMemberships_AllCoexist(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId1 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}
	nodeId2 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 3, MachineId: 1}
	nodeId3 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 4, MachineId: 1}

	nodeIds := []graphid.GraphID{nodeId1, nodeId2, nodeId3}

	for i, nodeId := range nodeIds {
		err := repo.SaveNodeMembership(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("Failed to save membership %d: %v", i, err)
		}
	}

	for i, nodeId := range nodeIds {
		exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
		if err != nil {
			t.Fatalf("NodeExistsInFragment failed for node %d: %v", i, err)
		}
		if !exists {
			t.Errorf("Node %d should exist in fragment", i)
		}
	}
}

func TestMembershipCheck_DoesNotCrossNodeAndEdgeStores(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	err := repo.SaveNodeMembership(fragmentId, entityId)
	if err != nil {
		t.Fatalf("Failed to save node membership: %v", err)
	}

	edgeExists, err := repo.EdgeExistsInFragment(fragmentId, entityId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment returned error: %v", err)
	}
	if edgeExists {
		t.Errorf("Node membership should not appear in edge store")
	}

	nodeExists, err := repo.NodeExistsInFragment(fragmentId, entityId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment returned error: %v", err)
	}
	if !nodeExists {
		t.Errorf("Node membership should exist in node store")
	}
}

func TestDeleteNodeMembership_RemovesRecord(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	err := repo.SaveNodeMembership(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	err = repo.DeleteNodeMembership(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to delete membership: %v", err)
	}

	exists, err := repo.NodeExistsInFragment(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("NodeExistsInFragment returned error: %v", err)
	}
	if exists {
		t.Errorf("Expected membership to be deleted, but it still exists")
	}
}

func TestDeleteEdgeMembership_RemovesRecord(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	edgeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 3, MachineId: 1}

	err := repo.SaveEdgeMembership(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	err = repo.DeleteEdgeMembership(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("Failed to delete membership: %v", err)
	}

	exists, err := repo.EdgeExistsInFragment(fragmentId, edgeId)
	if err != nil {
		t.Fatalf("EdgeExistsInFragment returned error: %v", err)
	}
	if exists {
		t.Errorf("Expected membership to be deleted, but it still exists")
	}
}

func TestMembershipKeyEncoding_UsesCorrectFormat(t *testing.T) {
	repo, cleanup := setupMembershipTestRepository(t)
	defer cleanup()

	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	nodeId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}

	err := repo.SaveNodeMembership(fragmentId, nodeId)
	if err != nil {
		t.Fatalf("Failed to save membership: %v", err)
	}

	// Verify the key exists in the membership store
	membershipKey := encodeKey(fragmentId.Marshall(), nodeId.Marshall())
	if !repo.nodeMembershipStore.HasBytes(membershipKey) {
		t.Errorf("Membership key should exist in nodeMembershipStore")
	}
}
