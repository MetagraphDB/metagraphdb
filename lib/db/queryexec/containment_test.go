package queryexec

import (
	"context"
	"errors"
	"slices"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestContainingFragmentsSnapshotAndBudget(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db := openQueryModelDatabase(t, layout)
			node := entities.NewNode()
			node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, 1))
			first := fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1)
			second := fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 2)
			err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				if err := write.NodeRepo.Set(node); err != nil {
					return err
				}
				for _, id := range []graphid.GraphID{first, second} {
					f := entities.NewFragment(nil, nil)
					f.SetGraphId(id)
					if err := write.FragmentRepo.Set(f); err != nil {
						return err
					}
				}
				return write.FragmentRepo.AddNodeInclusion(first, node.Id)
			})
			if err != nil {
				t.Fatal(err)
			}
			text := "FROM NODE($start) AS x MATCH FRAGMENT f CONTAINING x DIRECTLY RETURN f._id"
			plan, err := query.Compile(text, map[string]uint64{"start": node.Id.Marshall()})
			if err != nil {
				t.Fatal(err)
			}
			var read []graphid.GraphID
			err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				exec := execution{ctx: ctx, db: snapshot}
				return exec.readRows(plan, func(row bindings) error {
					read = append(read, row[1].GraphID)
					return db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
						return write.FragmentRepo.AddNodeInclusion(second, node.Id)
					})
				})
			})
			if err != nil || !slices.Equal(read, []graphid.GraphID{first}) {
				t.Fatalf("open snapshot returned %v, error %v", read, err)
			}
			result, err := ExecutePlan(ctx, db, plan)
			if err != nil || len(result.Rows) != 2 {
				t.Fatalf("new snapshot returned %v, error %v", result.Rows, err)
			}
			err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				exec := execution{ctx: ctx, db: snapshot, work: maxWork - 1}
				return exec.readRows(plan, func(bindings) error {
					t.Error("read emitted a row with exhausted budget")
					return nil
				})
			})
			if !errors.Is(err, ErrBudget) {
				t.Fatalf("work budget returned %v, want %v", err, ErrBudget)
			}
		})
	}
}
