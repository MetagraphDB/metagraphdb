package metadb

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQuerySubqueries(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(q string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, q, nil) }
			run(`WRITE {
 CREATE NODE AS a SET kind='API',score=1;
 CREATE NODE AS b SET kind='DB',score=2;
 CREATE NODE AS c SET kind='APP',score=3;
 CREATE EDGE FROM a TO b AS e;
 CREATE FRAGMENT FOR a AS f;
 CREATE FRAGMENT FOR b AS g;
 CREATE FRAGMENT FOR c AS h;
 ADD a TO f; ADD b TO f; ADD e TO f; ADD b TO g;
 }`)
			const source = "FROM FRAGMENT AS f "
			const suffix = " RETURN f._id ORDER BY f._id"
			for _, test := range []struct {
				q   string
				ids []string
			}{
				{"WHERE EXISTS { FROM MEMBERS(f) AS m WHERE m.kind='DB' RETURN m._id, m.kind }", []string{"fragment-1:1", "fragment-2:1"}},
				{"WHERE NOT EXISTS { FROM MEMBERS(f) AS m RETURN m LIMIT 1 }", []string{"fragment-3:1"}},
				{"WHERE (FROM MEMBERS(f) AS m RETURN COUNT(*) AS total) > 1", []string{"fragment-1:1"}},
				{"WHERE SCALAR { FROM MEMBERS(f) AS m RETURN COUNT(*) AS n } = 0", []string{"fragment-3:1"}},
				{"WHERE f._owner IN (FROM MEMBERS(f) AS m RETURN m._id)", []string{"fragment-1:1", "fragment-2:1"}},
				{"WHERE f._owner NOT IN (FROM MEMBERS(f) AS m RETURN m._id)", []string{"fragment-3:1"}},
				{"WHERE f CONTAINS ALL COLLECT { FROM NODE AS n WHERE n.score<=2 RETURN n._id }", []string{"fragment-1:1"}},
				{"WHERE ANY(id IN MEMBERS(f) WHERE EXISTS { FROM NODE AS n WHERE n._id=id AND n.kind='API' RETURN n })", []string{"fragment-1:1"}},
				{"WHERE EXISTS { IN FRAGMENT f { MATCH (a {kind:'API'})-[e]->(b {kind:'DB'}) } }", []string{"fragment-1:1"}},
				{"WHERE f CONTAINS PATTERN { (a)-[e]->(b) WHERE b._id IN (FROM NODE AS n WHERE n.kind='DB' RETURN n._id) }", []string{"fragment-1:1"}},
				{"CALL { FROM NODE AS n WHERE n._id=f._owner RETURN n.kind AS label } WHERE label='DB'", []string{"fragment-2:1"}},
				{"CALL { FROM NODE AS n CALL { FROM MEMBERS(f) AS m WHERE m._id=n._id RETURN m._id AS id } RETURN id } WHERE id=f._owner", []string{"fragment-1:1", "fragment-2:1"}},
				{"CALL { FROM NODE AS n WHERE false RETURN n._id AS id UNION FROM MEMBERS(f) AS m RETURN m._id AS id } WHERE id=f._owner", []string{"fragment-1:1", "fragment-2:1"}},
				{"CALL { FROM MEMBERS(f) AS m WITH COUNT(*) AS n WHERE n>0 RETURN n } WHERE n=1", []string{"fragment-2:1"}},
				{"WHERE f._owner NOT IN (FROM NODE AS x RETURN NULL AS missing)", nil},
			} {
				var got []string
				for _, r := range run(source + test.q + suffix) {
					got = append(got, r.Values[0].GetGraphIdText())
				}
				if !slices.Equal(got, test.ids) {
					t.Errorf("%s got %v, want %v", test.q, got, test.ids)
				}
			}
			rows := run(source + `RETURN f._id,
 (FROM MEMBERS(f) AS m WHERE m.kind='API' RETURN m.score) + 1 AS score,
 COLLECT { FROM MEMBERS(f) AS m WHERE m.score IS NOT NULL RETURN m.score ORDER BY m.score DESC } AS scores
 ORDER BY f._id`)
			if len(rows) != 3 || rows[0].Values[1].GetInteger() != 2 || !rows[1].Values[1].GetNull() || rows[0].Values[2].GetList().Values[0].GetInteger() != 2 || len(rows[2].Values[2].GetList().Values) != 0 {
				t.Fatal(rows)
			}
			rows = run(source + `WITH f, COLLECT { FROM MEMBERS(f) AS m WHERE m.kind IS NOT NULL RETURN m } AS items
 UNWIND items AS x RETURN x.kind ORDER BY x.kind`)
			if len(rows) != 3 || rows[0].Values[0].GetStringValue() != "API" {
				t.Fatal(rows)
			}
			ids := map[string]*pb.QueryParameter{"ids": {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: []string{"node-1:1", "node-2:1"}}}}}
			for _, q := range []string{
				"WHERE COUNT { MATCH MEMBER m IN FRAGMENT f WHERE m._id IN $ids } = LENGTH($ids)",
				"WHERE ALL(id IN $ids WHERE id IN MEMBERS(f))",
				"WHERE f CONTAINS ALL $ids",
			} {
				rows = scalarQuery(t, client, source+q+suffix, ids)
				if len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != "fragment-1:1" {
					t.Fatal(q, rows)
				}
			}
			for _, q := range []string{
				"RETURN (FROM NODE AS n RETURN n.kind) AS bad",
				"WHERE f._id IN (FROM NODE AS n RETURN n._id,n.kind) RETURN f",
				"RETURN COLLECT { FROM NODE AS n RETURN n._id,n.kind } AS bad",
				"RETURN SCALAR { WRITE { CREATE NODE AS n; } } AS bad",
				"CALL { FROM MEMBERS(f) AS m RETURN m._id AS f } RETURN f",
				"WHERE EXISTS { FROM MEMBERS(f) AS m RETURN m } RETURN m",
			} {
				res, err := client.Query(context.Background(), &pb.QueryRequest{Text: source + q})
				if status.Code(err) != codes.InvalidArgument || res != nil {
					t.Errorf("%s: %v, %v", q, res, err)
				}
			}
		})
	}
}

