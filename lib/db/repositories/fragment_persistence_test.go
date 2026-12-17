package repositories

import (
	"errors"
	"reflect"
	"testing"

	"metagraph-db/lib/db/graphid"
)

// Повторное открытие проверяет восстановление записей Pebble.
func TestFragmentMembershipColdReopen(t *testing.T) {
	directory := t.TempDir()
	repository, err := NewFragmentRepository(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { repository.Close() }()
	fragmentID := createTestFragmentDelete(t, repository)
	nodeID := createTestNodeFragmentDelete(101)
	edgeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 202, MachineId: 1}
	if err := repository.AddNodeInclusion(fragmentID, nodeID); err != nil {
		t.Fatal(err)
	}
	if err := repository.AddEdgeInclusion(fragmentID, edgeID); err != nil {
		t.Fatal(err)
	}

	reopen := func() {
		t.Helper()
		if err := repository.Close(); err != nil {
			t.Fatal(err)
		}
		repository, err = NewFragmentRepository(directory)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(nodes, edges []graphid.GraphID, reverseNode, reverseEdge bool) {
		t.Helper()
		actualNodes, err := repository.GetNodeIds(fragmentID)
		if err != nil {
			t.Fatal(err)
		}
		actualEdges, err := repository.GetEdgeIds(fragmentID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actualNodes, nodes) || !reflect.DeepEqual(actualEdges, edges) {
			t.Errorf("состав после открытия: nodes=%v edges=%v; ожидались nodes=%v edges=%v", actualNodes, actualEdges, nodes, edges)
		}
		for _, item := range []struct {
			id      graphid.GraphID
			present bool
		}{{nodeID, reverseNode}, {edgeID, reverseEdge}} {
			actual, err := repository.GetFragmentsContainingEntity(item.id)
			if err != nil {
				t.Fatal(err)
			}
			expected := []graphid.GraphID{}
			if item.present {
				expected = append(expected, fragmentID)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Errorf("обратная связь %v: %v; ожидалась %v", item.id, actual, expected)
			}
		}
	}

	reopen()
	check([]graphid.GraphID{nodeID}, []graphid.GraphID{edgeID}, true, true)
	if t.Failed() {
		return
	}
	if err := repository.AddNodeInclusion(fragmentID, nodeID); !errors.Is(err, ErrNodeAlreadyInFragment) {
		t.Fatalf("повторное включение узла: %v", err)
	}
	if err := repository.AddEdgeInclusion(fragmentID, edgeID); !errors.Is(err, ErrEdgeAlreadyInFragment) {
		t.Fatalf("повторное включение ребра: %v", err)
	}
	if err := repository.RemoveNodeInclusion(fragmentID, nodeID); err != nil {
		t.Fatal(err)
	}
	if err := repository.RemoveEdgeInclusion(fragmentID, edgeID); err != nil {
		t.Fatal(err)
	}
	reopen()
	check([]graphid.GraphID{}, []graphid.GraphID{}, false, false)
	if err := repository.AddNodeInclusion(fragmentID, nodeID); err != nil {
		t.Fatal(err)
	}
	if err := repository.AddEdgeInclusion(fragmentID, edgeID); err != nil {
		t.Fatal(err)
	}
	reopen()
	check([]graphid.GraphID{nodeID}, []graphid.GraphID{edgeID}, true, true)
	if err := repository.Delete(fragmentID); err != nil {
		t.Fatal(err)
	}
	reopen()
	if _, err := repository.GetNodeIds(fragmentID); err == nil {
		t.Error("удалённый фрагмент найден после открытия")
	}
	for _, id := range []graphid.GraphID{nodeID, edgeID} {
		actual, err := repository.GetFragmentsContainingEntity(id)
		if err != nil || len(actual) != 0 {
			t.Errorf("обратная связь удалённого фрагмента: %v, %v", actual, err)
		}
	}
}
