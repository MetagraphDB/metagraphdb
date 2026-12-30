package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/cockroachdb/pebble/vfs"

	"metagraph-db/lib/config"
)

func TestPebbleSnapshotDuringWAL(t *testing.T) {
	t.Run("standalone", func(t *testing.T) { testSnapshotDuringWAL(t, false) })
	t.Run("replication", func(t *testing.T) { testSnapshotDuringWAL(t, true) })
}

func testSnapshotDuringWAL(t *testing.T, replicated bool) {
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	var releaseOnce sync.Once
	releaseSync := func() { releaseOnce.Do(func() { close(release) }) }
	fs := walSyncFS{FS: vfs.NewMem(), beforeSync: func() error {
		if armed.CompareAndSwap(true, false) {
			close(started)
			<-release
		}
		return nil
	}}
	handle, err := pebble.Open("db", &pebble.Options{FS: fs})
	if err != nil {
		t.Fatal(err)
	}
	db := newPebbleDB(handle, false)
	defer db.Close()
	defer releaseSync()
	if replicated {
		if err := db.openReplication(replicationOpts(config.Master), "keys", false); err != nil {
			t.Fatal(err)
		}
	}
	err = db.WithView(ctx, false, func(old *PebbleView) error {
		writeDone := make(chan error, 1)
		armed.Store(true)
		go func() {
			writeDone <- db.WithView(ctx, true, func(view *PebbleView) error {
				return NewPebbleStore(view, PebbleNodes).PutBytes([]byte("key"), []byte("value"))
			})
		}()
		defer func() {
			releaseSync()
			if err := <-writeDone; err != nil {
				t.Error(err)
			}
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("WAL did not reach the sync gate")
		}
		if replicated && db.replication.Position().LSN != 0 {
			t.Fatal("published unsynced position")
		}
		// Even a new reader sees the previous durable generation without
		// waiting for this writer. Existing readers share the same snapshot.
		got := db.WithView(ctx, false, func(v *PebbleView) error {
			if v.reader != old.reader || !v.IsSnapshot() {
				t.Fatal("snapshot changed before publication")
			}
			if _, err := NewPebbleStore(v, PebbleNodes).GetBytes([]byte("key")); !errors.Is(err, ErrKeyNotFound) {
				t.Fatal("read an unsynced key", err)
			}
			return nil
		})
		if got != nil {
			t.Fatal(got)
		}
		// Independent work can start during a sync. A canceled second
		// commit must not replace the first writer's publication barrier.
		wait, stop := context.WithTimeout(ctx, 25*time.Millisecond)
		defer stop()
		prepared := false
		err := db.WithView(wait, true, func(v *PebbleView) error {
			prepared = true
			return NewPebbleStore(v, PebbleNodes).PutBytes([]byte("other"), []byte("discard"))
		})
		if !prepared || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("second writer: prepared %v, error %v", prepared, err)
		}
		if _, err := NewPebbleStore(old, PebbleNodes).GetBytes([]byte("key")); !errors.Is(err, ErrKeyNotFound) {
			t.Errorf("old snapshot changed while WAL sync was pending: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithView(ctx, false, func(view *PebbleView) error {
		if NewPebbleStore(view, PebbleNodes).HasBytes([]byte("other")) {
			t.Error("canceled second commit became visible")
		}
		value, err := NewPebbleStore(view, PebbleNodes).GetBytes([]byte("key"))
		if !bytes.Equal(value, []byte("value")) {
			t.Errorf("snapshot after sync read %q, want value", value)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if replicated && db.replication.Position().LSN != 1 {
		t.Fatal("canceled write advanced position")
	}
}

func TestPebbleFatalWALSync(t *testing.T) {
	const child = "METAGRAPH_TEST_FATAL_WAL"
	if os.Getenv(child) == "1" {
		var armed atomic.Bool
		fs := walSyncFS{FS: vfs.NewMem(), beforeSync: func() error {
			if armed.CompareAndSwap(true, false) {
				return errors.New("injected WAL sync failure")
			}
			return nil
		}}
		handle, err := pebble.Open("db", &pebble.Options{FS: fs})
		if err != nil {
			t.Fatal(err)
		}
		db := newPebbleDB(handle, false)
		armed.Store(true)
		_ = db.WithView(context.Background(), true, func(view *PebbleView) error {
			return NewPebbleStore(view, PebbleNodes).PutBytes([]byte("key"), []byte("value"))
		})
		t.Fatal("WAL failure returned instead of stopping Pebble")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPebbleFatalWALSync$")
	cmd.Env = append(os.Environ(), child+"=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "fatal commit error: injected WAL sync failure") {
		t.Fatalf("expected Pebble to terminate on WAL failure: %v\n%s", err, out)
	}
}

type walSyncFS struct {
	vfs.FS
	beforeSync func() error
}

func (fs walSyncFS) Create(path string) (vfs.File, error) {
	file, err := fs.FS.Create(path)
	if err != nil || filepath.Ext(path) != ".log" {
		return file, err
	}
	return walSyncFile{File: file, beforeSync: fs.beforeSync}, nil
}

type walSyncFile struct {
	vfs.File
	beforeSync func() error
}

func (file walSyncFile) Sync() error {
	if err := file.beforeSync(); err != nil {
		return err
	}
	return file.File.Sync()
}

func (file walSyncFile) SyncData() error {
	if err := file.beforeSync(); err != nil {
		return err
	}
	return file.File.SyncData()
}

func TestPebbleVisitMemberIDsStopsOnCallback(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, err := OpenPebble(t.TempDir(), layout, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			err = db.WithView(context.Background(), true, func(view *PebbleView) error {
				store := NewPebbleStore(view, PebbleFragmentNodes)
				for _, id := range []uint64{1, 2, 65536} {
					if err := store.PutBytes(testIndexKey(19, id), []byte{1}); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			stop := errors.New("stop visiting")
			var seen []uint64
			err = db.WithView(context.Background(), false, func(view *PebbleView) error {
				return NewPebbleStore(view, PebbleFragmentNodes).VisitMemberIDs(19, func(id uint64) error {
					seen = append(seen, id)
					return stop
				})
			})
			if !errors.Is(err, stop) || len(seen) != 1 || seen[0] != 1 {
				t.Fatalf("visit: got %v, %v, want one member and callback error", seen, err)
			}
		})
	}
}
