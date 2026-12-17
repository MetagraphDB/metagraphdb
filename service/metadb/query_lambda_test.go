package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQueryLambda(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
			run(`WRITE {
				CREATE NODE AS a SET rank = 1, role = 'primary';
				CREATE NODE AS b SET rank = 2;
				CREATE NODE AS c SET rank = 3;
				CREATE EDGE FROM a TO b AS e;
				CREATE FRAGMENT FOR a AS f;
				CREATE FRAGMENT FOR c AS g;
				ADD a TO f; ADD b TO f; ADD e TO f; ADD b TO g;
			}`)
			const projection = "FROM NODE('node-1:1') AS n RETURN "
			for _, tc := range []struct{ input, results string }{
				{"[]", "FTTF"},
				{"[1]", "TTFT"},
				{"[1,1]", "TTFF"},
				{"[-1]", "FFTF"},
				{"[1,-1]", "TFFT"},
				{"[NULL]", "????"},
				{"[NULL,1]", "T?F?"},
				{"[NULL,-1]", "?F??"},
				{"[NULL,1,1]", "T?FF"},
				{"NULL", "????"},
			} {
				query := projection
				for _, op := range []string{"ANY", "ALL", "NONE", "SINGLE"} {
					if query != projection {
						query += ", "
					}
					query += op + "(v IN " + tc.input + " WHERE v > 0) AS is_" + op
				}
				got := ""
				for _, v := range run(query)[0].Values {
					switch v.GetValue().(type) {
					case *pb.QueryValue_BoolValue:
						if v.GetBoolValue() {
							got += "T"
						} else {
							got += "F"
						}
					case *pb.QueryValue_Null:
						got += "?"
					default:
						t.Fatalf("expected bool or NULL: %v", v)
					}
				}
				if got != tc.results {
					t.Errorf("%s: got %s, want %s", tc.input, got, tc.results)
				}
			}
			// Each predicate stops at a decisive element. Division by zero
			// in the tail must not affect the answer.
			qs := run(projection + `ANY(x IN [1,0] WHERE 2/x>0) AS a,
				ALL(x IN [1,0] WHERE 2/x<0) AS b,
				NONE(x IN [1,0] WHERE 2/x>0) AS c,
				SINGLE(x IN [1,1,0] WHERE 2/x>0) AS d`)[0].Values
			if !qs[0].GetBoolValue() || qs[1].GetBoolValue() || qs[2].GetBoolValue() || qs[3].GetBoolValue() {
				t.Fatal(qs)
			}

			vals := run(projection + `DISTINCT(FLATTEN([[3,1],[NULL,3,[2,1]],NULL,4,[]])) AS d,
				MAP(x IN FILTER(v IN [1,2,NULL,4] WHERE v>n.rank) | x*2) AS m,
				REDUCE(acc=1, x IN [2,3,4] | acc*x) AS product,
				REDUCE(acc=7, x IN [] | acc+x) AS unchanged,
				LIST_DISTINCT([{v:1},{v:1},{v:2}]) AS objects,
				MAP(x IN NULL | x) AS missing,
				REDUCE(a=0,x IN NULL | a+x) AS missingSum,
				MAP(x IN [1,2] | REDUCE(a=x, y IN [2,3] | a*y)) AS nested`)[0].Values
			distinct := vals[0].GetList().GetValues()
			mapped := vals[1].GetList().GetValues()
			nested := vals[7].GetList().GetValues()
			if len(distinct) != 5 || distinct[0].GetInteger() != 3 || distinct[1].GetInteger() != 1 || !distinct[2].GetNull() || distinct[3].GetInteger() != 2 || distinct[4].GetInteger() != 4 ||
				len(mapped) != 2 || mapped[0].GetInteger() != 4 || mapped[1].GetInteger() != 8 || vals[2].GetInteger() != 24 || vals[3].GetInteger() != 7 ||
				len(vals[4].GetList().GetValues()) != 2 || !vals[5].GetNull() || !vals[6].GetNull() || len(nested) != 2 || nested[0].GetInteger() != 6 || nested[1].GetInteger() != 12 {
				t.Fatal(vals)
			}

			rows := scalarQuery(t, client, `FROM FRAGMENT AS f
				WHERE ALL(id IN $ids WHERE id IN MEMBERS(f))
				RETURN f._id, LENGTH(MAP(v IN MEMBERS(f) | v)) AS total`, map[string]*pb.QueryParameter{
				"ids": {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: []string{"node-1:1", "node-2:1", "node-2:1"}}}},
			})
			if len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != "fragment-1:1" || rows[0].Values[1].GetInteger() != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM FRAGMENT AS f
				UNWIND FILTER(v IN SUBGRAPH(f) WHERE TYPEOF(v)='NODE') AS n
				RETURN f._id, n._id`)
			if len(rows) != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n UNWIND FLATTEN([[],[[n]]]) AS item RETURN item._id`)
			if len(rows) != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n WITH COLLECT(n) AS nodes
				WHERE SINGLE(v IN nodes WHERE EXISTS { MATCH (v)-[r]->(x) WHERE x.rank = v.rank+1 })
				UNWIND MAP(m IN nodes | {value:m.rank}) AS obj
				RETURN obj.value AS num ORDER BY num`)
			if len(rows) != 3 || rows[2].Values[0].GetInteger() != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n WHERE ANY(x IN [n.rank] WHERE ALL(y IN [1,2] WHERE x>y))
				RETURN n.rank`)
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n WITH COLLECT(n) AS nodes
			WITH FILTER(v IN nodes WHERE v.rank>1) AS selected
			CALL { FROM NODE AS m WHERE ANY(v IN selected WHERE v.rank=m.rank) RETURN m.rank AS r }
			RETURN r ORDER BY r`)
			if len(rows) != 2 || rows[0].Values[0].GetInteger() != 2 || rows[1].Values[0].GetInteger() != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n RETURN COLLECT(n) AS nodes
			HAVING ANY(v IN nodes WHERE v.rank=3)`)
			if len(rows) != 1 || len(rows[0].Values[0].GetList().GetValues()) != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n RETURN MAP(v IN COLLECT { FROM NODE AS m WHERE m.rank<n.rank RETURN m ORDER BY m._id } | v.rank) AS prev ORDER BY n._id`)
			if len(rows) != 3 || len(rows[0].Values[0].GetList().GetValues()) != 0 || len(rows[2].Values[0].GetList().GetValues()) != 2 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n RETURN COUNT(*) AS num
			HAVING REDUCE(a=MAX(n.rank), x IN [1,2] | a+x)=6`)
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 3 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS n
				WITH DISTINCT(FLATTEN([[3, 1], [NULL, 3, [2]]])) AS items
				WITH MAP(x IN FILTER(v IN items WHERE v > 1) | x * 2) AS doubled
				RETURN doubled, REDUCE(acc = 0, x IN doubled | acc + x) AS total
				LIMIT 1`)
			if len(rows) != 1 || rows[0].Values[1].GetInteger() != 10 {
				t.Fatal(rows)
			}
			rows = run(`FROM FRAGMENT AS f
				WHERE SINGLE(v IN COLLECT {
				    FROM NODE AS n WHERE n._id IN MEMBERS(f) RETURN n
				} WHERE COALESCE(v.role, '') = 'primary')
				RETURN f._id`)
			if len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != "fragment-1:1" {
				t.Fatal(rows)
			}
			for _, text := range []string{
				projection + "MAP(v IN [0] | 1/v) AS failed",
				projection + "REDUCE(a=0, v IN [1,'oops'] | v) AS mixed",
				projection + "FLATTEN(n.rank) AS not_list",
				projection + "ANY(v IN [] WHERE v=0) AS ok, v AS leaked",
			} {
				res, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
				if status.Code(err) != codes.InvalidArgument || res != nil {
					t.Errorf("%s: %v, %v", text, res, err)
				}
			}
		})
	}
}

func TestQueryLambdaBudget(t *testing.T) {
	db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "keys", MachineID: 1}, Query: config.QueryLimits{WorkBudget: 50, SortMaxBytes: 2048}})
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, client, "WRITE { CREATE NODE AS a; }", nil)
	for _, text := range []string{
		"FROM NODE AS n RETURN ALL(x IN [1,2,3,4,5] WHERE ALL(y IN [1,2,3,4,5] WHERE x+y>0)) AS result",
		"FROM NODE AS n RETURN MAP(x IN [1,2,3,4,5,6,7,8,9,10] | x) AS result",
	} {
		res, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
		if status.Code(err) != codes.ResourceExhausted || res != nil {
			t.Errorf("%s: %v, %v", text, res, err)
		}
	}
}

func TestQueryLambdaWrite(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			rows := scalarQuery(t, client, `WRITE {
				CREATE NODE AS n SET total=REDUCE(acc=0,x IN [2,3] | acc+x);
				CREATE NODE AS m SET saved=SCALAR { FROM NODE AS a WHERE a._id=n._id RETURN a.total };
				UPDATE n SET total=n.total+1;
				UPDATE m SET current=(FROM NODE AS a WHERE a._id=n._id RETURN a.total),
					ok=ALL(x IN [m.saved,m.current] WHERE x>=5);
				RETURN m.saved,m.current,m.ok
			}`, nil)
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 5 || rows[0].Values[1].GetInteger() != 6 || !rows[0].Values[2].GetBoolValue() {
				t.Fatal(rows)
			}
			for _, expr := range []string{
				"SCALAR { FROM NODE AS a RETURN a._id }",
				"REDUCE(acc=10,x IN [2,0] | acc/x)",
				"SCALAR { FROM NODE AS a RETURN {xs:[1,2]}.xs AS value LIMIT 1 }",
				"MAP(x IN [1,2] | x+1)",
				"COLLECT { FROM NODE AS a RETURN a._id }",
			} {
				req := &pb.QueryRequest{Text: "WRITE { LET n = NODE('node-1:1'); UPDATE n SET total=100, invalid=" + expr + "; }"}
				res, err := client.Query(context.Background(), req)
				if status.Code(err) != codes.InvalidArgument || res != nil {
					t.Errorf("%s: %v, %v", expr, res, err)
				}
				rows = scalarQuery(t, client, "FROM NODE('node-1:1') AS n RETURN n.total", nil)
				if len(rows) != 1 || rows[0].Values[0].GetInteger() != 6 {
					t.Fatal("failed changes were committed", rows)
				}
			}
		})
	}
}
