package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestProjectionSeesPendingMemberChanges(t *testing.T) {
	ctx := context.Background()
	for _, size := range []int{maxPendingMemberBlocks - 1, maxPendingMemberBlocks, maxPendingMemberBlocks + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), "blocks", false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			index := NewPebbleStore(db.DirectView(), PebbleFragmentNodes)
			key := testIndexKey(0, 1)
			if err := index.PutBytes(key, nil); err != nil {
				t.Fatal(err)
			}
			abort := errors.New("abort projection test")
			err = db.WithView(ctx, true, func(parent *PebbleView) error {
				nodes := NewPebbleStore(parent, PebbleFragmentNodes)
				if err := nodes.DeleteBytes(key); err != nil {
					return err
				}
				for i := 1; i < size; i++ {
					if err := nodes.PutBytes(testIndexKey(uint64(i), 1), nil); err != nil {
						return err
					}
				}
				if err := db.WithProjection(ctx, parent, func(child *PebbleView) error {
					view := NewPebbleStore(child, PebbleFragmentNodes)
					if view.HasBytes(key) {
						t.Fatal("empty pending block did not mask old member")
					}
					for i := 1; i < size; i++ {
						if !view.HasBytes(testIndexKey(uint64(i), 1)) {
							t.Fatalf("missing owner %d", i)
						}
					}
					return view.PutBytes(key, nil)
				}); err != nil {
					return err
				}
				if nodes.HasBytes(key) {
					t.Fatal("changes escaped child")
				}
				if err := nodes.PutBytes(key, nil); err != nil {
					return err
				}
				if err := db.WithProjection(ctx, parent, func(child *PebbleView) error {
					if !NewPebbleStore(child, PebbleFragmentNodes).HasBytes(key) {
						t.Fatal("second projection lost re-added member")
					}
					return nil
				}); err != nil {
					return err
				}
				return abort
			})
			if !errors.Is(err, abort) || !index.HasBytes(key) || index.HasBytes(testIndexKey(1, 1)) {
				t.Fatalf("projection published a private batch: %v", err)
			}
		})
	}
}
