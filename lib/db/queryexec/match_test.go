package queryexec

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestMatchOutgoing(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			nodes := make([]*entities.Node, 6)
			ctx := context.Background()
			err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				for i := range nodes {
					nodes[i] = entities.NewNode()
					nodes[i].SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
					if err := write.NodeRepo.Set(nodes[i]); err != nil {
						return err
					}
				}
				for i, ends := range [][2]int{{0, 1}, {0, 1}, {0, 2}, {0, 0}, {1, 3}, {2, 3}, {3, 0}, {4, 0}} {
					edge := entities.NewEdge(nodes[ends[0]], nodes[ends[1]])
					edge.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, graphid.EntityId(i+1)))
					if err := write.EdgeRepo.Set(edge); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			root := nodes[0].Id
			const source = "FROM NODE($root) AS a "
			for _, tc := range []struct {
				name string
				text string
				want map[graphid.GraphID]int
			}{
				{"single hop", source + "MATCH (a)-->(b) RETURN a._id AS start, b._id AS target", map[graphid.GraphID]int{root: 1, nodes[1].Id: 2, nodes[2].Id: 1}},
				{"single distinct", source + "MATCH (a)-->(b) RETURN DISTINCT b._id", map[graphid.GraphID]int{root: 1, nodes[1].Id: 1, nodes[2].Id: 1}},
				{"zero hops", source + "MATCH WALK (a)-->{0,0}(b) RETURN DISTINCT b._id", map[graphid.GraphID]int{root: 1}},
				{"up to one hop", source + "MATCH WALK (a)-->{0,1}(b) RETURN DISTINCT b._id", map[graphid.GraphID]int{root: 1, nodes[1].Id: 1, nodes[2].Id: 1}},
				{"up to five hops", source + "MATCH WALK (a)-->{0,5}(b) RETURN DISTINCT b._id", map[graphid.GraphID]int{root: 1, nodes[1].Id: 1, nodes[2].Id: 1, nodes[3].Id: 1}},
				{"node with no outgoing edges", "FROM NODE('node-6:1') AS a MATCH (a)-->(b) RETURN b._id", nil},
				{"unknown node", "FROM NODE('node-99:1') AS a MATCH WALK (a)-->{0,5}(b) RETURN DISTINCT b._id", nil},
			} {
				t.Run(tc.name, func(t *testing.T) {
					got, err := runQuery(t, db, root, tc.text)
					if err != nil {
						t.Fatal(err)
					}
					actual := make(map[graphid.GraphID]int)
					for _, row := range got.Rows {
						if len(row) == 2 && row[0].GraphID != root {
							t.Fatalf("source = %v, want %v", row[0], root)
						}
						cell := row[len(row)-1]
						if cell.Type != query.TYPE_GRAPH_ID || cell.Null {
							t.Fatalf("invalid target: %v", cell)
						}
						actual[cell.GraphID]++
					}
					if !maps.Equal(actual, tc.want) {
						t.Fatalf("target multiplicity = %v, want %v", actual, tc.want)
					}
				})
			}

			err = db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				return write.NodeRepo.Delete(nodes[3].Id)
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := runQuery(t, db, root, source+"MATCH WALK (a)-->{0,5}(b) RETURN DISTINCT b._id")
			if !errors.Is(err, ErrData) || len(got.Rows) != 0 {
				t.Fatalf("dangling destination: got %v, %v", got, err)
			}
		})
	}
}

