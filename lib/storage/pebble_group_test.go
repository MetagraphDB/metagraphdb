package storage

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/cockroachdb/pebble/vfs"
)

func waitUntil(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for concurrent operation")
		}
		time.Sleep(time.Millisecond)
	}
}

// Stop a single commit, line up a group behind it, then stall the group's
// first WAL sync. The raw engine sees the group before our readers may.
func TestGroupCommitVisibility(t *testing.T) {
	t.Run("combined", func(t *testing.T) { testGroupCommitVisibility(t, 1) })
	t.Run("independent", func(t *testing.T) { testGroupCommitVisibility(t, 1024) })
}

func testGroupCommitVisibility(t *testing.T, size int) {
	const n = 10
	var armed atomic.Bool
	var calls atomic.Int32
	first, group := make(chan struct{}), make(chan struct{})
	openFirst := sync.OnceFunc(func() { close(first) })
	openGroup := sync.OnceFunc(func() { close(group) })
	fs := walSyncFS{FS: vfs.NewMem(), beforeSync: func() error {
		if armed.Load() {
			switch calls.Add(1) {
			case 1:
				<-first
			case 2:
				<-group
			}
		}
		return nil
	}}
	h, err := pebble.Open("db", &pebble.Options{FS: fs})
	if err != nil {
		t.Fatal(err)
	}
	db := newPebbleDB(h, false)
	defer db.Close()
	defer openFirst()
	defer openGroup()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	armed.Store(true)
	done := make(chan error, n+1)
	write := func(id uint64) {
		done <- db.WithView(ctx, true, func(v *PebbleView) error {
			return NewPebbleStore(v, PebbleNodes).Put(*NewRecord(id, make([]byte, size)))
		})
	}
	go write(1)
	waitUntil(t, func() bool { return calls.Load() == 1 })
	for i := range n {
		go write(uint64(2 + i))
	}
	check := func(want int) {
		t.Helper()
		err := db.WithView(ctx, false, func(v *PebbleView) error {
			ids, err := NewPebbleStore(v, PebbleNodes).recordIDs()
			if len(ids) != want || (want == 1 && ids[0] != 1) {
				t.Fatalf("durable records %v, want %d", ids, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool {
		db.publication.Lock()
		defer db.publication.Unlock()
		return db.commitQueue.Len() == n
	})
	check(0)
	openFirst()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		if calls.Load() != 2 {
			return false
		}
		it, err := h.NewIter(&pebble.IterOptions{LowerBound: []byte{PebbleNodes}, UpperBound: []byte{PebbleEdges}})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for ok := it.First(); ok; ok = it.Next() {
			count++
		}
		if err := it.Close(); err != nil {
			t.Fatal(err)
		}
		return count == n+1
	})
	if len(done) != 0 {
		t.Fatal("commit acknowledged before sync")
	}
	// The first group's ACK is visible. The next group is already in
	// Pebble's memtable, but even fresh reads must exclude all of it.
	check(1)
	openGroup()
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		check(n + 1)
	}
	armed.Store(false)
	if size == 1 && calls.Load() != 2 {
		t.Fatalf("expected one combined sync after the first commit, got %d", calls.Load())
	}
	if calls.Load() >= n+1 {
		t.Fatalf("no grouped syncs: %d", calls.Load())
	}
	t.Logf("%d commits, %d WAL syncs", n+1, calls.Load())
	ids, err := NewPebbleStore(db.DirectView(), PebbleNodes).recordIDs()
	if err != nil || len(ids) != n+1 {
		t.Fatalf("after sync: %v %v", ids, err)
	}
}
