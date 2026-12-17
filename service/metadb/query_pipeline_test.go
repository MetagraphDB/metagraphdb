package metadb

import (
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
	"testing"
)

func TestQueryPipeline(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(q string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, q, nil) }
			run(`WRITE {
 CREATE NODE AS a SET title='A';
 CREATE NODE AS b SET title='B';
 CREATE NODE AS x SET category='X';
 CREATE NODE AS y SET category='Y';
 CREATE EDGE FROM a TO x AS e1 SET weight=11;
 CREATE EDGE FROM a TO x AS e2 SET weight=12;
 CREATE EDGE FROM b TO x AS e3 SET weight=10;
 CREATE EDGE FROM b TO y AS e4 SET weight=15;
 CREATE FRAGMENT FOR a AS f;
 ADD a TO f; ADD b TO f; ADD e1 TO f;
 }`)
			rows := run(`FROM FRAGMENT('fragment-1:1') AS f
 MATCH MEMBER NODE n IN FRAGMENT f
 MATCH (n)-[e]->(m)
 WHERE e.weight > 10
 RETURN m.category AS category, COUNT(*) AS total
 GROUP BY m.category
 ORDER BY total DESC, category ASC LIMIT 10`)
			if len(rows) != 2 || rows[0].Values[0].GetStringValue() != "X" || rows[0].Values[1].GetInteger() != 2 || rows[1].Values[0].GetStringValue() != "Y" || rows[1].Values[1].GetInteger() != 1 {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS a OPTIONAL MATCH (a)-[e]->(b) WHERE e.weight > 11
 WITH a AS src, b.category AS label WHERE src.title IS NOT NULL OR label IS NULL
 RETURN src._id,label ORDER BY src._id`)
			if len(rows) != 4 || rows[0].Values[1].GetStringValue() != "X" || !rows[2].Values[1].GetNull() {
				t.Fatal(rows)
			}
			rows = run(`FROM NODE AS a WHERE a.title = 'A' CALL { FROM EDGE AS e RETURN COUNT(*) AS edges } RETURN a.title,edges`)
			if len(rows) != 1 || rows[0].Values[1].GetInteger() != 4 {
				t.Fatal(rows)
			}
			for op, want := range map[string]int{"UNION": 3, "UNION ALL": 5, "EXCEPT": 1, "INTERSECT": 1} {
				rows = run("FROM NODE('node-1:1') AS a UNWIND [1,1,2] AS v RETURN v " + op + " FROM NODE('node-1:1') AS a UNWIND [2,3] AS v RETURN v")
				if len(rows) != want {
					t.Fatal(op, rows)
				}
			}
			rows = run(`FROM NODE AS a WHERE a.title='A' RETURN [a, {title:a.title, nums:[1,2]}, NULL] AS items`)
			items := rows[0].Values[0].GetList().GetValues()
			if len(items) != 3 || items[0].GetNode().GetId() != "node-1:1" || len(items[1].GetProperties().Values["nums"].GetList().Values) != 2 || !items[2].GetNull() {
				t.Fatal(rows)
			}
			v := &pb.QueryInputValue{Value: &pb.QueryInputValue_StringValue{StringValue: "B"}}
			rows = scalarQuery(t, client, `FROM NODE AS a WHERE a.title IN $titles RETURN $record AS props`, map[string]*pb.QueryParameter{
				"titles": {Value: &pb.QueryParameter_List{List: &pb.QueryInputRow{Values: []*pb.QueryInputValue{v}}}},
				"record": {Value: &pb.QueryParameter_MapValue{MapValue: &pb.QueryInputMap{Values: map[string]*pb.QueryInputValue{"key": v}}}},
			})
			if len(rows) != 1 || rows[0].Values[0].GetProperties().Values["key"].GetStringValue() != "B" {
				t.Fatal(rows)
			}
		})
	}
}
