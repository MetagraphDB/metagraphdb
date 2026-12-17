package queryexec

import (
	"context"
	"errors"
	"maps"
	"math/rand"
	"reflect"

	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

type modelMember struct {
	id    graphid.GraphID
	child int
}

type modelGraph struct {
	fragments []*entities.Fragment
	members   [][]modelMember
}

type modelVisit struct {
	id    graphid.GraphID
	depth int64
	count int64
}

func TestQueryAgainstGeneratedGraphs(t *testing.T) {
	const graphCount = 64
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			graphs := make([]modelGraph, graphCount)
			for seed := range graphs {
				graphs[seed] = generateModelGraph(int64(seed))
			}
			if err := db.WithStorageRequest(context.Background(), true, func(write *database.MetagraphDb) error {
				for _, graph := range graphs {
					if err := graph.store(write); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			cycles := 0
			for seed, graph := range graphs {
				for root, fragment := range graph.fragments {
					if checkModelQueries(t, db, graph, root, fragment.Id, seed) {
						cycles++
					}
				}
			}
			if cycles == 0 {
				t.Fatal("generated graphs did not exercise cycles")
			}
		})
	}
}

func generateModelGraph(seed int64) modelGraph {
	const fragmentCount = 7
	rng := rand.New(rand.NewSource(seed))
	base := graphid.EntityId(seed * 100)
	machine := graphid.MachineId(1 + seed%7)
	graph := modelGraph{fragments: make([]*entities.Fragment, fragmentCount), members: make([][]modelMember, fragmentCount)}
	for i := range graph.fragments {
		f := entities.NewFragment(nil, nil)
		f.SetGraphId(graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: base + graphid.EntityId(i+1), MachineId: machine})
		graph.fragments[i] = f
	}
	for source := range graph.members {
		for local := range rng.Intn(6) {
			id := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: base + graphid.EntityId(2+5*source+local), MachineId: machine}
			if rng.Intn(2) == 0 {
				id.EntityType = graphid.ENTITY_TYPE_EDGE
			}
			child := -1
			if seed%4 == 0 && rng.Intn(2) == 0 {
				child = rng.Intn(fragmentCount)
			} else if source+1 < fragmentCount && rng.Intn(3) != 0 {
				child = source + 1 + rng.Intn(fragmentCount-source-1)
			}
			graph.members[source] = append(graph.members[source], modelMember{id: id, child: child})
		}
	}
	return graph
}

