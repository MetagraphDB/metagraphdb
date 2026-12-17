package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestCompileTypedWrites(t *testing.T) {
	in := query.Inputs{EntityTypes: make(map[string]*query.Constraint)}
	for _, decl := range []string{
		"CREATE TYPE Order ON NODE EXPLICIT (total int NOT NULL)",
		"CREATE TYPE Large ON NODE AS n WHERE n.total > 100 (total int)",
		"CREATE TYPE Ships ON EDGE EXPLICIT (weight int)",
	} {
		rules, err := query.ParseEntityType(decl, in.Limits)
		if err != nil {
			t.Fatal(err)
		}
		in.EntityTypes[rules[0].Name] = rules[0]
	}
	const create = "WRITE { CREATE NODE OF TYPE Order, Large AS n SET total = 120; }"
	if _, err := query.Compile(create, nil); err == nil {
		t.Fatal("expected unresolved catalog reference")
	} else if pending, write := query.PendingCatalog(create, err); !pending || !write {
		t.Fatalf("pending write classified as %v/%v: %v", pending, write, err)
	}
	for q, want := range map[string]string{
		create: "CreateNode -> SetAttribute -> AddType(ORDER) -> CheckType(LARGE)",
		"WRITE { CREATE NODE AS a; CREATE EDGE OF TYPE Ships FROM a TO a AS e; }":                                        "CreateEdge -> AddType(SHIPS)",
		"WRITE { ADD IF NOT EXISTS TYPE Order TO NODE('node-1:1'); REMOVE IF EXISTS TYPE Order FROM NODE('node-1:1'); }": "Conditional(AddType(ORDER)) -> Conditional(RemoveType(ORDER))",
		// TYPE remains usable as an entity alias in earlier WRITE syntax.
		"WRITE { CREATE NODE AS type; CREATE FRAGMENT FOR type AS f; ADD type TO f; REMOVE type FROM f; REMOVE type.x; }": "AddMembership -> RemoveMembership -> RemoveAttribute",
	} {
		plan, err := query.CompileRequest("EXPLAIN "+q, in)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if physical := plan.Explain().Physical; !strings.Contains(physical, want) {
			t.Errorf("%s: missing %q in %q", q, want, physical)
		}
	}
	for _, cmd := range []string{
		"CREATE NODE OF TYPE Missing AS n", "CREATE NODE OF TYPE Order, order AS n",
		"CREATE NODE OF TYPE Ships AS n", "CREATE NODE OF TYPE Order, Ships AS n",
		"CREATE NODE AS n; CREATE EDGE OF TYPE Order FROM n TO n AS e",
		"ADD TYPE Ships TO NODE('node-1:1')", "REMOVE TYPE Order FROM EDGE('edge-1:1')",
		"ADD TYPE Large TO NODE('node-1:1')", "REMOVE TYPE Large FROM NODE('node-1:1')",
		"CREATE NODE OF TYPE AS n", "CREATE NODE OF Order AS n",
	} {
		if _, err := query.CompileRequest("WRITE { "+cmd+"; }", in); err == nil {
			t.Errorf("accepted %s", cmd)
		}
	}
	in.Limits.WriteMaxSteps = 3
	_, err := query.CompileRequest(create, in)
	var diagnostic *query.CompileError
	if !errors.As(err, &diagnostic) || !diagnostic.Limit {
		t.Fatalf("each requested type must consume one step: %v", err)
	}
}