func TestMatchUsesOneSnapshot(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	root, next, last := entities.NewNode(), entities.NewNode(), entities.NewNode()
	for i, node := range []*entities.Node{root, next, last} {
		node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
	}
	first := entities.NewEdge(root, next)
	first.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
	second := entities.NewEdge(next, last)
	second.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 2))
	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, node := range []*entities.Node{root, next, last} {
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		return write.EdgeRepo.Set(first)
	})
	if err != nil {
		t.Fatal(err)
	}

	err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
		exec := execution{ctx: ctx, db: snapshot}
		visited := make(map[graphid.GraphID]bool)
		err := exec.reachable(root.Id, nil, 2, func(id graphid.GraphID) error {
			visited[id] = true
			if id == next.Id {
				return db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
					return write.EdgeRepo.Set(second)
				})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !visited[root.Id] || !visited[next.Id] || visited[last.Id] {
			return fmt.Errorf("old snapshot saw %v", visited)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := runQuery(t, db, root.Id, "FROM NODE($root) AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT b._id")
	if err != nil || len(got.Rows) != 3 {
		t.Fatalf("new snapshot saw %v, %v", got, err)
	}
}

func TestMatchRejectsStaleOutgoingIndex(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	root, next := entities.NewNode(), entities.NewNode()
	root.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 1))
	next.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 2))
	edgeID := fixtureID(graphid.ENTITY_TYPE_EDGE, 1)
	original := entities.NewEdge(root, next)
	original.SetGraphId(edgeID)
	moved := entities.NewEdge(next, root)
	moved.SetGraphId(edgeID)
	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, node := range []*entities.Node{root, next} {
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		if err := write.EdgeRepo.Set(original); err != nil {
			return err
		}
		// Introduce an old index entry pointing to an edge with a different origin.
		return write.EdgeRepo.Set(moved)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := runQuery(t, db, root.Id, "FROM NODE($root) AS a MATCH (a)-->(b) RETURN b._id")
	if !errors.Is(err, ErrData) || len(got.Rows) != 0 {
		t.Fatalf("stale outgoing edge = %v, %v, want data error without rows", got, err)
	}
}

func TestWalkLimitStopsBeforeStaleAdjacency(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			nodes := make([]*entities.Node, 4)
			err := db.WithStorageRequest(context.Background(), true, func(write *database.MetagraphDb) error {
				for i := range nodes {
					nodes[i] = entities.NewNode()
					nodes[i].SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
					if err := write.NodeRepo.Set(nodes[i]); err != nil {
						return err
					}
				}
				for _, ends := range [][3]int{{0, 1, 1}, {0, 2, 2}, {1, 3, 3}, {2, 3, 4}, {3, 2, 4}} {
					edge := entities.NewEdge(nodes[ends[0]], nodes[ends[1]])
					edge.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, graphid.EntityId(ends[2])))
					if err := write.EdgeRepo.Set(edge); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			const walk = "FROM NODE($root) AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT b._id"
			if got, err := runQuery(t, db, nodes[0].Id, walk+" LIMIT 4"); err != nil || len(got.Rows) != 4 {
				t.Fatalf("limited walk = %v, %v, want four rows before the stale edge", got, err)
			}
			if got, err := runQuery(t, db, nodes[0].Id, walk); !errors.Is(err, ErrData) || len(got.Rows) != 0 {
				t.Fatalf("full walk = %v, %v, want a data error from the stale edge", got, err)
			}
		})
	}
}

func TestMatchAcrossOutgoingBatches(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	root, target := entities.NewNode(), entities.NewNode()
	root.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 1))
	target.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 2))
	const count = memberBatchSize + 1
	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, node := range []*entities.Node{root, target} {
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		for i := range count {
			edge := entities.NewEdge(root, target)
			edge.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, graphid.EntityId(i+1)))
			if err := write.EdgeRepo.Set(edge); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	const source = "FROM NODE($root) AS a MATCH (a)-->(b) "
	result, err := runQuery(t, db, root.Id, source+"RETURN b._id")
	if err != nil || len(result.Rows) != count {
		t.Fatalf("one row per edge: found %d, %v, want %d", len(result.Rows), err, count)
	}
	result, err = runQuery(t, db, root.Id, source+"RETURN DISTINCT b._id")
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].GraphID != target.Id {
		t.Fatalf("one row per target: got %v, %v", result, err)
	}
}