func (g modelGraph) store(db *database.MetagraphDb) error {
	for _, fragment := range g.fragments {
		if err := db.FragmentRepo.Set(fragment); err != nil {
			return err
		}
	}
	endpoint := entities.NewNode()
	id := g.fragments[0].Id
	id.EntityType = graphid.ENTITY_TYPE_NODE
	endpoint.SetGraphId(id)
	if err := db.NodeRepo.Set(endpoint); err != nil {
		return err
	}
	for group, members := range g.members {
		for _, member := range members {
			var child *entities.Fragment
			if member.child >= 0 {
				child = g.fragments[member.child]
			}
			parent := g.fragments[group].Id
			if member.id.EntityType == graphid.ENTITY_TYPE_NODE {
				node := entities.NewNode()
				node.SetGraphId(member.id)
				node.SetAssignedFragment(child)
				if err := db.NodeRepo.Set(node); err != nil {
					return err
				}
				if err := db.FragmentRepo.AddNodeInclusion(parent, member.id); err != nil {
					return err
				}
			} else {
				edge := entities.NewEdge(endpoint, endpoint)
				edge.SetGraphId(member.id)
				edge.SetAssignedFragment(child)
				if err := db.EdgeRepo.Set(edge); err != nil {
					return err
				}
				if err := db.FragmentRepo.AddEdgeInclusion(parent, member.id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// walk builds the reference multiset from the in-memory topology.
func (g modelGraph) walk(root int, depth int64, path uint64, visits map[modelVisit]int) bool {
	bit := uint64(1) << root
	if path&bit != 0 {
		return false
	}
	visits[modelVisit{g.fragments[root].Id, depth, int64(len(g.members[root]))}]++
	acyclic := true
	for _, member := range g.members[root] {
		if member.child >= 0 && !g.walk(member.child, depth+1, path|bit, visits) {
			acyclic = false
		}
	}
	return acyclic
}

func checkModelQueries(t *testing.T, db *database.MetagraphDb, g modelGraph, root int, id graphid.GraphID, seed int) bool {
	t.Helper()
	wantMembers := make(map[graphid.GraphID]int)
	for _, member := range g.members[root] {
		wantMembers[member.id]++
	}
	got, err := runQuery(t, db, id, "FROM MEMBERS(FRAGMENT_BY_ID($root)) AS m RETURN m._id")
	gotMembers := make(map[graphid.GraphID]int)
	for _, row := range got.Rows {
		if len(row) != 1 || row[0].Type != query.TYPE_GRAPH_ID || row[0].Null {
			t.Fatalf("seed %d root %d: malformed member row %v", seed, root, row)
		}
		gotMembers[row[0].GraphID]++
	}
	if err != nil || !maps.Equal(gotMembers, wantMembers) {
		t.Fatalf("seed %d root %d: members %v, %v; want %v", seed, root, gotMembers, err, wantMembers)
	}

	wantVisits := make(map[modelVisit]int)
	acyclic := g.walk(root, 1, 0, wantVisits)
	got, err = runQuery(t, db, id, "FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN v.'fragment'._id, v.depth, SIZE(MEMBERS(v.'fragment')) AS n")
	aggregates, aggregateErr := runQuery(t, db, id, queryS5)
	if err != nil || aggregateErr != nil {
		t.Fatalf("seed %d root %d: unexpected query errors: %v, %v", seed, root, err, aggregateErr)
	}
	gotVisits := make(map[modelVisit]int)
	for _, row := range got.Rows {
		if len(row) != 3 || row[0].Type != query.TYPE_GRAPH_ID || row[1].Type != query.TYPE_INTEGER ||
			row[2].Type != query.TYPE_INTEGER || row[0].Null || row[1].Null || row[2].Null {
			t.Fatalf("seed %d root %d: malformed occurrence row %v", seed, root, row)
		}
		gotVisits[modelVisit{row[0].GraphID, row[1].Int64, row[2].Int64}]++
	}
	if !maps.Equal(gotVisits, wantVisits) {
		t.Fatalf("seed %d root %d: visits %v; want %v", seed, root, gotVisits, wantVisits)
	}
	var total, depth int64
	for visit, multiplicity := range wantVisits {
		total += visit.count * int64(multiplicity)
		depth = max(depth, visit.depth)
	}
	if len(aggregates.Rows) != 1 || len(aggregates.Rows[0]) != 2 ||
		!reflect.DeepEqual(aggregates.Rows[0][0], Cell{Type: query.TYPE_INTEGER, Int64: total}) ||
		!reflect.DeepEqual(aggregates.Rows[0][1], Cell{Type: query.TYPE_INTEGER, Int64: depth}) {
		t.Fatalf("seed %d root %d: S5 %v; want %d, %d", seed, root, aggregates, total, depth)
	}
	return !acyclic
}

func openQueryModelDatabase(t *testing.T, layout string) *database.MetagraphDb {
	t.Helper()
	return openQueryModelWithKeys(t, layout, false)
}

func openQueryModelWithKeys(t *testing.T, layout string, compact bool) *database.MetagraphDb {
	t.Helper()
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1, PebbleEntityIDKeys: compact,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestQueryMemberBatchBoundaries(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			counts := []int{memberBatchSize - 1, memberBatchSize, memberBatchSize + 1}
			graph := modelGraph{fragments: make([]*entities.Fragment, 3), members: make([][]modelMember, 3)}
			for i := range graph.fragments {
				fragment := entities.NewFragment(nil, nil)
				fragment.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, graphid.EntityId(i+1)))
				graph.fragments[i] = fragment
				for j := range counts[i] {
					id := fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(2+i*(memberBatchSize+1)+j))
					graph.members[i] = append(graph.members[i], modelMember{id: id, child: -1})
				}
				id := fixtureID(graphid.ENTITY_TYPE_EDGE, graphid.EntityId(i+1))
				graph.members[i] = append(graph.members[i], modelMember{id: id, child: -1})
			}
			if err := db.WithStorageRequest(context.Background(), true, graph.store); err != nil {
				t.Fatal(err)
			}
			for root, fragment := range graph.fragments {
				if checkModelQueries(t, db, graph, root, fragment.Id, -1) {
					t.Fatal("wide fragment unexpectedly contains a cycle")
				}
			}
		})
	}
}

