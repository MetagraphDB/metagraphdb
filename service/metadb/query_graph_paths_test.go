package metadb

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQueryGraphPaths(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: layout}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(text string) []*pb.QueryRow {
				t.Helper()
				return scalarQuery(t, client, text, nil)
			}
			run(`WRITE {
                CREATE NODE AS a SET label='A',active=true;
                CREATE NODE AS b SET label='B',active=true;
                CREATE NODE AS c SET label='C',active=true;
                CREATE NODE AS d SET label='D',active=false;
                CREATE EDGE FROM a TO b AS first SET cost=2,road=true;
                CREATE EDGE FROM a TO b AS second SET cost=2,road=true;
                CREATE EDGE FROM b TO c AS third SET cost=0,road=true;
                CREATE EDGE FROM a TO c AS shortcut SET cost=9,road=false;
                CREATE EDGE FROM c TO a AS back SET cost=4,road=false;
                CREATE EDGE FROM b TO b AS loop SET road=true;
                CREATE EDGE FROM c TO d AS last SET cost=1,road=true;
                CREATE FRAGMENT FOR d AS f;
                ADD a TO f; ADD b TO f; ADD c TO f;
                ADD first TO f; ADD third TO f;
                RETURN a
            }`)
			const from = "FROM NODE('node-1:1') AS a "
			const shortest = "MATCH p = ALL SHORTEST PATHS (a)-[e]->{1,3}(b) WEIGHT BY e.cost "
			rows := run(from + shortest + "WHERE b.label='C' RETURN p, COST(p) AS cost, LENGTH(p) AS hops, NODES(p) AS vertices, EDGES(p) AS links ORDER BY cost")
			if len(rows) != 2 {
				t.Fatalf("parallel shortest paths: %v", rows)
			}
			firstEdges := map[string]bool{}
			for _, row := range rows {
				v := row.Values
				nodes, edges := v[3].GetList().GetValues(), v[4].GetList().GetValues()
				if !slices.Equal(v[0].GetPath().GetNodeIds(), []string{"node-1:1", "node-2:1", "node-3:1"}) ||
					v[1].GetInteger() != 2 || v[2].GetInteger() != 2 || len(nodes) != 3 || len(edges) != 2 ||
					nodes[1].GetGraphIdText() != "node-2:1" || edges[1].GetGraphIdText() != "edge-3:1" {
					t.Fatalf("wrong path: %v", row)
				}
				firstEdges[edges[0].GetGraphIdText()] = true
			}
			if len(firstEdges) != 2 {
				t.Fatal(firstEdges)
			}
			for _, tc := range []struct {
				q        string
				expected int64
			}{
				{"MATCH p = SHORTEST PATH (a)-->(b) WHERE b.label='C' RETURN LENGTH(p) AS result", 1},
				{shortest + "WHERE b.label='D' RETURN COUNT(*) AS result", 2},
				{"MATCH p = SHORTEST PATH (a)-->{1,2}(b) WEIGHT BY cost WHERE b.label='D' RETURN COST(p) AS result", 10},
				{"MATCH p = SHORTEST (a)-->{0,0}(b) RETURN LENGTH(p) AS result", 0},
				{"MATCH p = ACYCLIC (a)<--{1}(b) WHERE b.label='C' RETURN COST(p) AS result", 1},
				{"MATCH p = ALL SHORTEST (a)--{1,2}(b) WHERE b.label='C' RETURN COUNT(*) AS result", 2},
				{"MATCH p = CYCLE (a)-->{1,4}(a) RETURN COUNT(*) AS result", 3},
				{"MATCH p = TRAIL (a)-->{2}(b) WHERE b.label='B' RETURN COUNT(*) AS result", 2},
				{"MATCH p = TRAIL (a)-->{3}(b) WHERE b.label='B' RETURN COUNT(*) AS result", 2},
				{"MATCH WALK (a)<--{0,1}(b) RETURN COUNT(*) AS result", 2},
				{"MATCH WALK (a)--{0,1}(b) RETURN COUNT(*) AS result", 3},
				{"MATCH (a)-[e {cost: 2, road: true}]->(b {label:'B',active:true}) RETURN COUNT(*) AS result", 2},
				{"MATCH p = ACYCLIC (a)-[e {road:true}]->{1,3}(b {active:true}) EACH WHERE e.cost < 3 WHERE b.label='C' RETURN COUNT(*) AS result", 2},
				{"MATCH p = ACYCLIC (a)-[e]->{2}(b) EACH WHERE b.label!='B' WHERE b.label='C' RETURN COUNT(*) AS result", 0},
				{"IN FRAGMENT('fragment-1:1') { " + shortest + "} WHERE b.label='C' RETURN COUNT(*) AS result", 1},
			} {
				got := run(from + tc.q)
				if len(got) != 1 || got[0].Values[0].GetInteger() != tc.expected || got[0].Values[0].GetNull() {
					t.Errorf("%s: got %v, want %d", tc.q, got, tc.expected)
				}
			}
			rows = run(from + "MATCH p = ACYCLIC (a)-->{1}(b) WHERE b.label='B' MATCH q = SHORTEST (b)-->{1,2}(c) WHERE c.label='D' RETURN p,q,c.label ORDER BY c.label")
			if len(rows) != 2 || len(rows[0].Values[0].GetPath().GetEdgeIds()) != 1 || len(rows[0].Values[1].GetPath().GetEdgeIds()) != 2 || rows[0].Values[2].GetStringValue() != "D" {
				t.Fatalf("pipeline paths: %v", rows)
			}
			rows = run(from + "MATCH ACYCLIC (a)-->{1}(b) WHERE b.label='B' MATCH (b)-->(c) WHERE c.label='C' RETURN c.label")
			if len(rows) != 2 || rows[0].Values[0].GetStringValue() != "C" {
				t.Fatalf("anonymous path stage: %v", rows)
			}
			rows = run("FROM FRAGMENT('fragment-1:1') AS f MATCH MEMBER NODE n IN FRAGMENT f OPTIONAL MATCH p = SHORTEST (n)-->{1}(b) WHERE b.label='D' RETURN n.label, COST(p) AS price ORDER BY n.label")
			if len(rows) != 3 || !rows[0].Values[1].GetNull() || !rows[1].Values[1].GetNull() || rows[2].Values[1].GetInteger() != 1 {
				t.Fatalf("optional paths: %v", rows)
			}
			rows = run(from + "MATCH p = SHORTEST (a)-->(b) WHERE b.label='D' WITH NODES(p) AS ids UNWIND ids AS id RETURN string(NODE(id).label) AS name ORDER BY name")
			if len(rows) != 3 || rows[0].Values[0].GetStringValue() != "A" || rows[2].Values[0].GetStringValue() != "D" {
				t.Fatalf("UNWIND path: %v", rows)
			}
			rows = run("FROM NODE('node-2:1') AS b RETURN DEGREE(b) AS total, IN_DEGREE(b) AS incoming, OUT_DEGREE(b) AS outgoing")
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 5 || rows[0].Values[1].GetInteger() != 3 || rows[0].Values[2].GetInteger() != 2 {
				t.Fatal(rows)
			}
			got, err := client.Query(context.Background(), &pb.QueryRequest{Text: "EXPLAIN " + from + shortest + "RETURN p"})
			if err != nil || !strings.Contains(got.GetExplanation().GetPhysical(), "BoundedDijkstra") {
				t.Fatal(got, err)
			}
			run("WRITE { UPDATE EDGE('edge-1:1') SET cost=-1; }")
			got, err = client.Query(context.Background(), &pb.QueryRequest{Text: from + shortest + "RETURN p"})
			if got != nil || status.Code(err) != codes.InvalidArgument {
				t.Fatal(got, err)
			}
		})
	}
}

