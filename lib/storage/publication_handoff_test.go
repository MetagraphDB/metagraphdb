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

// Hold the registered reader outside publication, before its blocking select.
type pausedSnapshotContext struct {
	context.Context
	arrived chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (c *pausedSnapshotContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.arrived); <-c.resume })
	return c.Context.Done()
}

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
			r := &pausedSnapshotContext{Context: outer, arrived: make(chan struct{}), resume: make(chan struct{})}
			resume := sync.OnceFunc(func() { close(r.resume) })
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
				seen <- db.WithView(r, false, func(v *PebbleView) error {
					ids, err := NewPebbleStore(v, PebbleNodes).recordIDs()
					if err == nil && (len(ids) != 1 || ids[0] != 1) {
						return errors.New("wrong boundary")
					}
					return err
				})
			}()
			select {
			case <-r.arrived:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			timed, timing := WithWriteTiming(ctx)
			go write(timed, 2)
			waitUntil(t, func() bool {
				db.publication.Lock()
				defer db.publication.Unlock()
				return db.readersWaiting == 1 && db.commitQueue.Len() == 1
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
				select {
				case err := <-closed:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("Close waited for unclaimed snapshot")
				}
				want = pebble.ErrClosed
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

func TestReadTurnBetweenGroups(t *testing.T) {
	for _, tc := range []struct {
		readers int
		exhaust bool
	}{{1, false}, {4, false}, {32, true}} {
		db := new(PebbleDB)
		w := &queuedCommit{ready: make(chan struct{}), size: 1}
		db.publication.Lock()
		db.commitQueue.PushBack(w)
		db.nextGroupLocked(tc.readers)
		if tc.readers == 1 {
			if db.readTurn != nil || db.pendingSync == nil {
				t.Fatal("delayed light load")
			}
		} else {
			if db.readTurn == nil || db.pendingSync != nil || db.readSlots != min(tc.readers*16, 256) {
				t.Fatal("no bounded read interval")
			}
			if tc.exhaust {
				db.finishReadTurnLocked()
				if db.pendingSync == nil {
					t.Fatal("no admission after read quota")
				}
			}
		}
		db.publication.Unlock()
		select {
		case <-w.ready:
		case <-time.After(5 * time.Second):
			t.Fatal("no admission without further readers")
		}
	}
}
