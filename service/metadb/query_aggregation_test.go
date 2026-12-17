package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/service/metadb/pb"
)

func TestReadAggregatesAndDistinct(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	service := &MetaDBService{Mdb: db}
	run := func(q string) []*pb.QueryRow {
		t.Helper()
		res, err := service.Query(context.Background(), &pb.QueryRequest{Text: q})
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return res.GetRows().GetRows()
	}
	run(`WRITE {
 CREATE NODE AS a SET kind='X', qty=2, price=decimal('12.05');
 CREATE NODE AS b SET kind='X', qty=4, price=decimal('0.25');
 CREATE NODE AS c SET kind='Y', qty=NULL;
 CREATE NODE AS d;
 CREATE EDGE FROM c TO a AS ca SET amount=5;
 CREATE EDGE FROM c TO a AS parallel SET amount=6;
 CREATE EDGE FROM d TO b AS db SET amount=8;
 CREATE FRAGMENT FOR a AS f; ADD a TO f; ADD b TO f; ADD c TO f; ADD ca TO f;
 }`)
	rows := run("FROM NODE AS n RETURN n.kind AS k, COUNT(*) AS total, COUNT(n.qty) AS present, SUM(n.qty) AS quantity, AVG(n.qty) AS mean, MIN(n.qty) AS lo, MAX(n.qty) AS hi, SUM(n.price) AS price, AVG(n.price) AS average_price GROUP BY n.kind HAVING total > 1")
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	v := rows[0].Values
	if v[0].GetStringValue() != "X" || v[1].GetInteger() != 2 || v[2].GetInteger() != 2 || v[3].GetInteger() != 6 || v[4].GetFloatValue() != 3 || v[5].GetInteger() != 2 || v[6].GetInteger() != 4 || v[7].GetDecimalValue() != "12.3" || v[8].GetDecimalValue() != "6.15" {
		t.Fatal(v)
	}
	rows = run("FROM NODE AS n RETURN n.kind AS k GROUP BY k HAVING COUNT(*) = 1 ORDER BY k")
	if len(rows) != 2 || rows[0].Values[0].GetStringValue() != "Y" || !rows[1].Values[0].GetNull() {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN DISTINCT n.kind AS k ORDER BY k LIMIT 1 OFFSET 1")
	if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "Y" {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n WHERE FALSE RETURN COUNT(*) AS total, COUNT(n.qty) AS present, SUM(n.qty) AS quantity, AVG(n.qty) AS mean, MIN(n.qty) AS lo, MAX(n.qty) AS hi")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 0 || rows[0].Values[1].GetInteger() != 0 {
		t.Fatal(rows)
	}
	for _, c := range rows[0].Values[2:] {
		if !c.GetNull() {
			t.Fatal(rows)
		}
	}
	if rows := run("FROM NODE AS n WHERE FALSE RETURN n.kind, COUNT(*) AS total GROUP BY n.kind"); len(rows) != 0 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n MATCH (n)-[e]->(m) RETURN m.kind AS k, COUNT(*) AS total, COUNT(DISTINCT m) AS targets, SUM(e.amount) AS total_amount, COLLECT(DISTINCT e.amount) AS amounts GROUP BY k ORDER BY total DESC")
	if len(rows) != 1 || rows[0].Values[1].GetInteger() != 3 || rows[0].Values[2].GetInteger() != 2 || rows[0].Values[3].GetInteger() != 19 || len(rows[0].Values[4].GetList().GetValues()) != 3 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n MATCH (n)-[e]->(m) RETURN DISTINCT n._id,m._id ORDER BY n._id")
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN COUNT { MATCH (n)-[e]->(m) WHERE e.amount > 5 } AS high ORDER BY n._id")
	if len(rows) != 4 || rows[2].Values[0].GetInteger() != 1 || rows[3].Values[0].GetInteger() != 1 {
		t.Fatal(rows)
	}
	rows = run("FROM FRAGMENT('fragment-1:1') AS f RETURN COUNT { MATCH MEMBER m IN FRAGMENT f WHERE m.kind = 'X' } AS high")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 2 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN DISTINCT n.kind AS k, n.qty AS q ORDER BY q DESC")
	if len(rows) != 4 || rows[0].Values[1].GetInteger() != 4 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN n.kind AS k, COUNT(*) AS total GROUP BY k ORDER BY COUNT(*) DESC, k LIMIT 1 OFFSET 1")
	if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "Y" {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN COUNT(*) AS total GROUP BY n.kind HAVING n.kind='X'")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 2 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n WITH n.kind AS k, COUNT(*) AS total GROUP BY k HAVING total > 1 RETURN k,total")
	if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "X" || rows[0].Values[1].GetInteger() != 2 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n WITH DISTINCT n.kind AS k WHERE k IS NOT NULL RETURN COUNT(*) AS total")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 2 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n WITH COLLECT(n) AS items UNWIND items AS x MATCH (x)-->(y) RETURN COUNT(*) AS total")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 3 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n WITH n ORDER BY n._id DESC LIMIT 1 MATCH (n)-->(m) RETURN m.qty")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 4 {
		t.Fatal(rows)
	}
	rows = run("FROM FRAGMENT('fragment-1:1') AS f MATCH OCCURRENCE v IN HIERARCHY OF f WITH DEPTH AS d WITH MAX(d) AS deepest RETURN deepest")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 1 {
		t.Fatal(rows)
	}
	for _, order := range []string{"", " ORDER BY n._id"} {
		rows = run("FROM NODE AS n IN FRAGMENT('fragment-1:1') { MATCH (n)-->(m) } RETURN COUNT { MATCH (n)-->(other) } AS outgoing" + order)
		if len(rows) != 1 || rows[0].Values[0].GetInteger() != 1 {
			t.Fatal(rows)
		}
	}
	rows = run("FROM NODE AS n MATCH WALK (n)-->{0,1}(m) RETURN DISTINCT n.kind AS category ORDER BY category")
	if len(rows) != 3 || !rows[2].Values[0].GetNull() {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n MATCH p = ACYCLIC (n)-->{1}(m) RETURN DISTINCT p")
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS n RETURN COUNT { MATCH FRAGMENT f CONTAINING n DIRECTLY } AS containers ORDER BY n._id")
	if len(rows) != 4 || rows[0].Values[0].GetInteger() != 1 || rows[3].Values[0].GetInteger() != 0 {
		t.Fatal(rows)
	}
	for _, q := range []string{
		"FROM NODE AS n RETURN SUM(9223372036854775807) AS too_large",
		"FROM NODE AS n RETURN AVG(n.kind) AS invalid",
	} {
		if res, err := service.Query(context.Background(), &pb.QueryRequest{Text: q}); res != nil || status.Code(err) != codes.InvalidArgument {
			t.Errorf("invalid type or overflow %s: %v, %v", q, res, err)
		}
	}
	rows = run("FROM NODE('node-1:1') AS a UNWIND [9223372036854775807, -9223372036854775808] AS n RETURN AVG(n) AS mean")
	if len(rows) != 1 || rows[0].Values[0].GetFloatValue() != -0.5 {
		t.Fatal(rows)
	}
	rows = run("FROM NODE AS a RETURN AVG(float('1e308')) AS mean")
	if len(rows) != 1 || rows[0].Values[0].GetFloatValue() != 1e308 {
		t.Fatal(rows)
	}
	db.Config.Query.SortMaxBytes = 32
	for _, q := range []string{
		"FROM NODE AS n RETURN DISTINCT n.kind",
		"FROM NODE AS n MATCH (n)-->(m) RETURN DISTINCT m._id",
		"FROM NODE AS n RETURN COUNT(*) AS total GROUP BY n.kind",
		"FROM NODE AS n RETURN COUNT(DISTINCT n._id) AS total",
		"FROM NODE AS n RETURN COLLECT(n._id) AS ids",
	} {
		if res, err := service.Query(context.Background(), &pb.QueryRequest{Text: q}); res != nil || status.Code(err) != codes.ResourceExhausted {
			t.Errorf("memory bound %s: %v, %v", q, res, err)
		}
	}
}
