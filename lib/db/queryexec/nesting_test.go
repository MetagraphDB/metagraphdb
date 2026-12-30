package queryexec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func nestingQuery(t *testing.T, db *database.MetagraphDb, text string) [][]Cell {
	t.Helper()
	plan, err := query.Compile(text, nil)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	result, err := ExecutePlan(context.Background(), db, plan)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return result.Rows
}

const nestingSetup = `WRITE {
 CREATE NODE AS shop SET name='Shop';
 CREATE NODE IN shop AS checkout SET name='Checkout';
 CREATE NODE IN shop AS bank SET name='Bank';
 CREATE EDGE FROM checkout TO bank IN shop AS payment SET name='Pay';
 CREATE NODE IN payment AS verifier SET name='Verify';
 ADD [payment] >> (bank);
 CREATE EDGE FROM verifier TO bank IN payment AS step SET name='Step', latency_ms=41;
 CREATE NODE IN step AS event SET name='Sign';
}`

func TestNestingQueries(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			run := func(q string) [][]Cell { t.Helper(); return nestingQuery(t, db, q) }
			run(nestingSetup)
			for _, tc := range []struct{ text, want string }{
				{"FROM NODE('node-1:1') AS s MATCH (s)>>[p]>>[r]>>(x) RETURN x.name", "Sign"},
				{"FROM EDGE('edge-1:1') AS p MATCH (a)-[p]->(b) RETURN a.name,b.name", "Checkout Bank"},
				{"FROM EDGE('edge-1:1') AS p MATCH (a)-[p]->(a) RETURN a.name", ""},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] WITH r AS sub MATCH [sub] >> (x) RETURN x.name", "Sign"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] MATCH [r] <<{1,2} [p] WITH DEPTH AS d RETURN p.name,d", "Pay 1"},
				{"FROM NODE('node-5:1') AS x MATCH (x)<<[r]<<[p]<<(s) RETURN s.name", "Shop"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] MATCH (a)-[r]->(b) RETURN a.name,b.name", "Verify Bank"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] MATCH (b)<-[r]-(a) RETURN a.name,b.name", "Verify Bank"},
				{"FROM NODE('node-2:1') AS a MATCH (a)-[p]->(b) MATCH [p] >> [r] >> (x) RETURN x.name", "Sign"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> (a)-[r]->(b), [p] >> [r], [p] >> (b) RETURN a.name,r.name,b.name", "Verify Step Bank"},
				{"FROM NODE('node-1:1') AS s MATCH (s) >> [p {name:'Pay'}] >> (a {name:'Verify'})-[r]->(b) MATCH [p] >> [r] RETURN r.name", "Step"},
				{"FROM EDGE AS e WHERE EXISTS { MATCH [e] >> [sub] WHERE sub.latency_ms > 30 } RETURN e.name, COUNT { MATCH [e] >> (n) } AS ns, COUNT { MATCH [e] >> [r] } AS es", "Pay 2 1"},
				{"FROM NODE('node-1:1') AS s MATCH (s) >>{1,3} (n) WITH DEPTH AS d RETURN n.name AS item,d AS depth ORDER BY depth,item", "Bank 1 Checkout 1 Verify 2 Sign 3"},
				{"FROM NODE('node-1:1') AS s MATCH (s) >>{2} (n) RETURN n.name AS item ORDER BY item", "Bank Verify"},
				{"FROM NODE('node-5:1') AS x MATCH (x) <<{1,3} [e] WITH DEPTH AS d RETURN e.name,d AS depth ORDER BY depth", "Step 1 Pay 2"},
				{"FROM EDGE('edge-2:1') AS r OPTIONAL MATCH [r] >> [sub] WITH DEPTH AS d RETURN r.name,sub._id,d", "Step null null"},
				{"FROM EDGE('edge-2:1') AS r MATCH [r] >>{0} (x) RETURN x.name", ""},
				{"FROM EDGE('edge-2:1') AS r MATCH [r] >>{0} [x] WITH DEPTH AS d RETURN x.name,d", "Step 0"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] >> (n) WITH DEPTH AS d RETURN n.name,d", "Sign 1"},
				{"FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] MATCH (a)-[r]->(b) MATCH [r] >> (b) RETURN b.name", ""},
			} {
				rows := run(tc.text)
				got := ""
				for _, row := range rows {
					for _, c := range row {
						if got != "" {
							got += " "
						}
						switch {
						case c.Null:
							got += "null"
						case c.Type == query.TYPE_INTEGER:
							got += fmt.Sprint(c.Int64)
						default:
							got += c.String
						}
					}
				}
				if got != tc.want {
					t.Errorf("%s: got %q want %q", tc.text, got, tc.want)
				}
			}
			if rows := run("WRITE { LET p=EDGE('edge-1:1'); CREATE NODE IN p AS newMember SET name='new'; MATCH [p] >> (n {name:'new'}) << [p] UPDATE n SET hits=1; RETURN n.hits }"); len(rows) != 1 || rows[0][0].Int64 != 1 {
				t.Fatal(rows)
			}
			run("WRITE { LET p=EDGE('edge-1:1'); LET n=NODE('node-6:1'); REMOVE [p] >> (n); }")
			run("WRITE { LET p=EDGE('edge-1:1'); LET b=NODE('node-3:1'); CREATE EDGE FROM b TO b IN p AS e SET name='extra'; MATCH [p] >> [s {name:'extra'}] UPDATE s SET checked=TRUE; }")
			if rows := run("FROM EDGE AS e WHERE e.checked=TRUE RETURN e.name"); len(rows) != 1 || rows[0][0].String != "extra" {
				t.Fatal(rows)
			}
			run("WRITE { LET s=NODE('node-1:1'); LET x=NODE('node-5:1'); ADD (s) << (x); }")
			if rows := run("FROM NODE('node-1:1') AS s MATCH (s) >>{4} (s) RETURN s.name"); len(rows) != 1 {
				t.Fatal(rows)
			}
			if rows := run("FROM NODE('node-1:1') AS s MATCH (s) >>{0,8} (n) RETURN n.name"); len(rows) != 5 {
				t.Fatal(rows)
			}
			db.Config.Query.SortMaxBytes = 1
			plan, err := query.Compile("FROM NODE AS s MATCH (s) >>{1,3} (n) RETURN n.name", nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ExecutePlan(context.Background(), db, plan); !errors.Is(err, ErrBudget) {
				t.Fatal(err)
			}
		})
	}
}