func TestSubqueryIsolation(t *testing.T) {
	db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "keys", MachineID: 1}})
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
	run("WRITE { CREATE NODE AS a SET score=1; CREATE NODE AS b SET score=1; CREATE NODE AS c SET score=2; }")
	for _, q := range []string{
		"FROM NODE AS n RETURN DISTINCT(n.score) AS s ORDER BY s",
		"FROM NODE AS n RETURN DISTINCT (n.score) AS s ORDER BY s",
	} {
		rows := run(q)
		if len(rows) != 2 || rows[0].Values[0].GetInteger() != 1 || rows[1].Values[0].GetInteger() != 2 {
			t.Fatal(q, rows)
		}
	}
	rows := run("FROM NODE AS n RETURN DISTINCT([n.score,n.score]) AS scores")
	if len(rows) != 3 || len(rows[0].Values[0].GetList().Values) != 1 {
		t.Fatal(rows)
	}
	rows = run(`FROM NODE AS n
 CALL { FROM NODE AS n WHERE n.score=2 RETURN n.score AS innerScore }
 RETURN n.score AS outerScore,innerScore ORDER BY outerScore`)
	if len(rows) != 3 || rows[0].Values[0].GetInteger() != 1 || rows[0].Values[1].GetInteger() != 2 {
		t.Fatal(rows)
	}
	rows = run(`FROM NODE AS n
 RETURN n.score AS s, COUNT(*) AS cnt GROUP BY n.score
 HAVING EXISTS { FROM NODE AS m WHERE m.score=cnt AND m.score<>s RETURN NULL AS dummy }
 ORDER BY s`)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	rows = run(`FROM NODE AS n WHERE n.score=2
 RETURN EXISTS { FROM NODE AS m RETURN NULL AS missing } AS found,
 COLLECT { FROM NODE AS m WHERE m.score=n.score RETURN NULL AS missing } AS result,
 SCALAR { FROM NODE AS x WHERE x.score=10 RETURN x.score } AS absent`)
	if len(rows) != 1 || !rows[0].Values[0].GetBoolValue() || len(rows[0].Values[1].GetList().Values) != 1 || !rows[0].Values[1].GetList().Values[0].GetNull() || !rows[0].Values[2].GetNull() {
		t.Fatal(rows)
	}
	db.Config.Query.WorkBudget = 10
	for _, q := range []string{
		"FROM NODE AS a CALL { FROM NODE AS b WHERE b.score=a.score RETURN b._id AS id } RETURN id",
		"FROM NODE AS a RETURN COLLECT { FROM NODE AS b WHERE b.score=a.score RETURN b._id } AS ids",
	} {
		res, err := client.Query(context.Background(), &pb.QueryRequest{Text: q})
		if res != nil || status.Code(err) != codes.ResourceExhausted {
			t.Fatalf("work budget: %v %v", res, err)
		}
	}
	db.Config.Query.WorkBudget = 0
	db.Config.Query.SortMaxBytes = 1
	res, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS a RETURN COLLECT { FROM NODE AS b RETURN b._id } AS ids"})
	if res != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("memory budget: %v %v", res, err)
	}
}
