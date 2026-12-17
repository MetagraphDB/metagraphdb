package queryexec

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestExplicitTypeWriteBatch(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db := openQueryModelDatabase(t, layout)
			var in query.Inputs
			cmd, err := query.ParseCatalog("CREATE TYPE Order ON NODE EXPLICIT (total int NOT NULL)", in.Limits)
			if err != nil {
				t.Fatal(err)
			}
			if err = ExecuteCatalog(ctx, db, cmd, func(Result) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if err = ResolveCatalog(ctx, db, &in); err != nil {
				t.Fatal(err)
			}
			// A repeated target in one batch must see the preceding row's writes.
			value := query.InputValue{Type: query.TYPE_GRAPH_ID, GraphID: fixtureID(graphid.ENTITY_TYPE_NODE, 1)}
			in.Batches = map[string]query.InputBatch{"rows": {
				Columns: []query.InputColumn{{Name: "id", Type: query.TYPE_GRAPH_ID}},
				Rows:    [][]query.InputValue{{value}, {value}},
			}}
			run := func(text string, want error) {
				t.Helper()
				plan, err := query.CompileRequest(text, in)
				if err != nil {
					t.Fatalf("%s: %v", text, err)
				}
				if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, want) {
					t.Fatalf("%s: expected %v, got %v", text, want, err)
				}
			}
			run("WRITE { CREATE NODE AS n SET total = 120; }", nil)
			const add = "WRITE FOR r IN $rows { ADD TYPE Order TO NODE(r.id); }"
			const addOnce = "WRITE FOR r IN $rows { ADD IF NOT EXISTS TYPE Order TO NODE(r.id); }"
			const remove = "WRITE { REMOVE TYPE Order FROM NODE('node-1:1'); }"
			run(add, ErrPrecondition)
			run(remove, ErrPrecondition) // both rows rolled back
			// Even a conditional skip counts towards the execution-time budget.
			db.Config.Query.WriteMaxSteps = 1
			run(addOnce, ErrBudget)
			run(remove, ErrPrecondition)
			db.Config.Query.WriteMaxSteps = 2
			run(addOnce, nil)
			run(remove, nil)
			run("WRITE FOR r IN $rows { REMOVE IF EXISTS TYPE Order FROM NODE(r.id); }", nil)
			run("WRITE { REMOVE IF EXISTS TYPE Order FROM NODE('node-99:1'); }", nil)
			run("WRITE { ADD TYPE Order TO NODE('node-99:1'); }", ErrWriteTarget)
			// A deleted slot still carries its graph ID, but no entity or types.
			plan, err := query.CompileRequest("WRITE { LET n = NODE('node-1:1'); ADD TYPE Order TO n; DELETE n; RETURN n._id, TYPES(n) }", in)
			if err != nil {
				t.Fatal(err)
			}
			result, err := ExecutePlan(ctx, db, plan)
			if err != nil || len(result.Rows) != 1 || result.Rows[0][0].GraphID != value.GraphID || !result.Rows[0][1].Null {
				t.Fatalf("deleted slot: %v, %v", result, err)
			}
		})
	}
}
