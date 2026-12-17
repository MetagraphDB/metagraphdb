package queryexec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/query"
)

func TestDiscoverProperties(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			ctx := context.Background()
			plan, err := query.Compile("WRITE { CREATE NODE AS a SET x=1, y=NULL; CREATE NODE AS b SET x=3; CREATE NODE AS c SET x='ok'; CREATE EDGE FROM a TO b AS e SET x=true; }", nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ExecutePlan(ctx, db, plan); err != nil {
				t.Fatal(err)
			}
			run := func(kind string) ([]string, error) {
				var rows []string
				err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
					result, err := DiscoverProperties(ctx, snapshot, kind)
					for _, row := range result.Rows {
						rows = append(rows, fmt.Sprintf("%s %s %s %d", row[0].String, row[1].String, row[2].String, row[3].Int64))
					}
					return err
				})
				return rows, err
			}
			expected := []string{"EDGE x bool 1", "NODE x int 2", "NODE x string 1", "NODE y null 1"}
			for kind, want := range map[string][]string{"": expected, "NODE": expected[1:], "EDGE": expected[:1]} {
				if got, err := run(kind); err != nil || !slices.Equal(got, want) {
					t.Fatalf("%q: %v, %v", kind, got, err)
				}
			}
			db.Config.Query.SortMaxBytes = 1
			if got, err := run(""); len(got) != 0 || !errors.Is(err, ErrBudget) {
				t.Fatalf("sort limit: %v, %v", got, err)
			}
			db.Config.Query.SortMaxBytes = 0
			db.Config.Query.WorkBudget = 1
			if got, err := run(""); len(got) != 0 || !errors.Is(err, ErrBudget) {
				t.Fatalf("work limit: %v, %v", got, err)
			}
		})
	}
}
