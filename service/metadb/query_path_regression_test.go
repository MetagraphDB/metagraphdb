package metadb

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestZeroHopPropertiesAndPathDirections(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, ordered := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/ordered=%t", layout, ordered), func(t *testing.T) {
				conf := &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: layout, PebbleEntityIDKeys: ordered}}
				db := openQueryContractDatabase(t, conf)
				client := newQueryTestClient(t, &MetaDBService{Mdb: db})
				run := func(s string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, s, nil) }
				run("WRITE { CREATE NODE AS a SET name='A', active=true; CREATE NODE AS b SET name='B', active=true; CREATE NODE AS c SET name='C'; CREATE EDGE FROM a TO b AS e; CREATE EDGE FROM c TO b AS f; }")
				const from = "FROM NODE('node-1:1') AS a MATCH "
				for _, mode := range []string{"WALK", "p = ACYCLIC", "p = TRAIL", "p = SHORTEST", "p = ALL SHORTEST"} {
					for _, tc := range []struct{ depth, filter, want string }{
						{"0,1", "name:'B'", "B"}, {"0,1", "name:'A'", "A"}, {"0,1", "active:true", "AB"}, {"0,1", "missing:'x'", ""}, {"0,0", "name:'B'", ""}, {"0,0", "name:'A'", "A"},
					} {
						q := from + mode + " (a)-->{" + tc.depth + "}(b {" + tc.filter + "}) RETURN DISTINCT b.name ORDER BY b.name"
						var got string
						for _, r := range run(q) {
							got += r.Values[0].GetStringValue()
						}
						if got != tc.want {
							t.Errorf("%s = %q, want %q", q, got, tc.want)
						}
					}
				}
				for _, mode := range []string{"ACYCLIC", "TRAIL", "SHORTEST", "ALL SHORTEST"} {
					for _, sort := range []string{"", " ORDER BY b.name"} {
						rows := run(from + "p = " + mode + " (a)--{2}(b) WHERE b.name='C' RETURN p,b.name" + sort)
						if len(rows) != 1 || !slices.Equal(rows[0].Values[0].GetPath().GetDirections(), []pb.QueryPath_Direction{pb.QueryPath_FORWARD, pb.QueryPath_REVERSE}) {
							t.Fatalf("wrong directions %s %s: %v", mode, sort, rows)
						}
						data, err := protojson.Marshal(rows[0].Values[0].GetPath())
						if err != nil || !strings.Contains(string(data), "REVERSE") {
							t.Fatalf("directions missing from JSON %s %v", data, err)
						}
					}
				}
				rows := run("FROM NODE('node-2:1') AS a MATCH p = ACYCLIC (a)<--{1}(b) RETURN p LIMIT 1")
				if len(rows) != 1 || !slices.Equal(rows[0].Values[0].GetPath().GetDirections(), []pb.QueryPath_Direction{pb.QueryPath_REVERSE}) {
					t.Fatalf("incoming %v", rows)
				}
				rows = run(from + "p = SHORTEST (a)-->{0,1}(b {name:'B'}) RETURN COUNT(*) AS c")
				if len(rows) != 1 || rows[0].Values[0].GetInteger() != 1 {
					t.Fatalf("count-only shortcut %v", rows)
				}
			})
		}
	}
}

func TestDynamicCollectionsInScalarOperations(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	c := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, c, "WRITE { CREATE NODE AS n SET val=2; }", nil)
	for _, obj := range []string{"{x:[1],y:[2]}", "{x:{k:1},y:{k:2}}"} {
		for _, suffix := range []string{"WHERE m.x=m.y RETURN m.x", "WHERE m.x<>m.y RETURN m.x", "RETURN NULLIF(m.x,m.y) AS value", "RETURN MIN(m.x) AS v", "RETURN MAX(m.x) AS v", "RETURN m.x ORDER BY m.x", "RETURN DISTINCT m.x ORDER BY m.x", "WHERE m.x IN [1,2] RETURN m.x", "WHERE m.x BETWEEN 0 AND 2 RETURN m.x"} {
			q := "FROM NODE AS n WITH " + obj + " AS m " + suffix
			resp, err := c.Query(context.Background(), &pb.QueryRequest{Text: q})
			if resp != nil || status.Code(err) != codes.InvalidArgument {
				t.Errorf("%s got %v %v", q, resp, err)
			}
		}
	}
	rows := scalarQuery(t, c, "FROM NODE AS n WITH {x:n.val,y:2,z:[2]} AS m WHERE m.x=m.y AND m.x IN m.z RETURN m.x", nil)
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 2 {
		t.Fatalf("valid scalar comparison %v", rows)
	}
}

func TestSmallLimitTraversalWork(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: layout}}
			db := openQueryContractDatabase(t, conf)
			c := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(q string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, c, q, nil) }
			run("WRITE { CREATE NODE AS a; }")
			for i := 0; i < 48; i++ {
				run(fmt.Sprintf("WRITE { LET a=NODE('node-1:1'); CREATE NODE AS b SET seq=%d; CREATE EDGE FROM a TO b AS e; CREATE FRAGMENT FOR b AS f; ADD a TO f; }", i))
			}
			const start = "FROM NODE('node-1:1') AS a MATCH "
			conf.Query.WorkBudget = 64
			for _, query := range []string{"(a)-->(b) RETURN b._id LIMIT 1", "(a)-[e]->(b) RETURN b._id LIMIT 1", "FRAGMENT f CONTAINING a TRANSITIVELY MAX DEPTH 1 RETURN f._id LIMIT 1", "FRAGMENT f CONTAINING a TRANSITIVELY RETURN f._id LIMIT 1"} {
				if rows := run(start + query); len(rows) != 1 {
					t.Fatal(query, rows)
				}
			}
			conf.Query.WorkBudget = 10000
			rows := run(start + "(a)-->(b) WHERE b.seq=47 RETURN b.seq LIMIT 1")
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 47 {
				t.Fatalf("filtered second packet %v", rows)
			}
		})
	}
}