func TestQuerySnapshotSurvivesCommitBetweenReads(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, fs := queryFixture(t, layout)
			ctx := context.Background()
			const text = "FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN v.depth"
			plan, err := query.Compile(text, map[string]uint64{"root": fs[0].Id.Marshall()})
			if err != nil {
				t.Fatal(err)
			}
			var ids []graphid.GraphID
			err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				exec := execution{ctx: ctx, db: snapshot}
				return exec.stream(plan.Source(), bindings{}, func(row value) error {
					ids = append(ids, row.GraphID)
					if len(ids) != 1 {
						return nil
					}
					// The root has been read; this fragment is still queued for expansion.
					return db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
						return write.FragmentRepo.RemoveNodeInclusion(fs[3].Id, fixtureID(graphid.ENTITY_TYPE_NODE, 3))
					})
				})
			})
			if err != nil || len(ids) != 7 {
				t.Fatalf("old snapshot: got %d visits, %v, want 7 visits", len(ids), err)
			}
			result, err := ExecutePlan(ctx, db, plan)
			if err != nil || len(result.Rows) != 5 {
				t.Fatalf("snapshot after the commit: got %d visits, %v, want 5 visits", len(result.Rows), err)
			}
		})
	}
}

func TestQueryComposedExpressions(t *testing.T) {
	db, fs := queryFixture(t, "blocks")
	root, unknown := fs[0].Id, fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 100)
	params := map[string]uint64{"root": root.Marshall(), "unknown": unknown.Marshall()}
	for _, tc := range []struct {
		name string
		text string
		want []Cell
	}{
		{"nullable nested lookup and size", `FROM FRAGMENT_BY_ID($root) AS f RETURN
			f._id, $unknown AS target, FRAGMENT_BY_ID($unknown)._id AS missing,
			SIZE(MEMBERS(FRAGMENT_BY_ID($unknown))) AS empty, SIZE(FRAGMENT_OCCURRENCES(f)) AS visits`,
			[]Cell{{Type: query.TYPE_GRAPH_ID, GraphID: root}, {Type: query.TYPE_GRAPH_ID, GraphID: unknown},
				{Type: query.TYPE_GRAPH_ID, Null: true}, {Type: query.TYPE_INTEGER}, {Type: query.TYPE_INTEGER, Int64: 7}}},
		{"aggregates over composed sources", `FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN
			MAX(SIZE(FRAGMENT_OCCURRENCES(v.'fragment'))) AS visits,
			SUM(v.depth) AS depths, SUM(SIZE(MEMBERS(FRAGMENT_BY_ID(v.'fragment'._id)))) AS members`,
			[]Cell{{Type: query.TYPE_INTEGER, Int64: 7}, {Type: query.TYPE_INTEGER, Int64: 19}, {Type: query.TYPE_INTEGER, Int64: 6}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := query.Compile(tc.text, params)
			if err != nil {
				t.Fatal(err)
			}
			result, err := ExecutePlan(context.Background(), db, plan)
			if err != nil || len(result.Rows) != 1 || !reflect.DeepEqual(result.Rows[0], tc.want) {
				t.Fatalf("got %v, %v; want %v", result, err, tc.want)
			}
		})
	}
}

func TestQueryWorkBudgetBoundary(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	exec := execution{ctx: ctx, work: maxWork - 1}
	if err := exec.charge(); err != nil || exec.work != maxWork {
		t.Fatalf("last unit of work: got %d, %v", exec.work, err)
	}
	if err := exec.charge(); !errors.Is(err, ErrBudget) || exec.work != maxWork {
		t.Fatalf("past the limit: got %d, %v", exec.work, err)
	}
	cancel()
	if err := exec.charge(); !errors.Is(err, context.Canceled) || exec.work != maxWork {
		t.Fatalf("canceled operation: got %d, %v", exec.work, err)
	}
}

func TestOccurrenceWorkBudgetWithSharedChild(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	graph := generateModelGraph(0)
	graph.fragments = graph.fragments[:4]
	node := func(id graphid.EntityId) graphid.GraphID { return fixtureID(graphid.ENTITY_TYPE_NODE, id) }
	graph.members = [][]modelMember{
		{{id: node(2), child: 1}, {id: node(3), child: 2}},
		{{id: node(4), child: 3}},
		{{id: node(4), child: 3}},
		{{id: node(5), child: -1}},
	}
	if err := db.WithStorageRequest(ctx, true, graph.store); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		budget int
		visits int
		err    error
	}{
		{name: "all occurrences", budget: 11, visits: 2},
		{name: "cached member exceeds budget", budget: 10, visits: 1, err: ErrBudget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var visits int
			err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				exec := execution{ctx: ctx, db: snapshot, work: maxWork - tc.budget}
				return exec.nestedFragments(graph.fragments[0].Id, false, func(row value) error {
					if row.GraphID == graph.fragments[3].Id {
						visits++
						if row.depth != 3 || row.memberCount != 1 {
							t.Fatalf("shared fragment at depth %d has %d members", row.depth, row.memberCount)
						}
					}
					return nil
				})
			})
			if !errors.Is(err, tc.err) || visits != tc.visits {
				t.Fatalf("got %d shared visits, %v; want %d, %v", visits, err, tc.visits, tc.err)
			}
		})
	}
}
