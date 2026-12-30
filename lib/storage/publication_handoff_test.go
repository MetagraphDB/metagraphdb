package storage

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/cockroachdb/pebble/vfs"
)

func TestPublicationHandoffDoesNotRequireReader(t *testing.T) {
	for _, test := range []string{"claim", "cancel", "close"} {
		t.Run(test, func(t *testing.T) {
			var armed atomic.Bool
			stalled, release := make(chan struct{}), make(chan struct{})
			fs := walSyncFS{FS: vfs.NewMem(), beforeSync: func() error {
				if armed.CompareAndSwap(true, false) {
					close(stalled)
					<-release
				}
				return nil
			}}
			h, err := pebble.Open("db", &pebble.Options{FS: fs})
			if err != nil {
				t.Fatal(err)
			}
			db := newPebbleDB(h, false)
			defer db.Close()
			unstall := sync.OnceFunc(func() { close(release) })
			defer unstall()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			outer, stop := context.WithCancel(ctx)
			defer stop()
			arrived, proceed := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(proceed) })
			defer resume()
			done := make(chan error, 2)
			write := func(c context.Context, id uint64) {
				done <- db.WithView(c, true, func(v *PebbleView) error {
					return NewPebbleStore(v, PebbleNodes).Put(*NewRecord(id, []byte{1}))
				})
			}
			armed.Store(true)
			go write(ctx, 1)
			select {
			case <-stalled:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			seen := make(chan error, 1)
			go func() {
				seen <- db.WithView(outer, false, func(v *PebbleView) error {
					close(arrived)
					select {
					case <-outer.Done():
						return outer.Err()
					case <-proceed:
					}
					if err := outer.Err(); err != nil {
						return err
					}
					ids, err := NewPebbleStore(v, PebbleNodes).recordIDs()
					if err == nil && len(ids) != 0 {
						return errors.New("wrong boundary")
					}
					return err
				})
			}()
			select {
			case <-arrived:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			timed, timing := WithWriteTiming(ctx)
			go write(timed, 2)
			waitUntil(t, func() bool {
				db.publication.Lock()
				defer db.publication.Unlock()
				return db.commitQueue.Len() == 1
			})
			unstall()
			for range 2 {
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("reader blocked next writer")
				}
			}
			if timing.Attempts != 1 || timing.StorageTotal < timing.Execute+timing.Finalize+timing.Publication+timing.Release || timing.AdmissionWait <= 0 || timing.Publication < timing.AdmissionWait || timing.ReleaseWait > timing.Release {
				t.Fatalf("invalid phase timings %+v", timing)
			}
			if err := db.WithView(ctx, false, func(v *PebbleView) error {
				ids, err := NewPebbleStore(v, PebbleNodes).recordIDs()
				if err == nil && len(ids) != 2 {
					return errors.New("lost acknowledged write")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			var want error
			switch test {
			case "cancel":
				stop()
				want = context.Canceled
			case "close":
				closed := make(chan error, 1)
				go func() { closed <- db.Close() }()
				waitUntil(t, db.closed.Load)
				if err := db.WithView(ctx, false, func(*PebbleView) error { return nil }); !errors.Is(err, pebble.ErrClosed) {
					t.Fatal("admitted read during Close", err)
				}
				select {
				case <-closed:
					t.Fatal("closed while reader still active")
				default:
				}
				resume()
				select {
				case err := <-closed:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("Close stuck after last reader")
				}
			}
			resume()
			if err := <-seen; !errors.Is(err, want) {
				t.Fatalf("reader %v, want %v", err, want)
			}
		})
	}
}

func TestCommitGroupByteLimit(t *testing.T) {
	db := new(PebbleDB)
	for _, size := range []int{1, maxGroupBytes - 1, 1, maxGroupBytes + 1, 1} {
		db.commitQueue.PushBack(&queuedCommit{ready: make(chan struct{}), size: size})
	}
	for _, n := range []int{2, 1, 1, 1} {
		db.startCommitGroup()
		if db.committing != n {
			t.Fatalf("admitted %d, want %d", db.committing, n)
		}
		db.committing = 0
		db.pendingSync = nil
	}
	if db.commitQueue.Len() != 0 {
		t.Fatal("lost FIFO handoff")
	}
}

func TestLargeReleaseTransfersAllLocks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	table := lockTable{holders: make(map[lockKey]map[*writeTx]lockMode)}
	owner := table.begin(ctx)
	for k := range 4096 {
		if err := owner.acquire(lockKey{entity: uint64(k)}, shared); err != nil {
			t.Fatal(err)
		}
	}
	var waiters sync.WaitGroup
	for i := range 8 {
		tx := table.begin(ctx)
		waiters.Add(1)
		go func() {
			defer waiters.Done()
			defer tx.release()
			if err := tx.acquire(lockKey{entity: uint64(i * 512)}, exclusive); err != nil {
				t.Error(err)
			}
		}()
		waitForLock(t, tx)
	}
	owner.release()
	waiters.Wait()
	if len(table.queues)+len(table.holders) != 0 {
		t.Fatal("leftover lock state")
	}
}
