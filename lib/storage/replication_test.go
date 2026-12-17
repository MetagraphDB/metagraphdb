package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"metagraph-db/lib/config"
)

func replicationOpts(role string) PebbleOptions {
	return PebbleOptions{MachineID: 1, Replication: config.ReplicationConfig{
		Role: role, InstanceID: role, ClusterID: "graph", Epoch: 1, Listen: ":9001", MasterAddress: "localhost:9001",
		LogRetentionBytes: 1 << 24, CAFile: "ca", CertFile: "cert", KeyFile: "key",
	}}
}

func openReplicated(t *testing.T, dir string, opts PebbleOptions) *PebbleDB {
	t.Helper()
	db, err := OpenPebbleWithOptions(dir, "blocks", false, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func replicateWindow(t *testing.T, from, to *Replication, snapshot bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pos := to.Position()
	if !to.Ready() {
		pos.History = ""
	}
	err := from.Export(ctx, pos, func(h Transfer, write func(io.Writer) error) error {
		if snapshot != h.Snapshot {
			return fmt.Errorf("unexpected transfer %+v", h)
		}
		var data bytes.Buffer
		if err := write(&data); err != nil {
			return err
		}
		return to.Receive(ctx, h, &data)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReplicationConcurrentCommitAndRecovery(t *testing.T) {
	mdir, sdir := t.TempDir(), t.TempDir()
	mo, so := replicationOpts(config.Master), replicationOpts(config.Slave)
	master, slave := openReplicated(t, mdir, mo), openReplicated(t, sdir, so)
	ctx := context.Background()
	if _, err := NewPebbleStore(slave.DirectView(), PebbleNodes).recordIDs(); !errors.Is(err, ErrReplicaLoading) {
		t.Fatal(err)
	}
	replicateWindow(t, master.replication, slave.replication, true)
	const n = 160
	var wg sync.WaitGroup
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func(id uint64) {
			defer wg.Done()
			err := master.WithView(ctx, true, func(v *PebbleView) error {
				for _, space := range []byte{PebbleNodes, PebbleMetadata} {
					if err := NewPebbleStore(v, space).Put(*NewRecord(id, []byte{byte(id)})); err != nil {
						return err
					}
				}
				if id%5 == 0 {
					return context.Canceled
				}
				return nil
			})
			if id%5 == 0 && !errors.Is(err, context.Canceled) || id%5 != 0 && err != nil {
				t.Errorf("%d: %v", id, err)
			}
		}(uint64(i))
	}
	wg.Wait()
	if got := master.replication.Position().LSN; got != 128 {
		t.Fatalf("LSN %d", got)
	}
	if err := master.Close(); err != nil {
		t.Fatal(err)
	}
	master = openReplicated(t, mdir, mo)
	replicateWindow(t, master.replication, slave.replication, false)
	if slave.replication.Position().LSN != 64 {
		t.Fatal("expected bounded first window")
	}
	if err := slave.Close(); err != nil {
		t.Fatal(err)
	}
	slave = openReplicated(t, sdir, so)
	replicateWindow(t, master.replication, slave.replication, false)
	if slave.replication.Position().Token() != master.replication.Position().Token() {
		t.Fatal("cursor diverged")
	}
	for i := 1; i <= n; i++ {
		for _, space := range []byte{PebbleNodes, PebbleMetadata} {
			v, err := NewPebbleStore(slave.DirectView(), space).GetBytes(recordKey(uint64(i)))
			if i%5 == 0 {
				if !errors.Is(err, ErrKeyNotFound) {
					t.Fatalf("rollback leaked %d", i)
				}
			} else if err != nil || !bytes.Equal(v, []byte{byte(i)}) {
				t.Fatalf("lost write %d: %v, %v", i, v, err)
			}
		}
	}
}

func TestReplicationRetentionAndPartialSnapshot(t *testing.T) {
	mo, so := replicationOpts(config.Master), replicationOpts(config.Slave)
	mo.Replication.LogRetentionBytes = 1
	dir := t.TempDir()
	m, s := openReplicated(t, t.TempDir(), mo), openReplicated(t, dir, so)
	store := NewPebbleStore(m.DirectView(), PebbleNodes)
	if err := store.Put(*NewRecord(1, []byte("initial"))); err != nil {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, true)
	if err := store.Delete(1); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(*NewRecord(2, bytes.Repeat([]byte{7}, maxGroupBytes+1))); err != nil {
		t.Fatal(err)
	}
	if m.replication.state.Load().First != 3 {
		t.Fatal("journal not pruned")
	}
	err := m.replication.Export(context.Background(), s.replication.Position(), func(h Transfer, write func(io.Writer) error) error {
		if !h.Snapshot {
			t.Fatal("missing snapshot fallback")
		}
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			return err
		}
		buf.Write([]byte{10, 1}) // truncate after a full chunk was flushed
		return s.replication.Receive(context.Background(), h, &buf)
	})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openReplicated(t, dir, so)
	if s.replication.Ready() {
		t.Fatal("partial snapshot exposed on restart")
	}
	if _, err := NewPebbleStore(s.DirectView(), PebbleNodes).Get(2); !errors.Is(err, ErrReplicaLoading) {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, true)
	ids, err := NewPebbleStore(s.DirectView(), PebbleNodes).recordIDs()
	if err != nil || len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("resnapshot %v %v", ids, err)
	}
}

func TestReplicationRejectsInvalidHistoryAndData(t *testing.T) {
	ctx := context.Background()
	m, s := openReplicated(t, t.TempDir(), replicationOpts(config.Master)), openReplicated(t, t.TempDir(), replicationOpts(config.Slave))
	replicateWindow(t, m.replication, s.replication, true)
	r := s.replication
	pos := r.Position()
	h := Transfer{History: pos.History, LSN: 1, Head: 1}
	for _, bad := range [][]byte{nil, {0xff}, {1, 2, 3}, appendMutation(nil, logKey(1), nil, true), append(appendMutation(nil, []byte{PebbleNodes, 1}, []byte("x"), false), 0xff)} {
		if err := r.Receive(ctx, h, bytes.NewReader(bad)); err == nil {
			t.Fatal("accepted bad record")
		}
	}
	if r.Position() != pos {
		t.Fatal("failed apply advanced cursor")
	}
	if ids, err := NewPebbleStore(s.DirectView(), PebbleNodes).recordIDs(); err != nil || len(ids) != 0 {
		t.Fatal("partial batch applied")
	}
	h.LSN = 2
	h.Head = 2
	if err := r.Receive(ctx, h, bytes.NewReader(nil)); !errors.Is(err, ErrHistory) {
		t.Fatal("gap accepted")
	}
	for _, change := range []func(*Position){
		func(p *Position) { p.Cluster = "other" }, func(p *Position) { p.Epoch++ }, func(p *Position) { p.Instance = config.Master },
		func(p *Position) { p.History = "other" }, func(p *Position) { p.Format = "wrong" }, func(p *Position) { p.LSN++ },
	} {
		peer := pos
		change(&peer)
		if err := m.replication.Export(ctx, peer, nil); !errors.Is(err, ErrHistory) {
			t.Fatalf("peer %+v: %v", peer, err)
		}
	}
}

func TestReplicationProtectsDirectory(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenPebble(dir, "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = NewPebbleStore(db.DirectView(), PebbleNodes).Put(*NewRecord(1, []byte{1})); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenPebbleWithOptions(dir, "blocks", false, replicationOpts(config.Slave)); err == nil {
		t.Fatal("accepted non-empty slave")
	}
	m := openReplicated(t, dir, replicationOpts(config.Master))
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, clear := range []bool{true, false} {
		if _, err := OpenPebble(dir, "blocks", clear); err == nil {
			t.Fatal("accepted standalone reopen")
		}
	}
	m = openReplicated(t, dir, replicationOpts(config.Master))
	if !NewPebbleStore(m.DirectView(), PebbleNodes).Has(1) {
		t.Fatal("data lost")
	}
}
