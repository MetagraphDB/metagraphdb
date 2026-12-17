package queryexec

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	"metagraph-db/lib/query"
)

func TestExplicitTypeMetadataLifetime(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db := openQueryModelDatabase(t, layout)
			var in query.Inputs
			ddl := func(text string) {
				t.Helper()
				cmd, err := query.ParseCatalog(text, in.Limits)
				if err != nil {
					t.Fatal(err)
				}
				if err = ExecuteCatalog(ctx, db, cmd, func(Result) error { return nil }); err != nil {
					t.Fatal(err)
				}
				if err = ResolveCatalog(ctx, db, &in); err != nil {
					t.Fatal(err)
				}
			}
			compile := func(text string) *query.Plan {
				t.Helper()
				p, err := query.CompileRequest(text, in)
				if err != nil {
					t.Fatalf("%s: %v", text, err)
				}
				return p
			}
			run := func(text string) {
				t.Helper()
				if _, err := ExecutePlan(ctx, db, compile(text)); err != nil {
					t.Fatalf("%s: %v", text, err)
				}
			}
			node := fixtureID(graphid.ENTITY_TYPE_NODE, 1)
			edge := fixtureID(graphid.ENTITY_TYPE_EDGE, 1)
			check := func(id graphid.GraphID, count int) {
				t.Helper()
				v, err := db.Metastore.Retrieve(metastore.EntityTypesKey(id))
				b, ok := v.([]byte)
				if err != nil || count == 0 && v != nil || count > 0 && (!ok || len(b) != 8*count) {
					t.Fatalf("%s: expected %d assignments, got %v, %v", id.Text(), count, v, err)
				}
			}
			const def = "CREATE TYPE Order ON NODE EXPLICIT (x int)"
			ddl(def)
			ddl("CREATE TYPE Other ON NODE EXPLICIT (x int)")
			ddl("CREATE TYPE Related ON EDGE EXPLICIT (x int)")
			run("WRITE { CREATE NODE OF TYPE Order, Other AS a; CREATE NODE AS b; CREATE EDGE OF TYPE Related FROM a TO b AS e; }")
			check(node, 2)
			check(edge, 1)
			stale := compile("WRITE { REMOVE TYPE Order FROM NODE('node-1:1'); }")
			ddl("DROP TYPE Order")
			ddl(def)
			if _, err := ExecutePlan(ctx, db, stale); !errors.Is(err, ErrCatalogChanged) {
				t.Fatalf("stale plan: %v", err)
			}
			// A new assignment to the re-created name discards its retired
			// generation and retains all other memberships.
			run("WRITE { ADD TYPE Order TO NODE('node-1:1'); }")
			check(node, 2)
			run("WRITE { REMOVE TYPE Other FROM NODE('node-1:1'); REWIRE EDGE('edge-1:1') FROM NODE('node-2:1') TO NODE('node-1:1'); }")
			check(node, 1)
			check(edge, 1)
			run("WRITE { DELETE NODE('node-1:1'); }")
			check(node, 0)
			check(edge, 0)
		})
	}
}

func TestLegacyCatalogEntityTypes(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	// 0.11 stored the source text without a generation, and allowed the
	// name TYPES for a user-defined function.
	raw := []byte(`{"Version":2,"Entries":[
		{"Action":"CREATE","Object":"TYPE","Name":"SALE","Definition":"CREATE TYPE Sale ON NODE AS n WHERE n.kind='sale' (x int)"},
		{"Action":"CREATE","Object":"FUNCTION","Name":"TYPES","Definition":"CREATE FUNCTION types(x) AS x*2"}
	]}`)
	if err := db.Metastore.Store(catalogKey, raw); err != nil {
		t.Fatal(err)
	}
	var in query.Inputs
	if err := ResolveCatalog(ctx, db, &in); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{
		"WRITE { CREATE NODE AS n SET kind='sale', x=4; CREATE NODE AS other; }",
		"FROM TYPE(Sale) AS n RETURN types(n.x) AS y",
	} {
		p, err := query.CompileRequest(text, in)
		if err != nil {
			t.Fatal(err)
		}
		r, err := ExecutePlan(ctx, db, p)
		if err != nil || i == 1 && (len(r.Rows) != 1 || r.Rows[0][0].Int64 != 8) {
			t.Fatalf("%s: %v, %v", text, r, err)
		}
	}
}

func TestTypeAssignmentSnapshot(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	ctx := context.Background()
	var in query.Inputs
	for _, text := range []string{"CREATE TYPE A ON NODE EXPLICIT (x int)", "CREATE TYPE B ON NODE EXPLICIT (x int)"} {
		cmd, err := query.ParseCatalog(text, in.Limits)
		if err != nil {
			t.Fatal(err)
		}
		if err := ExecuteCatalog(ctx, db, cmd, func(Result) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := ResolveCatalog(ctx, db, &in); err != nil {
		t.Fatal(err)
	}
	compile := func(text string) *query.Plan {
		t.Helper()
		p, err := query.CompileRequest(text, in)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := ExecutePlan(ctx, db, compile("WRITE { CREATE NODE OF TYPE A AS n; }")); err != nil {
		t.Fatal(err)
	}
	read := compile("FROM NODE AS n RETURN TYPES(n)")
	check := func(r Result, want string) {
		t.Helper()
		if len(r.Rows) != 1 || len(r.Rows[0][0].List) != 1 || r.Rows[0][0].List[0].String != want {
			t.Fatalf("want [%s], got %v", want, r)
		}
	}
	replace := compile("WRITE { LET n=NODE('node-1:1'); REMOVE TYPE A FROM n; ADD TYPE B TO n; RETURN TYPES(n) }")
	_, err := ExecutePlanChecked(ctx, db, replace, func(written Result) error {
		check(written, "B")
		// At the commit boundary the independent reader sees only the
		// previously committed metadata, not this batch's edits.
		snapshot, err := ExecutePlan(ctx, db, read)
		if err == nil {
			check(snapshot, "A")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := ExecutePlan(ctx, db, read)
	if err != nil {
		t.Fatal(err)
	}
	check(after, "B")
}
