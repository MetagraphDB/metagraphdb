package queryexec

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestGroupedAttributeProjection(t *testing.T) {
	ctx := context.Background()
	for _, layout := range []string{"keys", "blocks"} {
		for _, ordered := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-%v", layout, ordered), func(t *testing.T) {
				db := openQueryModelWithKeys(t, layout, ordered)
				var props, fields []string
				for i := 0; i < 128; i++ {
					props = append(props, fmt.Sprintf("p%d=%d", i, i))
					fields = append(fields, fmt.Sprintf("n.p%d", 127-i))
				}
				setup, err := query.Compile("WRITE { CREATE NODE AS n SET "+strings.Join(props, ",")+"; CREATE NODE AS m SET p0=11; CREATE EDGE FROM n TO m AS e SET a=0,b=1; }", nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ExecutePlan(ctx, db, setup); err != nil {
					t.Fatal(err)
				}
				for _, q := range []string{
					"FROM NODE('node-1:1') AS n RETURN " + strings.Join(fields, ","),
					"FROM NODE AS n RETURN n._id,n.p0,n.p1,n.missing,n.p0 AS again ORDER BY n._id",
					"FROM EDGE AS e RETURN e.b,e.a,e.c",
				} {
					plan, err := query.Compile(q, nil)
					if err != nil {
						t.Fatal(err)
					}
					err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
						plain := execution{ctx: ctx, db: snapshot}
						want, err := plain.execute(plan)
						if err != nil {
							return err
						}
						grouped := execution{ctx: ctx, db: snapshot, readOnly: true, workBudget: 1000}
						got, err := grouped.execute(plan)
						if err != nil {
							return err
						}
						if !reflect.DeepEqual(got, want) || grouped.work >= plain.work {
							t.Fatalf("work %d vs %d, results equal %v", grouped.work, plain.work, reflect.DeepEqual(got, want))
						}
						if len(got.Columns) == 128 && grouped.work != 130 {
							t.Fatalf("wide projection work %d, want one pass (130)", grouped.work)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := db.WithStorageRequest(ctx, true, func(tx *database.MetagraphDb) error {
					return tx.AttributeRepo.Delete(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, 128))
				}); err != nil {
					t.Fatal(err)
				}
				plan, err := query.Compile("FROM NODE('node-1:1') AS n RETURN n.p0,n.p1", nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, ErrData) {
					t.Fatalf("corrupt tail: %v", err)
				}
			})
		}
	}
}
