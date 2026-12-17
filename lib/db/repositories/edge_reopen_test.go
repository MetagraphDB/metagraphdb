package repositories

import (
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func TestEdgeRepositoryAdjacencyAfterReopen(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			dir := t.TempDir()
			repo, err := openEdgeRepository(dir, layout)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if repo != nil {
					if err := repo.Close(); err != nil {
						t.Error(err)
					}
				}
			})
			nodes := make([]*entities.Node, 4)
			for i := range nodes {
				nodes[i] = entities.NewNode()
				nodes[i].Id = newTestGraphID(graphid.ENTITY_TYPE_NODE)
			}
			var edges []*entities.Edge
			for _, endpoints := range [][2]int{{0, 1}, {0, 1}, {0, 0}, {1, 0}, {2, 3}} {
				edge := entities.NewEdge(nodes[endpoints[0]], nodes[endpoints[1]])
				edge.Id = newTestGraphID(graphid.ENTITY_TYPE_EDGE)
				if err := repo.Set(edge); err != nil {
					t.Fatal(err)
				}
				edges = append(edges, edge)
			}
			check := func(stage string, retained []*entities.Edge) {
				t.Helper()
				for _, node := range nodes {
					for _, outgoing := range []bool{true, false} {
						want := make(map[graphid.GraphID]bool)
						for _, edge := range retained {
							if (outgoing && edge.GetFromId() == node.Id) || (!outgoing && edge.GetToId() == node.Id) {
								want[edge.Id] = true
							}
						}
						var got []graphid.GraphID
						var err error
						if outgoing {
							got, err = repo.GetEdgeIdsFrom(node.Id)
						} else {
							got, err = repo.GetEdgeIdsTo(node.Id)
						}
						if err != nil {
							t.Fatal(err)
						}
						if len(got) != len(want) {
							t.Errorf("%s: node=%v outgoing=%t got=%v want=%v", stage, node.Id, outgoing, got, want)
						}
						for _, id := range got {
							if !want[id] {
								t.Errorf("%s: unexpected or duplicate edge %v", stage, id)
							}
							delete(want, id)
						}
					}
				}
				for _, edge := range retained {
					got, err := repo.GetByID(edge.Id)
					if err != nil || got == nil || got.GetFromId() != edge.GetFromId() || got.GetToId() != edge.GetToId() {
						t.Fatalf("%s: primary edge %v changed: %v", stage, edge.Id, err)
					}
				}
			}
			reopen := func() {
				t.Helper()
				if err := repo.Close(); err != nil {
					t.Fatal(err)
				}
				repo = nil
				repo, err = openEdgeRepository(dir, layout)
				if err != nil {
					t.Fatal(err)
				}
			}
			check("до закрытия", edges)
			reopen()
			check("после повторного открытия", edges)
			for _, edge := range []*entities.Edge{edges[0], edges[2]} {
				if err := repo.Delete(edge.Id); err != nil {
					t.Fatal(err)
				}
				if err := repo.Delete(edge.Id); err != nil {
					t.Fatal(err)
				}
			}
			retained := []*entities.Edge{edges[1], edges[3], edges[4]}
			check("после удаления параллельного ребра и петли", retained)
			reopen()
			check("после второго восстановления индекса", retained)
			for _, edge := range []*entities.Edge{edges[0], edges[2]} {
				if _, err := repo.GetByID(edge.Id); err == nil {
					t.Errorf("удалённое ребро %v восстановилось", edge.Id)
				} else if _, ok := err.(ErrEntityNotFound); !ok {
					t.Errorf("удалённое ребро %v: неожиданная ошибка %v", edge.Id, err)
				}
			}
		})
	}
}
