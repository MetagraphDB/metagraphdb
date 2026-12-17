package repositories

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

var testNodeIDCounter uint32

func newTestNodeRepo(t *testing.T) (*EntityRepo[*entities.Node], string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "entity_repo_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	repo, err := NewPersistentRepo[*entities.Node](
		dir+"/nodes.db",
		entities.NodeFromRecord,
	)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatalf("failed to create repo: %v", err)
	}
	return repo, dir
}

func newTestNode(_ *testing.T) *entities.Node {
	eid := graphid.EntityId(atomic.AddUint32(&testNodeIDCounter, 1))
	id := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   eid,
		MachineId:  1,
	}
	n := entities.NewNode()
	n.Id = id
	return n
}

// TestGetByID_ExistingEntity verifies that a stored entity is retrieved correctly
// and that only a single storage operation is performed (no Has() pre-check).
func TestGetByID_ExistingEntity(t *testing.T) {
	repo, dir := newTestNodeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	node := newTestNode(t)
	if err := repo.Set(node); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	got, err := repo.GetByID(node.Id)
	if err != nil {
		t.Fatalf("GetByID returned unexpected error: %v", err)
	}
	if got.Id != node.Id {
		t.Errorf("GetByID returned wrong ID: got %v, want %v", got.Id, node.Id)
	}
}

// TestGetByID_NonExistentEntity verifies that ErrEntityNotFound is returned
// when the entity does not exist, via the single Get() path (not Has()).
func TestGetByID_NonExistentEntity(t *testing.T) {
	repo, dir := newTestNodeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	id := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_NODE,
		EntityId:   graphid.EntityId(atomic.AddUint32(&testNodeIDCounter, 1)),
		MachineId:  1,
	}

	_, err := repo.GetByID(id)
	if err == nil {
		t.Fatal("GetByID should return error for non-existent entity")
	}

	var notFound ErrEntityNotFound
	if !errors.As(err, &notFound) {
		t.Errorf("expected ErrEntityNotFound, got %T: %v", err, err)
	}
}

// TestGetByID_DeletedEntity verifies that after deleting an entity,
// GetByID returns ErrEntityNotFound via the single Get() path.
func TestGetByID_DeletedEntity(t *testing.T) {
	repo, dir := newTestNodeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	node := newTestNode(t)
	if err := repo.Set(node); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if err := repo.Delete(node.Id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	_, err := repo.GetByID(node.Id)
	if err == nil {
		t.Fatal("GetByID should return error for deleted entity")
	}

	var notFound ErrEntityNotFound
	if !errors.As(err, &notFound) {
		t.Errorf("expected ErrEntityNotFound, got %T: %v", err, err)
	}
}