func TestNestingConcurrentFirstAssignment(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", layout, compact), func(t *testing.T) {
				db := openQueryModelWithKeys(t, layout, compact)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				run := func(q string) [][]Cell { t.Helper(); return nestingQuery(t, db, q) }
				run("WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS p; }")
				const refs = "LET a=NODE('node-1:1'); LET b=NODE('node-2:1'); LET p=EDGE('edge-1:1'); "
				parallel := func(left, right string) []error {
					t.Helper()
					done := make(chan error, 2)
					start := make(chan struct{})
					for _, body := range []string{left, right} {
						plan := writePlan(t, refs+body)
						go func() { <-start; _, err := ExecutePlan(ctx, db, plan); done <- err }()
					}
					close(start)
					return []error{<-done, <-done}
				}
				for _, err := range parallel("ADD [p] >> (a);", "ADD (b) << [p];") {
					if err != nil {
						t.Fatal(err)
					}
				}
				for _, q := range []string{"FROM EDGE AS p MATCH [p] >> (x) RETURN x._id", "FROM NODE AS x MATCH (x) << [p] RETURN x._id", "FROM EDGE AS p MATCH MEMBER NODE x IN FRAGMENT FRAGMENT_BY_ID(p._fragment) RETURN x._id"} {
					if rows := run(q); len(rows) != 2 {
						t.Fatalf("%s: %v", q, rows)
					}
				}
				if rows := run("FROM FRAGMENT AS f RETURN f._id"); len(rows) != 1 {
					t.Fatal(rows)
				}
				exactlyOne := func(errs []error) {
					t.Helper()
					if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrPrecondition) {
						t.Fatal(errs)
					}
				}
				exactlyOne(parallel("ADD (a) >> [p];", "ADD [p] << (a);"))
				exactlyOne(parallel("MOVE [p] >> (a) TO (b);", "MOVE (a) << [p] TO (b);"))
				if rows := run("FROM NODE('node-1:1') AS a MATCH (a) << (b) RETURN b._id"); len(rows) != 1 {
					t.Fatal(rows)
				}
				const before = "FROM EDGE AS p MATCH [p] >> (x) RETURN x._id"
				abort := errors.New("cancel before publication")
				_, err := ExecutePlanChecked(ctx, db, writePlan(t, refs+"MOVE [p] >> (b) TO (a);"), func(Result) error {
					if rows := run(before); len(rows) != 1 || rows[0][0].GraphID.EntityId != 2 {
						return fmt.Errorf("partial move %v", rows)
					}
					return abort
				})
				if !errors.Is(err, abort) {
					t.Fatal(err)
				}
				if rows := run(before); len(rows) != 1 {
					t.Fatal(rows)
				}
				if _, err := ExecutePlan(ctx, db, writePlan(t, refs+"MOVE [p] >> (b) TO [p];")); !errors.Is(err, ErrPrecondition) {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestNestingDiamond(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	run := func(q string) [][]Cell { t.Helper(); return nestingQuery(t, db, q) }
	run("WRITE { CREATE NODE AS a; CREATE NODE IN a AS b; CREATE EDGE FROM a TO b IN a AS c; CREATE NODE IN b AS d SET hits=0; ADD [c] >> (d); ADD (d) >> (a); }")
	// Both routes end at d. The cycle returns to a every three steps.
	for minDepth := 0; minDepth <= 5; minDepth++ {
		for maxDepth := minDepth; maxDepth <= 6; maxDepth++ {
			for _, up := range []bool{false, true} {
				arrow := ">>"
				if up {
					arrow = "<<"
				}
				want := map[int]int{}
				for depth := minDepth; depth <= maxDepth; depth++ {
					i := depth % 3
					if up {
						i = (3 - i) % 3
					}
					if _, seen := want[i+1]; !seen {
						want[i+1] = depth
					}
				}
				text := fmt.Sprintf("FROM NODE('node-1:1') AS a MATCH (a) %s{%d,%d} (x) WITH DEPTH AS d RETURN x._id,d", arrow, minDepth, maxDepth)
				rows := run(text)
				for _, row := range rows {
					id := int(row[0].GraphID.EntityId)
					if depth, ok := want[id]; !ok || depth != int(row[1].Int64) {
						t.Fatalf("%s: %v", text, rows)
					}
					delete(want, id)
				}
				if len(want) != 0 {
					t.Fatalf("%s: missing %v", text, want)
				}
			}
		}
	}
	rows := run("WRITE {LET a=NODE('node-1:1'); MATCH (a) >>{2} (x) UPDATE x SET hits=x.hits+1; RETURN x.hits }")
	if len(rows) != 1 || rows[0][0].Int64 != 1 {
		t.Fatal(rows)
	}
}

func TestNestingWideOwner(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			run := func(q string) [][]Cell { t.Helper(); return nestingQuery(t, db, q) }
			var setup strings.Builder
			setup.WriteString("WRITE { CREATE NODE AS a;")
			for i := 0; i < 512; i++ {
				fmt.Fprintf(&setup, "CREATE NODE IN a AS n%d;", i)
			}
			setup.WriteString("CREATE EDGE FROM a TO n511 IN a AS r; }")
			run(setup.String())
			const root = "FROM NODE('node-1:1') AS a "
			if rows := run(root + "MATCH (a) >> (n) RETURN n._id"); len(rows) != 512 {
				t.Fatal(len(rows))
			}
			db.Config.Query.WorkBudget = 32
			for _, q := range []string{
				root + "MATCH (a) >> (n) RETURN n._id LIMIT 1",
				root + "WHERE EXISTS { MATCH (a) >> (n) } RETURN a._id",
				root + "WHERE EXISTS { MATCH (a) >>{1,2} (n) } RETURN a._id",
				root + "OPTIONAL MATCH (a) >> (n) RETURN n._id LIMIT 1",
				root + "MATCH (a) >>{1,2} (n) RETURN n._id LIMIT 1",
				root + "MATCH (a) >> (n) MATCH (n) << (a) RETURN n._id LIMIT 1",
				root + "MATCH (a) >> [r] RETURN r._id",
				root + "MATCH (a)-[r]->(n), (a) >> (n) RETURN n._id",
				"FROM NODE('node-513:1') AS n MATCH (n) << (a) RETURN a._id",
			} {
				if rows := run(q); len(rows) != 1 {
					t.Fatalf("%s: %v", q, rows)
				}
			}
			for _, q := range []string{
				root + "MATCH (a) >> (n) RETURN COUNT(*) AS c LIMIT 1",
				root + "MATCH (a) >> (n) RETURN n._id AS id ORDER BY id LIMIT 1",
			} {
				plan, err := query.Compile(q, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ExecutePlan(context.Background(), db, plan); !errors.Is(err, ErrBudget) {
					t.Fatalf("%s: expected full scan to exceed budget, got %v", q, err)
				}
			}
		})
	}
}

