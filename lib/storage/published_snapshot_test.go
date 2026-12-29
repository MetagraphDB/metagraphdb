package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/cockroachdb/pebble/vfs"

	"metagraph-db/lib/config"
)

// One group member already returned from Pebble. Only the group's final
// boundary determines what can be acknowledged and read.
func TestPublishedSnapshotPartialCommit(t *testing.T) {
	for _, outcome := range []string{"commit", "cancel", "error"} {
		t.Run(outcome, func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), "keys", false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			g := &publicationGroup{done: make(chan struct{})}
			db.pendingSync, db.committing = g, 2
			store := NewPebbleStore(db.DirectView(), PebbleNodes)
			put := func(id uint64) {
				t.Helper()
				if err := db.handle.Set(store.physicalKey(recordKey(id)), []byte("v"), pebble.Sync); err != nil {
					t.Fatal(err)
				}
			}
			put(1)
			first := make(chan error, 1)
			go func() { first <- db.finishCommit(g, nil, true, nil) }()
			waitUntil(t, func() bool {
				db.publication.RLock()
				defer db.publication.RUnlock()
				return db.committing == 1
			})
			select {
			case <-first:
				t.Fatal("partial ACK before group publication")
			default:
			}
			if _, err := store.Get(1); !errors.Is(err, ErrKeyNotFound) {
				t.Fatal("partial group visible", err)
			}
			var lastErr, groupErr error
			switch outcome {
			case "commit":
				put(2)
			case "cancel":
				lastErr = context.Canceled
			case "error":
				lastErr = errors.New("injected sync error")
				groupErr = lastErr
			}
			if err := db.finishCommit(g, nil, outcome != "cancel", lastErr); !errors.Is(err, lastErr) {
				t.Fatal(err)
			}
			if err := <-first; !errors.Is(err, groupErr) {
				t.Fatal(err)
			}
			if _, err := store.Get(1); !errors.Is(err, groupErr) {
				t.Fatal("read after publication", err)
			}
			if outcome == "commit" && !store.Has(2) || outcome == "cancel" && store.Has(2) {
				t.Fatal("wrong final group")
			}
		})
	}
}