func TestShortestPathLimits(t *testing.T) {
	conf := &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: "keys"}}
	db := openQueryContractDatabase(t, conf)
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, client, `WRITE {
        CREATE NODE AS a;
        CREATE NODE AS b;
        CREATE NODE AS c;
        CREATE EDGE FROM a TO b AS first SET cost=9223372036854775807;
        CREATE EDGE FROM b TO c AS next SET cost=1;
        RETURN a
    }`, nil)
	const query = "FROM NODE('node-1:1') AS n MATCH p = SHORTEST (n)-->{1,3}(m) WEIGHT BY cost RETURN p"
	check := func(code codes.Code) {
		t.Helper()
		response, err := client.Query(context.Background(), &pb.QueryRequest{Text: query})
		if response != nil || status.Code(err) != code {
			t.Fatalf("%v, %v", response, err)
		}
	}
	check(codes.InvalidArgument)
	conf.Query.SortMaxBytes = 1
	check(codes.ResourceExhausted)
}

// Compare the search against an exhaustive, independent reference. Two paths
// with the same vertex sequence can use different parallel edge IDs.
func TestAllShortestPathsReference(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	type edge struct{ from, to, cost int }
	edges := []edge{
		{0, 1, 2}, {0, 2, 2}, {0, 3, 4}, {1, 2, 0}, {2, 1, 0}, {1, 3, 2}, {1, 3, 2},
		{2, 3, 2}, {3, 4, 1}, {4, 5, 3}, {4, 2, 1}, {5, 3, 2}, {2, 4, 5}, {2, 2, 0},
	}
	var write strings.Builder
	write.WriteString("WRITE {")
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&write, "CREATE NODE AS n%d;", i)
	}
	for i, e := range edges {
		fmt.Fprintf(&write, "CREATE EDGE FROM n%d TO n%d AS e%d SET cost=%d;", e.from, e.to, i, e.cost)
	}
	write.WriteString("RETURN n0 }")
	scalarQuery(t, client, write.String(), nil)
	for _, bounds := range [][2]int{{0, 4}, {1, 3}, {2, 5}} {
		minimum, maximum := bounds[0], bounds[1]
		for _, weighted := range []bool{false, true} {
			type answer struct {
				cost  int
				paths []string
			}
			want := make(map[string]answer)
			var walk func(int, int, int, []string)
			walk = func(node, cost, seen int, ids []string) {
				if len(ids) >= minimum {
					key := fmt.Sprintf("node-%d:1", node+1)
					best, ok := want[key]
					if !ok || cost < best.cost {
						best = answer{cost: cost}
					}
					if cost == best.cost {
						best.paths = append(best.paths, strings.Join(ids, ","))
						want[key] = best
					}
				}
				if len(ids) == maximum {
					return
				}
				for i, e := range edges {
					if e.from != node || seen&(1<<e.to) != 0 {
						continue
					}
					weight := 1
					if weighted {
						weight = e.cost
					}
					walk(e.to, cost+weight, seen|1<<e.to, append(ids, fmt.Sprintf("edge-%d:1", i+1)))
				}
			}
			walk(0, 0, 1, nil)
			weight := ""
			if weighted {
				weight = "WEIGHT BY cost"
			}
			// COUNT(*) may choose the unit-cost frontier only for SHORTEST
			// with a lower bound of zero or one. Check both modes against
			// simple path enumeration, including ties, cycles and self-loops.
			numPaths := 0
			for _, best := range want {
				numPaths += len(best.paths)
			}
			for mode, expected := range map[string]int{"SHORTEST": len(want), "ALL SHORTEST": numPaths} {
				q := fmt.Sprintf("FROM NODE('node-1:1') AS n MATCH p = %s (n)-->{%d,%d}(m) %s RETURN COUNT(*) AS c", mode, minimum, maximum, weight)
				result := scalarQuery(t, client, q, nil)
				if len(result) != 1 || result[0].Values[0].GetInteger() != int64(expected) {
					t.Fatalf("%s: %v want %d", q, result, expected)
				}
			}
			query := fmt.Sprintf("FROM NODE('node-1:1') AS n MATCH p = ALL SHORTEST (n)-->{%d,%d}(m) %s RETURN m._id, p, COST(p) AS total", minimum, maximum, weight)
			rows := scalarQuery(t, client, query, nil)
			for _, row := range rows {
				key := row.Values[0].GetGraphIdText()
				got := strings.Join(row.Values[1].GetPath().GetEdgeIds(), ",")
				best := want[key]
				idx := slices.Index(best.paths, got)
				if idx < 0 || int64(best.cost) != row.Values[2].GetInteger() {
					t.Fatalf("%s: %v, expected %v", query, row, best)
				}
				best.paths = slices.Delete(best.paths, idx, idx+1)
				want[key] = best
			}
			for key, best := range want {
				if len(best.paths) > 0 {
					t.Fatalf("%s: missing %s %v", query, key, best.paths)
				}
			}
		}
	}
}
