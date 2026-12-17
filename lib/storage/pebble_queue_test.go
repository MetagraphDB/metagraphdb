package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitForLock(t *testing.T, tx *writeTx) {
	t.Helper()
	waitUntil(t, func() bool {
		tx.table.mu.Lock()
		defer tx.table.mu.Unlock()
		return tx.waiting != nil
	})
}

func TestLockHandoffAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	table := &lockTable{holders: make(map[lockKey]map[*writeTx]lockMode)}
	key := lockKey{entity: 1}
	first := table.begin(ctx)
	if err := first.acquire(key, shared); err != nil {
		t.Fatal(err)
	}
	enqueue := func(ctx context.Context, mode lockMode) (*writeTx, chan error) {
		tx := table.begin(ctx)
		ch := make(chan error, 1)
		go func() { ch <- tx.acquire(key, mode) }()
		waitForLock(t, tx)
		return tx, ch
	}
	wait, stop := context.WithCancel(ctx)
	defer stop()
	writer, wd := enqueue(wait, exclusive)
	reader, rd := enqueue(ctx, shared)
	next, nd := enqueue(ctx, exclusive)
	last, ld := enqueue(ctx, exclusive)
	stop()
	if err := <-wd; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	writer.release()
	if err := <-rd; err != nil {
		t.Fatal(err)
	}
	first.release()
	reader.release()
	if err := <-nd; err != nil {
		t.Fatal(err)
	}
	if len(ld) != 0 {
		t.Fatal("later writer bypassed current holder")
	}
	next.release()
	if err := <-ld; err != nil {
		t.Fatal(err)
	}
	last.release()
	if len(table.queues)+len(table.holders) != 0 {
		t.Fatal("queue leak")
	}
}

func TestLockCycleViaEarlierWaiter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	table := &lockTable{holders: make(map[lockKey]map[*writeTx]lockMode)}
	a, b := lockKey{entity: 1}, lockKey{entity: 2}
	x, y, z := table.begin(ctx), table.begin(ctx), table.begin(ctx)
	if err := x.acquire(a, shared); err != nil {
		t.Fatal(err)
	}
	if err := z.acquire(b, exclusive); err != nil {
		t.Fatal(err)
	}
	yd, zd := make(chan error, 1), make(chan error, 1)
	go func() { yd <- y.acquire(a, exclusive) }()
	waitForLock(t, y)
	go func() { zd <- z.acquire(a, shared) }()
	waitForLock(t, z)
	// z and x are compatible. Only the earlier queued writer y connects
	// them in the cycle x -> z -> y -> x.
	var conflict *ConflictError
	if err := x.acquire(b, exclusive); !errors.As(err, &conflict) {
		t.Fatalf("missing queue cycle: %v", err)
	}
	x.release()
	if err := <-yd; err != nil {
		t.Fatal(err)
	}
	y.release()
	if err := <-zd; err != nil {
		t.Fatal(err)
	}
	z.release()
}

func TestPackedIndexLockGranularity(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			put := func(v *PebbleView, id uint64) error {
				return NewPebbleStore(v, PebbleEdgesFrom).PutBytes(testIndexKey(7, id), []byte{1})
			}
			err = db.WithView(ctx, true, func(v *PebbleView) error {
				if err := put(v, 1); err != nil {
					return err
				}
				if err := db.WithView(ctx, true, func(w *PebbleView) error { return put(w, 1<<16) }); err != nil {
					return err
				}
				short, stop := context.WithTimeout(ctx, 25*time.Millisecond)
				defer stop()
				err := db.WithView(short, true, func(w *PebbleView) error { return put(w, 2) })
				if layout == "blocks" {
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("same physical block: %v", err)
					}
					return nil
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			ids, err := NewPebbleStore(db.DirectView(), PebbleEdgesFrom).PebbleMemberIDs(7)
			want := 3
			if layout == "blocks" {
				want = 2
			}
			if err != nil || len(ids) != want {
				t.Fatalf("got %v, want %d members: %v", ids, want, err)
			}
		})
	}
}
