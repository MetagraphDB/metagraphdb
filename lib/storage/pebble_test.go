package storage

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

func testIndexKey(owner, member uint64) []byte {
	return binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(nil, owner), member)
}

func TestPebbleIndexLayouts(t *testing.T) {
	ctx := context.Background()
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			directory := t.TempDir()
			db, err := OpenPebble(directory, layout, false)
			if err != nil {
				t.Fatal(err)
			}
			err = db.WithView(ctx, true, func(view *PebbleView) error {
				store := NewPebbleStore(view, PebbleEdgesFrom)
				for _, member := range []uint64{65537, 65535, 65536, 1, 65535} {
					if err := store.PutBytes(testIndexKey(7, member), []byte{1}); err != nil {
						return err
					}
				}
				if err := store.PutBytes(testIndexKey(8, 65535), []byte{1}); err != nil {
					return err
				}
				return store.DeleteBytes(testIndexKey(7, 65536))
			})
			if err != nil {
				db.Close()
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			db, err = OpenPebble(directory, layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			err = db.WithView(ctx, false, func(view *PebbleView) error {
				store := NewPebbleStore(view, PebbleEdgesFrom)
				members, err := store.PebbleMemberIDs(7)
				if err != nil {
					return err
				}
				if !slices.Equal(members, []uint64{1, 65535, 65537}) {
					t.Errorf("members after restart: %v", members)
				}
				if store.HasBytes(testIndexKey(7, 65536)) || !store.HasBytes(testIndexKey(8, 65535)) {
					t.Error("incorrect membership after deletion")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPebbleAtomicWriteAndSnapshot(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir()
	db, err := OpenPebble(path, "blocks", false)
	if err != nil {
		t.Fatal(err)
	}

	indexKey := testIndexKey(1, 2)
	abort := errors.New("forced rollback")
	err = db.WithView(ctx, true, func(view *PebbleView) error {
		index := NewPebbleStore(view, PebbleFragmentNodes)
		if err := index.PutBytes(indexKey, []byte{1}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("rollback: %v", err)
	}

	err = db.WithView(ctx, true, func(view *PebbleView) error {
		index := NewPebbleStore(view, PebbleFragmentNodes)
		if err := index.PutBytes(indexKey, []byte{1}); err != nil {
			return err
		}
		attrs := NewPebbleStore(view, PebbleAttributes)
		// A failed write must poison the batch even when the caller ignores its error.
		_ = attrs.PutBytes([]byte("invalid"), make([]byte, 65537))
		return nil
	})
	if err == nil {
		t.Fatal("write error was ignored")
	}

	err = db.WithView(ctx, false, func(view *PebbleView) error {
		snapshot := NewPebbleStore(view, PebbleFragmentNodes)
		if _, err := snapshot.GetBytes(indexKey); !errors.Is(err, ErrKeyNotFound) {
			t.Errorf("rolled-back key visible: %v", err)
		}
		if err := db.WithView(ctx, true, func(view *PebbleView) error {
			index := NewPebbleStore(view, PebbleFragmentNodes)
			reverse := NewPebbleStore(view, PebbleFragmentReverse)
			if err := index.PutBytes(indexKey, []byte{1}); err != nil {
				return err
			}
			return reverse.PutBytes(testIndexKey(2, 1), []byte{1})
		}); err != nil {
			return err
		}
		if snapshot.HasBytes(indexKey) {
			t.Error("old snapshot can see a later commit")
		}
		return nil
	})
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	incorrect, err := OpenPebble(path, "keys", false)
	if err == nil {
		incorrect.Close()
		t.Fatal("accepted a directory from the other layout")
	}

	db, err = OpenPebble(path, "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.WithView(ctx, false, func(view *PebbleView) error {
		if !NewPebbleStore(view, PebbleFragmentNodes).HasBytes(indexKey) ||
			!NewPebbleStore(view, PebbleFragmentReverse).HasBytes(testIndexKey(2, 1)) {
			t.Error("part of the committed membership is missing after restart")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPebbleCoalescesMemberBlocksWithReadYourWrites(t *testing.T) {
	ctx := context.Background()
	db, err := OpenPebble(t.TempDir(), "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.WithView(ctx, true, func(view *PebbleView) error {
		first := NewPebbleStore(view, PebbleEdgesFrom)
		second := NewPebbleStore(view, PebbleEdgesTo)
		for _, owner := range []uint64{1, 2} {
			for _, index := range []*PebbleStore{first, second} {
				for _, member := range []uint64{3, 5, 65536} {
					if err := index.PutBytes(testIndexKey(owner, member), nil); err != nil {
						return err
					}
				}
			}
		}
		if !first.HasBytes(testIndexKey(1, 5)) || view.batch.Count() != 0 {
			t.Fatal("point read must see pending blocks without flushing them")
		}
		if err := first.DeleteBytes(testIndexKey(1, 5)); err != nil {
			return err
		}
		got, err := first.PebbleMemberIDs(1)
		if err != nil {
			return err
		}
		if !slices.Equal(got, []uint64{3, 65536}) || view.batch.Count() != 2 {
			t.Fatalf("members = %v, batch count = %d", got, view.batch.Count())
		}
		if err := first.DeleteBytes(testIndexKey(1, 65536)); err != nil {
			return err
		}
		if first.HasBytes(testIndexKey(1, 65536)) {
			t.Fatal("point read still sees a deleted member")
		}
		if err := view.flushMemberBlocks(0, nil); err != nil {
			return err
		}
		if view.batch.Count() != 9 {
			t.Fatalf("expected one write per block after each flush, got %d", view.batch.Count())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := NewPebbleStore(db.DirectView(), PebbleEdgesFrom).PebbleMemberIDs(1)
	if err != nil || !slices.Equal(got, []uint64{3}) {
		t.Fatalf("committed members = %v, error = %v", got, err)
	}
}

func TestPebbleFlushesFullMemberBufferWithoutCommitting(t *testing.T) {
	ctx := context.Background()
	db, err := OpenPebble(t.TempDir(), "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	abort := errors.New("roll back")
	if err := db.WithView(ctx, true, func(view *PebbleView) error {
		index := NewPebbleStore(view, PebbleFragmentNodes)
		for i := uint64(0); i <= maxPendingMemberBlocks; i++ {
			if err := index.PutBytes(testIndexKey(i, 1), nil); err != nil {
				return err
			}
		}
		if view.batch.Count() != maxPendingMemberBlocks || !index.HasBytes(testIndexKey(0, 1)) ||
			!index.HasBytes(testIndexKey(maxPendingMemberBlocks, 1)) {
			t.Fatal("write view must see flushed and pending blocks")
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	index := NewPebbleStore(db.DirectView(), PebbleFragmentNodes)
	if index.HasBytes(testIndexKey(0, 1)) || index.HasBytes(testIndexKey(maxPendingMemberBlocks, 1)) {
		t.Fatal("aborted writes are visible")
	}
}
