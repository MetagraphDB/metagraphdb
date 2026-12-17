package queryexec

import (
	"context"
	"slices"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func TestAcyclicPathsUsesOneSnapshot(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	var nodes [3]*entities.Node
	for i := range nodes {
		nodes[i] = entities.NewNode()
		nodes[i].SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
	}
	first := entities.NewEdge(nodes[0], nodes[1])
	first.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
	second := entities.NewEdge(nodes[1], nodes[2])
	second.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 2))
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, node := range nodes {
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		return write.EdgeRepo.Set(first)
	}); err != nil {
		t.Fatal(err)
	}

	var ends []graphid.GraphID
	err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
		exec := execution{ctx: ctx, db: snapshot}
		return exec.acyclicPaths(nodes[0].Id, nil, 1, 2, func(p *Path) error {
			ends = append(ends, p.Nodes[len(p.Nodes)-1])
			if len(p.Edges) == 1 {
				return db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
					return write.EdgeRepo.Set(second)
				})
			}
			return nil
		})
	})
	if err != nil || !slices.Equal(ends, []graphid.GraphID{nodes[1].Id}) {
		t.Fatalf("первый снимок: %v, %v", ends, err)
	}

	const query = "FROM NODE($root) AS a MATCH p = ACYCLIC (a)-->{1,2}(b) RETURN p"
	got, err := runQuery(t, db, nodes[0].Id, query)
	if err != nil || len(got.Rows) != 2 {
		t.Fatalf("снимок после записи: %v, %v", got, err)
	}
	for i, row := range got.Rows {
		// The shorter returned path must not be overwritten when DFS extends the route.
		if path := row[0].Path; len(path.Nodes) != i+2 || path.Nodes[i+1] != nodes[i+1].Id ||
			!slices.Equal(path.Edges, []graphid.GraphID{first.Id, second.Id}[:i+1]) {
			t.Fatalf("путь %d: %v", i, path)
		}
	}
}

func TestFragmentScopeMembershipUsesOneSnapshot(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db := openQueryModelDatabase(t, layout)
			fragment := entities.NewFragment(nil, nil)
			fragment.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1))
			var nodes [3]*entities.Node
			for i := range nodes {
				nodes[i] = entities.NewNode()
				nodes[i].SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
			}
			first := entities.NewEdge(nodes[0], nodes[1])
			first.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
			second := entities.NewEdge(nodes[1], nodes[2])
			second.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 2))
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				if err := write.FragmentRepo.Set(fragment); err != nil {
					return err
				}
				for _, node := range nodes {
					if err := write.NodeRepo.Set(node); err != nil {
						return err
					}
					if err := write.FragmentRepo.AddNodeInclusion(fragment.Id, node.Id); err != nil {
						return err
					}
				}
				for _, edge := range []*entities.Edge{first, second} {
					if err := write.EdgeRepo.Set(edge); err != nil {
						return err
					}
				}
				return write.FragmentRepo.AddEdgeInclusion(fragment.Id, first.Id)
			}); err != nil {
				t.Fatal(err)
			}

			var ends []graphid.GraphID
			err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				scope, err := snapshot.FragmentRepo.SnapshotMembership(fragment.Id)
				if err != nil {
					return err
				}
				exec := execution{ctx: ctx, db: snapshot}
				return exec.acyclicPaths(nodes[0].Id, scope, 1, 2, func(p *Path) error {
					ends = append(ends, p.Nodes[len(p.Nodes)-1])
					if len(p.Edges) == 1 {
						return db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
							return write.FragmentRepo.AddEdgeInclusion(fragment.Id, second.Id)
						})
					}
					return nil
				})
			})
			if err != nil || !slices.Equal(ends, []graphid.GraphID{nodes[1].Id}) {
				t.Fatalf("первый снимок: %v, %v", ends, err)
			}
			const query = "FROM NODE($root) AS a IN FRAGMENT FRAGMENT_BY_ID('fragment-1:1') { MATCH p = ACYCLIC (a)-->{1,2}(b) } RETURN p"
			got, err := runQuery(t, db, nodes[0].Id, query)
			if err != nil || len(got.Rows) != 2 || !slices.Equal(got.Rows[1][0].Path.Edges, []graphid.GraphID{first.Id, second.Id}) {
				t.Fatalf("снимок после изменения включения: %v, %v", got, err)
			}
			for text, count := range map[string]int{
				"MATCH (a)-->(b) } RETURN b._id":                    1,
				"MATCH WALK (a)-->{0,2}(b) } RETURN DISTINCT b._id": 3,
			} {
				prefix := "FROM NODE($root) AS a IN FRAGMENT FRAGMENT_BY_ID('fragment-1:1') { "
				got, err := runQuery(t, db, nodes[0].Id, prefix+text)
				if err != nil || len(got.Rows) != count {
					t.Fatalf("%s: %v, %v", text, got, err)
				}
			}
		})
	}
}
