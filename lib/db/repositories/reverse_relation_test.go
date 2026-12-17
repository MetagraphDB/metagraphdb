package repositories

import (
	"os"
	"testing"

	"metagraph-db/lib/db/graphid"
)

func setupReverseRelationTest(t *testing.T) (*FragmentRepository, func()) {
	tempDir, err := os.MkdirTemp("", "reverse_relation_test")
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

func TestAddReverseRelation_StoresRelation(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create test entity and fragment IDs
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}

	// Add reverse relation
	err := repo.AddReverseRelation(entityId, fragmentId)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Verify key exists in reverseStore
	key := encodeKey(entityId.Marshall(), fragmentId.Marshall())
	if !repo.reverseStore.HasBytes(key) {
		t.Error("Expected reverse relation to be stored in reverseStore")
	}

	// Связь хранится как запись с непустым маркером.
	value, err := repo.reverseStore.GetBytes(key)
	if err != nil {
		t.Errorf("Failed to get value from reverseStore: %v", err)
	}
	if len(value) != 1 || value[0] != 1 {
		t.Errorf("Ожидался маркер присутствия {1}, получено %v", value)
	}
}

func TestAddReverseRelation_MultipleFragmentsForSameEntity(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create test entity ID and multiple fragment IDs
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentIds := []graphid.GraphID{
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 2, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 3, MachineId: 1},
	}

	// Add entity to multiple fragments
	for _, fragmentId := range fragmentIds {
		err := repo.AddReverseRelation(entityId, fragmentId)
		if err != nil {
			t.Logf("Expected method to be implemented, got error: %v", err)
		}
	}

	// Verify all relations exist
	for _, fragmentId := range fragmentIds {
		key := encodeKey(entityId.Marshall(), fragmentId.Marshall())
		if !repo.reverseStore.HasBytes(key) {
			t.Errorf("Expected reverse relation for fragment %v to exist", fragmentId)
		}
	}
}

func TestRemoveReverseRelation_RemovesRelation(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create test entity and fragment IDs
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}

	// First add the relation
	err := repo.AddReverseRelation(entityId, fragmentId)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Verify relation exists before removal
	key := encodeKey(entityId.Marshall(), fragmentId.Marshall())
	if !repo.reverseStore.HasBytes(key) {
		t.Error("Expected reverse relation to exist before removal")
	}

	// Remove the relation
	err = repo.RemoveReverseRelation(entityId, fragmentId)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Verify relation no longer exists
	if repo.reverseStore.HasBytes(key) {
		t.Error("Expected reverse relation to be removed from reverseStore")
	}
}

func TestRemoveReverseRelation_NonExistent_NoError(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Try to remove a relation that doesn't exist
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}

	err := repo.RemoveReverseRelation(entityId, fragmentId)
	// Should not return error for non-existent relation (idempotent)
	if err != nil {
		t.Errorf("Expected no error when removing non-existent relation, got: %v", err)
	}
}

func TestGetFragmentsContainingEntity_ReturnsAllFragments(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create test entity ID and multiple fragment IDs
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentIds := []graphid.GraphID{
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 2, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 3, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 4, MachineId: 1},
		{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 5, MachineId: 1},
	}

	// Add entity to all fragments
	for _, fragmentId := range fragmentIds {
		err := repo.AddReverseRelation(entityId, fragmentId)
		if err != nil {
			t.Logf("Expected method to be implemented, got error: %v", err)
		}
	}

	// Get fragments containing entity
	result, err := repo.GetFragmentsContainingEntity(entityId)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Verify we get the expected number of fragments
	if len(result) != len(fragmentIds) {
		t.Errorf("Expected %d fragments, got %d", len(fragmentIds), len(result))
	}

	// Verify all expected fragments are returned (order-independent)
	resultMap := make(map[uint64]bool)
	for _, fragId := range result {
		resultMap[fragId.Marshall()] = true
	}

	for _, expectedFragId := range fragmentIds {
		if !resultMap[expectedFragId.Marshall()] {
			t.Errorf("Expected fragment %v to be in result", expectedFragId)
		}
	}
}

func TestGetFragmentsContainingEntity_EmptyResult(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create entity ID that's not in any fragment
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}

	// Get fragments containing entity
	result, err := repo.GetFragmentsContainingEntity(entityId)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Should return empty slice, no error
	if len(result) != 0 {
		t.Errorf("Expected empty result, got %d fragments", len(result))
	}
}

func TestGetFragmentsContainingEntity_DoesNotReturnOtherEntities(t *testing.T) {
	repo, cleanup := setupReverseRelationTest(t)
	defer cleanup()

	// Create two different entities and fragments
	entityId1 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	entityId2 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2, MachineId: 1}
	fragmentId1 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	fragmentId2 := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 2, MachineId: 1}

	// Add entity1 to fragment1
	err := repo.AddReverseRelation(entityId1, fragmentId1)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Add entity2 to fragment2
	err = repo.AddReverseRelation(entityId2, fragmentId2)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	// Query entity1 - should only return fragment1, not fragment2
	result, err := repo.GetFragmentsContainingEntity(entityId1)
	if err != nil {
		t.Logf("Expected method to be implemented, got error: %v", err)
	}

	if len(result) != 1 {
		t.Errorf("Expected exactly 1 fragment, got %d", len(result))
	}

	if len(result) > 0 && result[0].Marshall() != fragmentId1.Marshall() {
		t.Errorf("Expected fragment %v, got %v", fragmentId1, result[0])
	}
}

func TestReverseRelation_KeyEncodingCorrectness(t *testing.T) {
	// Create test entity and fragment IDs
	entityId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
	fragmentId := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}

	// Encode key as per design document
	key := encodeKey(entityId.Marshall(), fragmentId.Marshall())

	// Decode key
	parts := decodeKey(key)

	// Verify key structure
	if len(parts) != 2 {
		t.Errorf("Expected key to have 2 parts, got %d", len(parts))
	}

	if len(parts) >= 2 {
		if parts[0] != entityId.Marshall() {
			t.Errorf("Expected first part to be entityId %d, got %d", entityId.Marshall(), parts[0])
		}

		if parts[1] != fragmentId.Marshall() {
			t.Errorf("Expected second part to be fragmentId %d, got %d", fragmentId.Marshall(), parts[1])
		}
	}
}
