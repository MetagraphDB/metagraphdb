package queryexec

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func TestFragmentMemberReadsKeepOrderAndCountInclusions(t *testing.T) {
	const list = "FROM FRAGMENT_BY_ID($root) AS r MATCH MEMBER m IN FRAGMENT r RETURN m._id"
	const count = "FROM FRAGMENT_BY_ID($root) AS r RETURN COUNT { MATCH MEMBER m IN FRAGMENT r } AS n"
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			ctx := context.Background()
			root := entities.NewFragment(nil, nil)
			root.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1))
			// The least significant entity-ID byte is first in the primary key.
			first := fixtureID(graphid.ENTITY_TYPE_NODE, 257)
			second := fixtureID(graphid.ENTITY_TYPE_NODE, 2)
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				if err := w.FragmentRepo.Set(root); err != nil {
					return err
				}
				for _, id := range []graphid.GraphID{second, first} {
					node := entities.NewNode()
					node.SetGraphId(id)
					if err := w.NodeRepo.Set(node); err != nil {
						return err
					}
					if err := w.FragmentRepo.AddNodeInclusion(root.Id, id); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if result, err := runQuery(t, db, root.Id, list); err != nil || len(result.Rows) != 2 || result.Rows[0][0].GraphID != first || result.Rows[1][0].GraphID != second {
				t.Fatalf("got %v, %v; want members in physical key order", result.Rows, err)
			}
			checkCount := func(want int64) {
				t.Helper()
				result, err := runQuery(t, db, root.Id, count)
				if err != nil || len(result.Rows) != 1 || result.Rows[0][0].Int64 != want {
					t.Fatalf("got %v, %v; want %d indexed members", result.Rows, err, want)
				}
			}
			db.Config.Query.WorkBudget = 3 // The fragment record and two index entries.
			checkCount(2)
			db.Config.Query.WorkBudget = 2
			if _, err := runQuery(t, db, root.Id, count); !errors.Is(err, ErrBudget) {
				t.Fatalf("count without enough work budget: %v", err)
			}
			db.Config.Query.WorkBudget = 0
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				return w.NodeRepo.Delete(second)
			}); err != nil {
				t.Fatal(err)
			}
			if result, err := runQuery(t, db, root.Id, list+" LIMIT 1"); err != nil || len(result.Rows) != 1 || result.Rows[0][0].GraphID != first {
				t.Fatalf("got %v, %v; want only the first member", result.Rows, err)
			}
			checkCount(2)
			for _, text := range []string{list, queryS5} {
				if _, err := runQuery(t, db, root.Id, text); !errors.Is(err, ErrData) {
					t.Fatalf("%q got %v; want a missing-member error", text, err)
				}
			}
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				invalidFragment := entities.NewFragment(nil, nil)
				invalidFragment.SetGraphId(first)
				member := entities.NewNode()
				member.SetGraphId(second)
				member.SetAssignedFragment(invalidFragment)
				return w.NodeRepo.Set(member)
			}); err != nil {
				t.Fatal(err)
			}
			checkCount(2)
			for _, text := range []string{list, queryS5} {
				if _, err := runQuery(t, db, root.Id, text); !errors.Is(err, ErrData) {
					t.Fatalf("%q got %v; want an invalid-member error", text, err)
				}
			}
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				return w.FragmentRepo.RemoveNodeInclusion(root.Id, second)
			}); err != nil {
				t.Fatal(err)
			}
			checkCount(1)
		})
	}
}