// Cross a storage batch boundary and a node/edge boundary. The first batch
// is reordered on legacy keys, and later batches reuse its assignment buffer.
func TestNestingBatchAssignments(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", layout, compact), func(t *testing.T) {
				db := openQueryModelWithKeys(t, layout, compact)
				node := func(i int) gid { return fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i)) }
				g := modelGraph{members: make([][]modelMember, 5)}
				owners := []gid{node(1), node(2), node(257), node(memberBatchSize + 2), fixtureID(graphid.ENTITY_TYPE_EDGE, 1)}
				for i, owner := range owners {
					f := entities.NewFragment(nil, nil)
					f.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, graphid.EntityId(i+1)))
					f.SetAssignedEntityId(owner)
					g.fragments = append(g.fragments, f)
					if i > 0 {
						g.members[0] = append(g.members[0], modelMember{id: owner, child: i})
						g.members[i] = []modelMember{{id: node(10000 + i), child: -1}}
					}
				}
				for i := 3; i <= memberBatchSize+1; i++ {
					if i != 257 {
						g.members[0] = append(g.members[0], modelMember{id: node(i), child: -1})
					}
				}
				ctx := context.Background()
				if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
					if err := g.store(w); err != nil {
						return err
					}
					root := entities.NewNode()
					root.SetGraphId(node(1))
					root.SetAssignedFragment(g.fragments[0])
					return w.NodeRepo.Set(root)
				}); err != nil {
					t.Fatal(err)
				}
				const down = "FROM NODE('node-1:1') AS a MATCH (a) >>{2} (x) RETURN x._id"
				// Only four owners can expand. Empty owners must not occupy
				// the next frontier or trigger one record lookup per leaf.
				db.Config.Query.SortMaxBytes = 1024
				db.Config.Query.WorkBudget = memberBatchSize + 64
				rows := nestingQuery(t, db, down)
				want := map[gid]bool{node(10001): true, node(10002): true, node(10003): true, node(10004): true}
				for _, row := range rows {
					if !want[row[0].GraphID] {
						t.Fatal(rows)
					}
					delete(want, row[0].GraphID)
				}
				if len(want) != 0 {
					t.Fatal(want)
				}
				// A stored assignment alone is not proof of ownership.
				if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
					g.fragments[1].SetAssignedEntityId(node(257))
					return w.FragmentRepo.Set(g.fragments[1])
				}); err != nil {
					t.Fatal(err)
				}
				plan, err := query.Compile(down, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = ExecutePlan(ctx, db, plan); !errors.Is(err, ErrData) {
					t.Fatalf("bad back-reference: %v", err)
				}
			})
		}
	}
}

