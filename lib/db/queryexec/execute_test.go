package queryexec

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

const queryS5 = "FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN SUM(SIZE(MEMBERS(v.'fragment'))) AS member_count, MAX(v.depth) AS max_depth"

func fixtureID(kind graphid.EntityType, index graphid.EntityId) graphid.GraphID {
	return graphid.GraphID{EntityType: kind, EntityId: index, MachineId: 1}
}

func TestExecutePlanRejectsNonCanonicalAssignment(t *testing.T) {
	node := entities.NewNode()
	node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 1))
	edge := entities.NewEdge(node, node)
	edge.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
	for _, test := range []struct {
		name   string
		space  byte
		offset int
		id     graphid.GraphID
		record storage.Recordable
	}{
		{"node", storage.PebbleNodes, 10, node.Id, node},
		{"edge", storage.PebbleEdges, 18, edge.Id, edge},
	} {
		t.Run(test.name, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{
				PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1, PebbleBatchMin: 1,
			}}
			rootId := fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1)
			childId := fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 2)
			record, err := test.record.ToRecord()
			if err != nil {
				t.Fatal(err)
			}
			binary.LittleEndian.PutUint64(record.Data()[test.offset:], childId.Marshall()|1<<48)

			pebble, err := storage.OpenPebble(conf.System.PebbleDir, conf.System.PebbleLayout, false)
			if err != nil {
				t.Fatal(err)
			}
			err = pebble.WithView(context.Background(), true, func(view *storage.PebbleView) error {
				fragments := repo.NewPebbleFragmentRepo(view)
				for _, id := range []graphid.GraphID{rootId, childId} {
					f := entities.NewFragment(nil, nil)
					f.SetGraphId(id)
					if err := fragments.Set(f); err != nil {
						return err
					}
				}
				if err := storage.NewPebbleStore(view, test.space).Put(*record); err != nil {
					return err
				}
				if test.id.EntityType == graphid.ENTITY_TYPE_NODE {
					return fragments.AddNodeInclusion(rootId, test.id)
				}
				return fragments.AddEdgeInclusion(rootId, test.id)
			})
			if err := errors.Join(err, pebble.Close()); err != nil {
				t.Fatal(err)
			}
			mdb, err := database.NewMetagraphDB(conf)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := mdb.Close(); err != nil {
					t.Error(err)
				}
			})
			got, err := runQuery(t, mdb, rootId, queryS5)
			if !errors.Is(err, ErrData) || len(got.Rows) != 0 {
				t.Fatalf("got %+v, %v, want no result and %v", got, err, ErrData)
			}
		})
	}
}

