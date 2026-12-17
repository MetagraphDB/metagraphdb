package queryexec

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/query"
)

func TestTypesSnapshotAndMixedRead(t *testing.T) {
	db, _ := queryFixture(t, "keys")
	ctx := context.Background()
	compile := func(text string) *query.Plan {
		t.Helper()
		var in query.Inputs
		if err := ResolveCatalog(ctx, db, &in); err != nil {
			t.Fatal(err)
		}
		p, err := query.CompileRequest(text, in)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return p
	}
	run := func(text string) [][]Cell {
		t.Helper()
		res, err := ExecutePlan(ctx, db, compile(text))
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return res.Rows
	}

	const names = "FROM NODE AS n RETURN TYPES(n)"
	if rows := run(names); len(rows) != 3 || rows[0][0].Type != query.TYPE_LIST || rows[0][0].Null || len(rows[0][0].List) != 0 {
		t.Fatalf("no registered types: %+v", rows)
	}
	stale := []*query.Plan{compile(names), compile("WRITE { CREATE NODE AS n; RETURN TYPES(n) }")}
	for _, text := range []string{
		"CREATE TYPE Order ON NODE AS n WHERE n._id = 'node-1:1' (total int)",
		"CREATE TYPE Ship ON EDGE AS e (days int)",
	} {
		cmd, err := query.ParseCatalog(text, db.Config.Query)
		if err != nil {
			t.Fatal(err)
		}
		if err := ExecuteCatalog(ctx, db, cmd, func(Result) error { return nil }); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	for _, plan := range stale {
		if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, ErrCatalogChanged) {
			t.Fatalf("plan resolved against empty catalog: %v", err)
		}
	}

	rows := run("FROM METAGRAPH AS m WHERE m IS TYPE Order OR m IS TYPE Ship RETURN m._id, TYPES(m) ORDER BY m._id")
	seen := map[string]string{}
	for _, row := range rows {
		if len(row[1].List) != 1 {
			t.Fatalf("bad type list: %+v", row[1])
		}
		seen[row[0].GraphID.Text()] = row[1].List[0].String
	}
	if len(rows) != 2 || seen["node-1:1"] != "ORDER" || seen["edge-1:1"] != "SHIP" {
		t.Fatalf("mixed stream: %v", seen)
	}
	rows = run("FROM TYPE(Order) AS n MATCH (n)-->(b) RETURN b._id, TYPES(b)")
	if len(rows) != 1 || rows[0][0].GraphID.Text() != "node-2:1" || len(rows[0][1].List) != 0 {
		t.Fatalf("typed anchor: %+v", rows)
	}
	rows = run("FROM TYPE(Order) AS n RETURN TYPES(NODE('node-9999:1'))")
	if len(rows) != 1 || !rows[0][0].Null {
		t.Fatalf("missing node: %+v", rows)
	}
	if rows = run("FROM NODE AS n WHERE NODE('node-9999:1') IS NOT TYPE Order RETURN n._id"); len(rows) != 0 {
		t.Fatalf("missing node matched a negated predicate: %+v", rows)
	}
}
