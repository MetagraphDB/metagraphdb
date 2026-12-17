package metadb

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestQueryPredicateOperators(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	params := map[string]*pb.QueryParameter{
		"pattern": {Value: &pb.QueryParameter_StringValue{StringValue: "^Ёж[.]%_.$"}},
		"ids":     {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: []string{"node-2:1", "node-3:1"}}}},
	}
	scalarQuery(t, client, "WRITE { CREATE NODE AS a SET k=1, title='Ёж.%_я', code=NULL; CREATE NODE AS b SET k=2, title='ёж.123', code=5; CREATE NODE AS c SET k=3, title=10; CREATE EDGE FROM a TO b AS e; CREATE FRAGMENT FOR c AS f; ADD a TO f; ADD b TO f; ADD e TO f; }", nil)
	for _, tc := range []struct{ condition, want string }{
		{"n.k BETWEEN 1 AND 2 AND n.k > 1", "2"},
		{"n.k NOT BETWEEN 2 AND 3 OR n.k = 3", "13"},
		{"n.k BETWEEN 3 AND 1", ""},
		{"n.k NOT BETWEEN 3 AND NULL", "12"},
		{"n.title BETWEEN 'Ё' AND 'Я'", "1"},
		{"n.k IN (NULL, 1, 2)", "12"},
		{"n.k NOT IN (NULL, 1, 2)", ""},
		{"n.k IN [1,3]", "13"},
		{"n.k NOT IN []", "123"},
		{"n._id IN ['node-1:1', 'node-3:1']", "13"},
		{"n.k NOT IN (3, n.k + 1)", "12"},
		{"(n.k + 1) * 2 IN (4, 8)", "13"},
		{"(n.k + 1) BETWEEN 2 AND 3", "12"},
		{"n._id IN ('node-1:1', 'node-3:1')", "13"},
		{"n._id IN $ids", "23"},
		{"n.code IS NULL", "13"},
		{"n.code IS MISSING", "3"},
		{"n.code IS NOT MISSING AND n.code IS NULL", "1"},
		{"HAS_PROPERTY(n.code)", "12"},
		{"NOT HAS_PROPERTY(n, 'code')", "3"},
		{"n.title REGEX $pattern", "1"},
		{"n.title NOT REGEX 'Ё'", "2"},
		{"n.title LIKE 'Ё_.\\\\%\\\\__'", "1"},
		{"n.title LIKE 'ёж.%'", "2"},
		{"n.title NOT LIKE 'ёж.%'", "1"},
		{"n.title CONTAINS '.' AND n.title STARTS WITH 'Ёж'", "1"},
		{"n.title ENDS WITH '123'", "2"},
		{"n.title NOT ENDS WITH '123'", "1"},
		{"n.title LIKE NULL", ""},
		{"(n.k = 2 OR n.code IS MISSING) AND (n.k) > 1", "23"},
	} {
		t.Run(tc.condition, func(t *testing.T) {
			rows := scalarQuery(t, client, "FROM NODE AS n WHERE "+tc.condition+" RETURN n.k ORDER BY n.k", params)
			var got string
			for _, row := range rows {
				got += string(rune('0' + row.Values[0].GetInteger()))
			}
			if got != tc.want {
				t.Fatalf("keys %q, want %q", got, tc.want)
			}
		})
	}
	for _, text := range []string{
		"FROM NODE('node-1:1') AS n WHERE (TRUE) IN FRAGMENT('fragment-1:1') { MATCH (n)-->(m) WHERE HAS_PROPERTY(m.code) } RETURN m.k",
		"FROM FRAGMENT('fragment-1:1') AS f MATCH MEMBER m IN FRAGMENT f WHERE HAS_PROPERTY(m.code) AND m.code IS NULL RETURN m.k",
		"FROM NODE AS n WHERE EXISTS { MATCH (n)-->(m) WHERE m.k IN (2,3) } RETURN n.k",
	} {
		if rows := scalarQuery(t, client, text, nil); len(rows) != 1 {
			t.Fatalf("%s: %v", text, rows)
		}
	}
	for _, bad := range []string{
		"n.k IN ()", "n.k IN (1,)", "n.k BETWEEN 1 OR 2", "n.k BETWEEN 1 AND", "n.k IN 42",
		"n._id IN ('bad')", "1 IN ('a')", "n._id IS MISSING", "HAS_PROPERTY(n._id)", "HAS_PROPERTY(n)",
		"n.title LIKE 4", "n.title REGEX '['", "n.title LIKE 'x\\\\'", "n.title STARTS 'a'", "n.title NOT 'LIKE' 'x'",
	} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n WHERE " + bad + " RETURN n.k"})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("expected invalid argument for %s, got %v", bad, err)
		}
	}
	explain, err := client.Query(context.Background(), &pb.QueryRequest{Text: "EXPLAIN FROM NODE AS n WHERE n.k BETWEEN 1 AND 2 RETURN n._id"})
	if err != nil || !strings.Contains(explain.GetExplanation().GetPhysical(), "ScanAttributes") {
		t.Fatalf("range plan %v, %v", explain, err)
	}
}

func TestPredicateSlotsAcrossStages(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	for _, tc := range []struct {
		text string
		want int64
	}{
		{"WRITE { CREATE NODE AS a; CREATE NODE AS b SET x=3; CREATE FRAGMENT FOR a AS f; ADD b TO f; UPDATE a SET x=CASE WHEN EXISTS { MATCH MEMBER m IN FRAGMENT f WHERE m.x=b.x } THEN 1 ELSE 0 END; RETURN a.x }", 1},
		{"FROM FRAGMENT('fragment-1:1') AS f MATCH OCCURRENCE o IN HIERARCHY OF f WITH DEPTH AS d WITH d AS v LIMIT 1 RETURN v", 1},
		{"FROM NODE('node-1:1') AS n OPTIONAL MATCH (n)-->(m) WITH m WHERE NOT EXISTS { MATCH (m)-->(v) } RETURN COUNT(*) AS total", 1},
	} {
		rows := scalarQuery(t, client, tc.text, nil)
		if len(rows) != 1 || rows[0].Values[0].GetInteger() != tc.want {
			t.Fatalf("%s: got %v", tc.text, rows)
		}
	}
	for _, bad := range []string{"EXISTS { MATCH (n)-->(v) }", "COUNT { MATCH (n)-->(v) } > 0"} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n RETURN COUNT(*) AS total HAVING " + bad})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}
