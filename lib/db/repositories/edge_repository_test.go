package repositories

import (
	"os"
	"sync/atomic"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

var testEdgeIDCounter uint32

func newTestEdgeRepo(t *testing.T) (*EdgeRepository, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "edge_repo_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	repo, err := NewEdgeRepository(dir)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatalf("failed to create EdgeRepository: %v", err)
	}
	return repo, dir
}

func newTestGraphID(entityType graphid.EntityType) graphid.GraphID {
	eid := graphid.EntityId(atomic.AddUint32(&testEdgeIDCounter, 1))
	return graphid.GraphID{
		EntityType: entityType,
		EntityId:   eid,
		MachineId:  1,
	}
}

func newTestEdge(t *testing.T) (*entities.Edge, *entities.Node, *entities.Node) {
	t.Helper()
	fromNode := entities.NewNode()
	fromNode.Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)

	toNode := entities.NewNode()
	toNode.Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)

	edge := entities.NewEdge(fromNode, toNode)
	edge.Id = newTestGraphID(graphid.ENTITY_TYPE_EDGE)

	return edge, fromNode, toNode
}

// 4.1: Set → GetByID returns the edge; index stores contain the correct keys.
func TestEdgeRepository_SetAndGetByID(t *testing.T) {
	repo, dir := newTestEdgeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	edge, fromNode, toNode := newTestEdge(t)

	if err := repo.Set(edge); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	got, err := repo.GetByID(edge.Id)
	if err != nil {
		t.Fatalf("GetByID returned unexpected error: %v", err)
	}
	if got.Id != edge.Id {
		t.Errorf("ID mismatch: got %v, want %v", got.Id, edge.Id)
	}

	// Verify index stores contain the expected keys.
	fromIds, err := repo.GetEdgeIdsFrom(fromNode.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsFrom failed: %v", err)
	}
	if len(fromIds) != 1 || fromIds[0] != edge.Id {
		t.Errorf("edges_from index: got %v, want [%v]", fromIds, edge.Id)
	}

	toIds, err := repo.GetEdgeIdsTo(toNode.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsTo failed: %v", err)
	}
	if len(toIds) != 1 || toIds[0] != edge.Id {
		t.Errorf("edges_to index: got %v, want [%v]", toIds, edge.Id)
	}
}

// 4.2: Delete removes the edge and both index keys.
func TestEdgeRepository_Delete(t *testing.T) {
	repo, dir := newTestEdgeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	edge, fromNode, toNode := newTestEdge(t)

	if err := repo.Set(edge); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if err := repo.Delete(edge.Id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Edge should not be found.
	_, err := repo.GetByID(edge.Id)
	if err == nil {
		t.Error("GetByID should return error after Delete")
	}

	// Index entries should be gone.
	fromIds, err := repo.GetEdgeIdsFrom(fromNode.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsFrom failed: %v", err)
	}
	if len(fromIds) != 0 {
		t.Errorf("edges_from index should be empty after Delete, got %v", fromIds)
	}

	toIds, err := repo.GetEdgeIdsTo(toNode.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsTo failed: %v", err)
	}
	if len(toIds) != 0 {
		t.Errorf("edges_to index should be empty after Delete, got %v", toIds)
	}
}

// 4.3: GetEdgeIdsFrom / GetEdgeIdsTo return correct results with multiple edges from one node.
func TestEdgeRepository_GetEdgeIdsFromTo_MultipleEdges(t *testing.T) {
	repo, dir := newTestEdgeRepo(t)
	defer os.RemoveAll(dir)
	defer repo.Close()

	// Two edges originating from the same source node.
	fromNode := entities.NewNode()
	fromNode.Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)

	toNode1 := entities.NewNode()
	toNode1.Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)

	toNode2 := entities.NewNode()
	toNode2.Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)

	edge1 := entities.NewEdge(fromNode, toNode1)
	edge1.Id = newTestGraphID(graphid.ENTITY_TYPE_EDGE)

	edge2 := entities.NewEdge(fromNode, toNode2)
	edge2.Id = newTestGraphID(graphid.ENTITY_TYPE_EDGE)

	if err := repo.Set(edge1); err != nil {
		t.Fatalf("Set edge1 failed: %v", err)
	}
	if err := repo.Set(edge2); err != nil {
		t.Fatalf("Set edge2 failed: %v", err)
	}

	fromIds, err := repo.GetEdgeIdsFrom(fromNode.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsFrom failed: %v", err)
	}
	if len(fromIds) != 2 {
		t.Errorf("expected 2 edges from node, got %d: %v", len(fromIds), fromIds)
	}

	// Verify edge IDs are the expected ones.
	edgeSet := map[graphid.GraphID]bool{edge1.Id: true, edge2.Id: true}
	for _, id := range fromIds {
		if !edgeSet[id] {
			t.Errorf("unexpected edge ID in fromIds: %v", id)
		}
	}

	// Each destination node should have exactly one edge pointing to it.
	toIds1, err := repo.GetEdgeIdsTo(toNode1.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsTo toNode1 failed: %v", err)
	}
	if len(toIds1) != 1 || toIds1[0] != edge1.Id {
		t.Errorf("edges_to index for toNode1: got %v, want [%v]", toIds1, edge1.Id)
	}

	toIds2, err := repo.GetEdgeIdsTo(toNode2.Id)
	if err != nil {
		t.Fatalf("GetEdgeIdsTo toNode2 failed: %v", err)
	}
	if len(toIds2) != 1 || toIds2[0] != edge2.Id {
		t.Errorf("edges_to index for toNode2: got %v, want [%v]", toIds2, edge2.Id)
	}
}
