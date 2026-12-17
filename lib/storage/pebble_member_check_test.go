package storage

import (
	"context"
	"fmt"
	"testing"
)

func TestSnapshotMemberCheckAcrossBlocks(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db, err := OpenPebble(t.TempDir(), layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			const owner = 19
			if err := db.WithView(ctx, true, func(view *PebbleView) error {
				store := NewPebbleStore(view, PebbleFragmentNodes)
				for _, id := range []uint64{1, 2, 65536, 65538} {
					if err := store.PutBytes(testIndexKey(owner, id), []byte{1}); err != nil {
						return err
					}
				}
				return store.PutBytes(testIndexKey(owner+1, 65537), []byte{1})
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.WithView(ctx, false, func(view *PebbleView) error {
				check, err := NewPebbleStore(view, PebbleFragmentNodes).SnapshotMemberCheck(owner)
				if err != nil {
					return err
				}
				for _, probe := range []struct {
					id   uint64
					want bool
				}{{1, true}, {2, true}, {65536, true}, {65537, false}, {65538, true}, {131072, false}, {1, true}} {
					got, err := check(probe.id)
					if err != nil || got != probe.want {
						return fmt.Errorf("членство %d: %t, %v, ожидалось %t", probe.id, got, err, probe.want)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