func TestPublishedSnapshotReplicaApply(t *testing.T) {
	m := openReplicated(t, t.TempDir(), replicationOpts(config.Master))
	var armed atomic.Bool
	stalled, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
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
	s := newPebbleDB(h, false)
	defer s.Close()
	defer unblock()
	if err := s.openReplication(replicationOpts(config.Slave), "blocks", false); err != nil {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := NewPebbleStore(m.DirectView(), PebbleNodes).Put(*NewRecord(1, []byte("value"))); err != nil {
		t.Fatal(err)
	}
	pos := m.replication.Position()
	token := pos.Token()
	armed.Store(true)
	done := make(chan error, 1)
	go func() {
		done <- m.replication.Export(ctx, s.replication.Position(), func(header Transfer, write func(io.Writer) error) error {
			var data bytes.Buffer
			if err := write(&data); err != nil {
				return err
			}
			return s.replication.Receive(ctx, header, &data)
		})
	}()
	select {
	case <-stalled:
	case err := <-done:
		t.Fatal("missed WAL barrier", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	check := func(v *PebbleView, lsn uint64) {
		t.Helper()
		state, err := readReplicaState(v.reader)
		if err != nil || state.LSN != lsn || state.History != pos.History || !state.Ready {
			t.Fatalf("snapshot state %+v %v", state, err)
		}
		if NewPebbleStore(v, PebbleNodes).Has(1) != (lsn == 1) {
			t.Fatal("data and cursor disagree")
		}
	}
	err = s.WithView(ctx, false, func(old *PebbleView) error {
		check(old, 0)
		if s.replication.Position().LSN != 0 {
			t.Fatal("early position")
		}
		short, stop := context.WithTimeout(ctx, 20*time.Millisecond)
		defer stop()
		if err := s.replication.Wait(short, token); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("early causal read %v", err)
		}
		unblock()
		if err := s.replication.Wait(ctx, token); err != nil {
			return err
		}
		if err := s.WithView(ctx, false, func(v *PebbleView) error { check(v, 1); return nil }); err != nil {
			return err
		}
		check(old, 0)
		return <-done
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPublishedSnapshotIteratorLifetime(t *testing.T) {
	db, err := OpenPebble(t.TempDir(), "keys", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewPebbleStore(db.DirectView(), PebbleNodes)
	if err := store.Put(*NewRecord(1, []byte("v"))); err != nil {
		t.Fatal(err)
	}
	old := db.published
	it, err := store.pebbleIter(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(1); err != nil {
		t.Fatal(err)
	}
	if old == db.published || old.refs.Load() != 1 || !it.First() || string(it.Value()) != "v" || store.Has(1) {
		t.Error("wrong generation")
	}
	if err := it.Close(); err != nil || old.refs.Load() != 0 {
		t.Fatal(err, old.refs.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := db.WithView(ctx, false, func(*PebbleView) error { t.Fatal("accepted canceled request"); return nil }); !errors.Is(err, context.Canceled) || db.published.refs.Load() != 1 {
		t.Fatal(err)
	}
}

// Cancellation after admission but before copying must skip only that
// transaction. This also covers cancellation of the elected group leader.
func TestCombinedCommitCancellation(t *testing.T) {
	db, err := OpenPebble(t.TempDir(), "keys", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewPebbleStore(db.DirectView(), PebbleNodes)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for i, ctx := range []context.Context{canceled, context.Background(), canceled} {
		b := db.handle.NewIndexedBatch()
		defer b.Close()
		if err := b.Set(store.physicalKey(recordKey(uint64(i+1))), []byte("v"), nil); err != nil {
			t.Fatal(err)
		}
		db.commitQueue.PushBack(&queuedCommit{ready: make(chan struct{}), batch: b, ctx: ctx, size: b.Len()})
	}
	leader := db.commitQueue.Front().Value.(*queuedCommit)
	db.startCommitGroup()
	c := leader.combined
	if c == nil || len(c.members) != 3 {
		t.Fatal("missing small group")
	}
	db.commitSmallGroup(db.pendingSync, c, nil)
	for i, w := range c.members {
		if err := w.waitCombined(nil); !errors.Is(err, w.ctx.Err()) {
			t.Fatal(i, err)
		}
		if store.Has(uint64(i+1)) != (i == 1) {
			t.Fatalf("wrong visibility for %d", i)
		}
	}
}

// Delaying export after the header must not pair the pinned LSN with
// records from a later version, or hold the master's publication lock.
func TestPublishedExportDuringCommit(t *testing.T) {
	m := openReplicated(t, t.TempDir(), replicationOpts(config.Master))
	s := openReplicated(t, t.TempDir(), replicationOpts(config.Slave))
	nodes := NewPebbleStore(m.DirectView(), PebbleNodes)
	if err := nodes.Put(*NewRecord(1, []byte("old"))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := m.replication.Export(ctx, s.replication.Position(), func(h Transfer, write func(io.Writer) error) error {
		if h.LSN != 1 || !h.Snapshot {
			t.Fatalf("unexpected header %+v", h)
		}
		done := make(chan error, 1)
		go func() { done <- nodes.Put(*NewRecord(1, []byte("new"))) }()
		select {
		case err := <-done:
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			return err
		}
		return s.replication.Receive(ctx, h, &buf)
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string, lsn uint64) {
		t.Helper()
		value, err := NewPebbleStore(s.DirectView(), PebbleNodes).GetBytes(recordKey(1))
		if err != nil || string(value) != want || s.replication.Position().LSN != lsn {
			t.Fatalf("value %q pos %v err %v", value, s.replication.Position(), err)
		}
	}
	check("old", 1)
	replicateWindow(t, m.replication, s.replication, false)
	check("new", 2)
}