func TestNestingSnapshotAcrossLevels(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			run := func(q string) [][]Cell { t.Helper(); return nestingQuery(t, db, q) }
			// All assignments are private to the WRITE when MATCH runs.
			rows := run(`WRITE {
 CREATE NODE AS a;
 CREATE NODE IN a AS b;
 CREATE NODE IN b AS c;
 CREATE NODE AS d;
 MATCH (a) >>{2} (x) UPDATE x SET hits=1;
 RETURN x._id
}`)
			if len(rows) != 1 || rows[0][0].GraphID.EntityId != 3 {
				t.Fatal(rows)
			}
			const down = "FROM NODE('node-1:1') AS a MATCH (a) >>{1,2} (x) RETURN x._id"
			plan, err := query.Compile(down, nil)
			if err != nil {
				t.Fatal(err)
			}
			move := writePlan(t, "LET b=NODE('node-2:1'); LET c=NODE('node-3:1'); LET d=NODE('node-4:1'); MOVE (b) >> (c) TO (d);")
			ctx := context.Background()
			var ids []graphid.EntityId
			err = ExecuteReadRows(ctx, db, plan, func(row []Cell) error {
				ids = append(ids, row[0].GraphID.EntityId)
				if len(ids) == 1 {
					// Publish between obtaining b's assignment and reading its members.
					_, err := ExecutePlan(ctx, db, move)
					return err
				}
				return nil
			})
			if err != nil || len(ids) != 2 || ids[0] != 2 || ids[1] != 3 {
				t.Fatalf("open snapshot: %v, %v", ids, err)
			}
			if rows := run(down); len(rows) != 1 || rows[0][0].GraphID.EntityId != 2 {
				t.Fatalf("new snapshot: %v", rows)
			}
		})
	}
}
