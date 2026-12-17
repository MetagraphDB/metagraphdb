package storage

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestPebbleWriterWaitIsCancelable(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err = db.WithView(ctx, true, func(v *PebbleView) error {
				if err := NewPebbleStore(v, PebbleNodes).Put(*NewRecord(7, []byte("node"))); err != nil {
					return err
				}
				// A second batch on another entity can publish while this one is open.
				if err := db.WithView(ctx, true, func(w *PebbleView) error {
					return NewPebbleStore(w, PebbleEdgesFrom).PutBytes(testIndexKey(8, 1), nil)
				}); err != nil {
					return err
				}
				for _, space := range []byte{PebbleEdgesFrom, PebbleEdgesTo, PebbleFragmentReverse} {
					wait, stop := context.WithTimeout(ctx, 20*time.Millisecond)
					err := db.WithView(wait, true, func(w *PebbleView) error {
						return NewPebbleStore(w, space).PutBytes(testIndexKey(7, 1), nil)
					})
					stop()
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("space %d bypassed node lock: %v", space, err)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(db.locks.holders) != 0 {
				t.Fatal("leaked transaction locks")
			}
		})
	}
}

func TestPebbleConcurrentMemberInsertion(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			const n = 32
			results := make(chan error, n)
			want := make([]uint64, n)
			for i := range want {
				id := uint64(i + 1)
				want[i] = id
				go func() {
					results <- db.WithView(ctx, true, func(v *PebbleView) error {
						return NewPebbleStore(v, PebbleFragmentNodes).PutBytes(testIndexKey(7, id), []byte{1})
					})
				}()
			}
			for range n {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			got, err := NewPebbleStore(db.DirectView(), PebbleFragmentNodes).PebbleMemberIDs(7)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("members %v, %v", got, err)
			}
		})
	}
}

func TestPebbleLockCycleAbortsOneBatch(t *testing.T) {
	db, err := OpenPebble(t.TempDir(), "keys", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []uint64{1, 2} {
		go func() {
			results <- db.WithView(ctx, true, func(v *PebbleView) error {
				s := NewPebbleStore(v, PebbleNodes)
				if err := s.Put(*NewRecord(id, []byte{byte(id)})); err != nil {
					return err
				}
				ready <- struct{}{}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-start:
				}
				// Ignoring an error cannot let the deadlock victim commit.
				_ = s.Put(*NewRecord(3-id, []byte{byte(id)}))
				return nil
			})
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("writers did not overlap")
		}
	}
	close(start)
	conflicts := 0
	for range 2 {
		var conflict *ConflictError
		if err := <-results; errors.As(err, &conflict) {
			conflicts++
		} else if err != nil {
			t.Error(err)
		}
	}
	if conflicts != 1 || len(db.locks.holders) != 0 {
		t.Fatalf("conflicts %d, locks %d", conflicts, len(db.locks.holders))
	}
	s := NewPebbleStore(db.DirectView(), PebbleNodes)
	a, err := s.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Get(2)
	if err != nil || !slices.Equal(a.Data(), b.Data()) {
		t.Fatalf("partial commit: %v, %v, %v", a, b, err)
	}
}

func TestPebbleWriteScanLocksEmptyRange(t *testing.T) {
	db, err := OpenPebble(t.TempDir(), "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	err = db.WithView(ctx, true, func(v *PebbleView) error {
		if _, err := NewPebbleStore(v, PebbleNodes).recordIDs(); err != nil {
			return err
		}
		if _, err := NewPebbleStore(v, PebbleFragmentNodes).PebbleMemberIDs(9); err != nil {
			return err
		}
		for _, space := range []byte{PebbleNodes, PebbleFragmentNodes} {
			wait, stop := context.WithTimeout(ctx, 20*time.Millisecond)
			err := db.WithView(wait, true, func(w *PebbleView) error {
				s := NewPebbleStore(w, space)
				if space == PebbleNodes {
					return s.Put(*NewRecord(8, nil))
				}
				return s.PutBytes(testIndexKey(9, 8), nil)
			})
			stop()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("phantom in space %d: %v", space, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
