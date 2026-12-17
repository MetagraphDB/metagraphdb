package queryexec

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestWriteChecksResultBeforeCommit(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			plan, err := query.Compile("WRITE { CREATE NODE AS n; RETURN n._id }", nil)
			if err != nil {
				t.Fatal(err)
			}
			id := fixtureID(graphid.ENTITY_TYPE_NODE, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			got, err := ExecutePlanChecked(ctx, db, plan, func(result Result) error {
				called = true
				if len(result.Rows) != 1 || result.Rows[0][0].GraphID != id {
					t.Fatalf("write did not see its node: %v", result)
				}
				stopPoint, err := query.Compile("FROM NODE('node-1:1') AS n RETURN n._id", nil)
				if err != nil {
					t.Fatal(err)
				}
				visible, err := ExecutePlan(context.Background(), db, stopPoint)
				if err != nil || len(visible.Rows) != 0 {
					t.Fatalf("parallel snapshot saw uncommitted data: %v, %v", visible, err)
				}
				cancel()
				return nil
			})
			if !called || !errors.Is(err, context.Canceled) || len(got.Rows) != 0 {
				t.Fatalf("canceled write: hook %v, got %v, %v", called, got, err)
			}
			got, err = ExecutePlan(context.Background(), db, plan)
			if err != nil || len(got.Rows) != 1 || got.Rows[0][0].GraphID != fixtureID(graphid.ENTITY_TYPE_NODE, 2) {
				t.Fatalf("canceled ID was reused: %v, %v", got, err)
			}
		})
	}
}

func TestWriteNestedWorkRollsBack(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			ctx := context.Background()
			create, err := query.Compile("WRITE { CREATE NODE AS a; CREATE FRAGMENT FOR a AS f; CREATE NODE AS b; "+
				"ADD b TO f; UPDATE a SET one = 1; UPDATE a SET two = 2; UPDATE a SET three = 3; }", nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ExecutePlan(ctx, db, create); err != nil {
				t.Fatal(err)
			}
			deletePlan, err := query.Compile("WRITE { CREATE NODE AS n; DELETE NODE('node-1:1') CASCADE; }", nil)
			if err != nil {
				t.Fatal(err)
			}
			err = db.WithStorageRequest(ctx, true, func(request *database.MetagraphDb) error {
				e := execution{ctx: ctx, db: request, work: maxWork - 12}
				request.GuardQueryWrite(e.charge)
				return e.runWriteRows(deletePlan, nil, &Result{})
			})
			if !errors.Is(err, ErrBudget) {
				t.Fatalf("expected nested budget error, got %v", err)
			}
			read, err := query.Compile("FROM NODE('node-1:1') AS n RETURN n.three", nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ExecutePlan(ctx, db, read)
			if err != nil || len(got.Rows) != 1 || got.Rows[0][0].Int64 != 3 {
				t.Fatalf("budget failure changed stored attributes: %v, %v", got, err)
			}
			newNode, err := query.Compile("WRITE { CREATE NODE AS n; RETURN n._id }", nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err = ExecutePlan(ctx, db, newNode)
			if err != nil || len(got.Rows) != 1 || got.Rows[0][0].GraphID != fixtureID(graphid.ENTITY_TYPE_NODE, 4) {
				t.Fatalf("unexpected ID after budget failure: %v, %v", got, err)
			}
		})
	}
}

func TestWriteRejectsBrokenAttribute(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	ctx := context.Background()
	setup, err := query.Compile("WRITE { CREATE NODE AS n; UPDATE n SET weight = 1; UPDATE n SET tail = 2; }", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExecutePlan(ctx, db, setup); err != nil {
		t.Fatal(err)
	}
	if err := db.WithStorageRequest(ctx, true, func(request *database.MetagraphDb) error {
		return request.AttributeRepo.Delete(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, 2))
	}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"FROM NODE('node-1:1') AS n RETURN n.weight",
		"WRITE { CREATE NODE AS n; UPDATE NODE('node-1:1') SET weight = 2; }",
	} {
		plan, err := query.Compile(text, nil)
		if err != nil {
			t.Fatal(err)
		}
		result, err := ExecutePlan(ctx, db, plan)
		if !errors.Is(err, ErrData) || len(result.Rows) != 0 {
			t.Fatalf("broken attribute chain: %v, %v", result, err)
		}
	}
}
