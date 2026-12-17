package queryexec

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestReadAttributeReusePreservesResultsAndWork(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	setup, err := query.Compile("WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e; "+
		"UPDATE a SET score = 15; UPDATE b SET score = 25; UPDATE e SET score = 7; }", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExecutePlan(ctx, db, setup); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		text string
		want Cell
	}{
		{
			name: "vertex filter and projection",
			text: "FROM NODE AS n WHERE n.score >= 10 AND n.score <= 20 RETURN n.score AS a, n.score AS b",
			want: Cell{Type: query.TYPE_INTEGER, Int64: 15},
		},
		{
			name: "edge projection",
			text: "FROM EDGE AS e WHERE e.missing IS NULL RETURN e.score AS a, e.score AS b",
			want: Cell{Type: query.TYPE_INTEGER, Int64: 7},
		},
		{
			name: "missing edge property",
			text: "FROM EDGE AS e RETURN e.missing AS a, e.missing AS b",
			want: Cell{Type: query.TYPE_ATTRIBUTE_VALUE, Null: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := query.Compile(tc.text, nil)
			if err != nil {
				t.Fatal(err)
			}
			err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				plain := execution{ctx: ctx, db: snapshot}
				want, err := plain.execute(plan)
				if err != nil {
					return err
				}
				cached := execution{ctx: ctx, db: snapshot, readOnly: true}
				got, err := cached.execute(plan)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(got, want) || cached.work != plain.work ||
					!reflect.DeepEqual(got.Rows, [][]Cell{{tc.want, tc.want}}) {
					t.Fatalf("cached result/work: %v/%d, plain: %v/%d", got, cached.work, want, plain.work)
				}
				limited := execution{ctx: ctx, db: snapshot, readOnly: true, work: maxWork - plain.work + 1}
				if _, err := limited.execute(plan); !errors.Is(err, ErrBudget) {
					t.Fatalf("expected the same work limit, got %v", err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReadAttributeReusePreservesValidationMode(t *testing.T) {
	ctx := context.Background()
	db := openQueryModelDatabase(t, "blocks")
	setup, err := query.Compile("WRITE { CREATE NODE AS n; UPDATE n SET score = 15; UPDATE n SET tail = 1; }", nil)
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
	if err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
		id := fixtureID(graphid.ENTITY_TYPE_NODE, 1)
		exec := execution{ctx: ctx, db: snapshot, readOnly: true}
		first, err := exec.readAttribute(id, "score", false)
		if err != nil || first.Int64 != 15 {
			t.Fatalf("early lookup: %v, %v", first, err)
		}
		// Только попадание в кэш может вернуть значение без обращения к хранилищу.
		hit := execution{ctx: ctx, readOnly: true, lastAttribute: exec.lastAttribute}
		got, err := hit.readAttribute(id, "score", false)
		if err != nil || !reflect.DeepEqual(got, first) || hit.work != exec.work {
			t.Fatalf("cached early lookup: %v, %v, work %d", got, err, hit.work)
		}
		if _, err := exec.readAttribute(id, "score", true); !errors.Is(err, ErrData) {
			t.Fatalf("complete lookup must detect the broken tail, got %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