func queryFixture(t testing.TB, layout string) (*database.MetagraphDb, []*entities.Fragment) {
	t.Helper()
	mdb, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1, PebbleBatchMin: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mdb.Close(); err != nil {
			t.Error(err)
		}
	})
	fragments := make([]*entities.Fragment, 5)
	err = mdb.WithStorageRequest(context.Background(), true, func(db *database.MetagraphDb) error {
		for i := range fragments {
			f := entities.NewFragment(nil, nil)
			f.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, graphid.EntityId(i+1)))
			fragments[i] = f
			if err := db.FragmentRepo.Set(f); err != nil {
				return err
			}
		}
		nodes := make([]*entities.Node, 3)
		for i, child := range []int{1, 3, 4} {
			n := entities.NewNode()
			n.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
			n.SetAssignedFragment(fragments[child])
			nodes[i] = n
			if err := db.NodeRepo.Set(n); err != nil {
				return err
			}
		}
		e := entities.NewEdge(nodes[0], nodes[1])
		e.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
		e.SetAssignedFragment(fragments[2])
		if err := db.EdgeRepo.Set(e); err != nil {
			return err
		}
		if err := db.FragmentRepo.AddEdgeInclusion(fragments[0].Id, e.Id); err != nil {
			return err
		}
		for _, entry := range []struct{ fragment, node int }{{0, 0}, {1, 1}, {2, 1}, {3, 2}} {
			if err := db.FragmentRepo.AddNodeInclusion(fragments[entry.fragment].Id, nodes[entry.node].Id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return mdb, fragments
}

func runQuery(t *testing.T, mdb *database.MetagraphDb, root graphid.GraphID, text string) (Result, error) {
	t.Helper()
	p, err := query.Compile(text, map[string]uint64{"root": root.Marshall()})
	if err != nil {
		t.Fatal(err)
	}
	return ExecutePlan(context.Background(), mdb, p)
}

func TestExecutePlan(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			mdb, fs := queryFixture(t, layout)
			root := fs[0].Id
			point, err := runQuery(t, mdb, root, "FROM FRAGMENT_BY_ID($root) AS f RETURN f._id AS fragment_id")
			if err != nil || !slices.Equal(point.Columns, []string{"fragment_id"}) ||
				len(point.Rows) != 1 || len(point.Rows[0]) != 1 || point.Rows[0][0].GraphID != root {
				t.Fatalf("point query: %+v, %v", point, err)
			}
			members, err := runQuery(t, mdb, root, "FROM MEMBERS(FRAGMENT_BY_ID($root)) AS e RETURN e._id AS member_id")
			if err != nil || !slices.Equal(members.Columns, []string{"member_id"}) || len(members.Rows) != 2 {
				t.Fatalf("members query: %+v, %v", members, err)
			}
			ids := []graphid.GraphID{members.Rows[0][0].GraphID, members.Rows[1][0].GraphID}
			if !slices.Contains(ids, fixtureID(graphid.ENTITY_TYPE_NODE, 1)) || !slices.Contains(ids, fixtureID(graphid.ENTITY_TYPE_EDGE, 1)) {
				t.Fatalf("members: %v", ids)
			}
			composed, err := runQuery(t, mdb, root, "FROM FRAGMENT_BY_ID($root) AS f RETURN SIZE(MEMBERS(f)) AS direct_count")
			if err != nil || len(composed.Rows) != 1 || composed.Rows[0][0].Int64 != 2 {
				t.Fatalf("composed query: %+v, %v", composed, err)
			}
			s5, err := runQuery(t, mdb, root, queryS5)
			if err != nil || !slices.Equal(s5.Columns, []string{"member_count", "max_depth"}) ||
				len(s5.Rows) != 1 || s5.Rows[0][0].Int64 != 6 || s5.Rows[0][1].Int64 != 4 {
				t.Fatalf("S5: %+v, %v, want 6 members and depth 4", s5, err)
			}
			unknown := fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 999)
			empty, err := runQuery(t, mdb, unknown, "FROM MEMBERS(FRAGMENT_BY_ID($root)) AS e RETURN e._id AS member_id")
			if err != nil || len(empty.Rows) != 0 {
				t.Fatalf("unknown fragment: %+v, %v", empty, err)
			}
			emptyAggregate, err := runQuery(t, mdb, unknown, queryS5)
			if err != nil || len(emptyAggregate.Rows) != 1 || !emptyAggregate.Rows[0][0].Null || !emptyAggregate.Rows[0][1].Null {
				t.Fatalf("empty aggregate: %+v, %v", emptyAggregate, err)
			}
		})
	}
}

func TestExecutePlanErrors(t *testing.T) {
	tests := []struct {
		name string
		poll func(*database.MetagraphDb, []*entities.Fragment) error
		want error
	}{
		{
			name: "missing member",
			poll: func(db *database.MetagraphDb, fs []*entities.Fragment) error {
				return db.FragmentRepo.AddNodeInclusion(fs[0].Id, fixtureID(graphid.ENTITY_TYPE_NODE, 20))
			},
			want: ErrData,
		},
		{
			name: "missing assigned fragment",
			poll: func(db *database.MetagraphDb, fs []*entities.Fragment) error {
				return db.FragmentRepo.Delete(fs[4].Id)
			},
			want: ErrData,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mdb, fs := queryFixture(t, "blocks")
			err := mdb.WithStorageRequest(context.Background(), true, func(db *database.MetagraphDb) error {
				return test.poll(db, fs)
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := runQuery(t, mdb, fs[0].Id, queryS5)
			if !errors.Is(err, test.want) || len(got.Rows) != 0 {
				t.Fatalf("got %+v, %v, want no result and %v", got, err, test.want)
			}
		})
	}

	t.Run("cancelled", func(t *testing.T) {
		mdb, fs := queryFixture(t, "blocks")
		p, err := query.Compile(queryS5, map[string]uint64{"root": fs[0].Id.Marshall()})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result, err := ExecutePlan(ctx, mdb, p)
		if !errors.Is(err, context.Canceled) || len(result.Rows) > 0 {
			t.Fatalf("got %+v, %v, want cancellation", result, err)
		}
	})
}

func TestHierarchyAggregateBudget(t *testing.T) {
	// The 0.4 traversal accounts for 14 units on this graph including the
	// repeated child. Folding the two computed values must not charge them again.
	for _, layout := range []string{"keys", "blocks"} {
		db, fragments := queryFixture(t, layout)
		ctx := context.Background()
		plan, err := query.Compile(queryS5, map[string]uint64{"root": fragments[0].Id.Marshall()})
		if err != nil {
			t.Fatal(err)
		}
		err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
			e := execution{ctx: ctx, db: snapshot, readOnly: true, workBudget: 14}
			rows, err := e.execute(plan)
			if err != nil {
				return err
			}
			if len(rows.Rows) != 1 || rows.Rows[0][0].Int64 != 6 || rows.Rows[0][1].Int64 != 4 {
				t.Fatal(rows)
			}
			return nil
		})
		if err != nil {
			t.Fatal(layout, err)
		}
	}
}
