package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"metagraph-db/lib/config"
)

func TestEncodeOnlyFinalPhysicalMutations(t *testing.T) {
	db := openReplicated(t, t.TempDir(), replicationOpts(config.Master))
	b := db.handle.NewBatch()
	defer b.Close()
	a, c := []byte{PebbleNodes, 0}, []byte{PebbleNodes, 0, 0}
	for i := range 256 {
		if err := b.Set(a, []byte{byte(i)}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Set(c, []byte{7}, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(a, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(c, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(c, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := db.replication.encodeBatch(b)
	want := appendMutation(appendMutation(nil, a, nil, true), c, nil, false)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("encoded %x want %x, %v", got, want, err)
	}
	// Validation still rejects invalid mutations that become unreachable.
	for _, bad := range []func() error{
		func() error { return b.Merge(a, []byte{1}, nil) },
		func() error { return b.Set(logKey(42), []byte{1}, nil) },
	} {
		b.Reset()
		if err := bad(); err != nil {
			t.Fatal(err)
		}
		if err := b.Set(a, []byte{2}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := db.replication.encodeBatch(b); !errors.Is(err, ErrBadReplicationData) {
			t.Fatal(err)
		}
	}
}

func TestReplicationLastMutationPerLSN(t *testing.T) {
	m := openReplicated(t, t.TempDir(), replicationOpts(config.Master))
	s := openReplicated(t, t.TempDir(), replicationOpts(config.Slave))
	replicateWindow(t, m.replication, s.replication, true)
	key := []byte("k")
	for i := range 3 {
		err := m.WithView(context.Background(), true, func(v *PebbleView) error {
			store := NewPebbleStore(v, PebbleMetadata)
			for k := range 256 {
				if err := store.PutBytes(key, []byte{byte(k)}); err != nil {
					return err
				}
			}
			if i == 1 {
				return store.DeleteBytes(key)
			}
			return store.PutBytes(key, []byte{byte(i)})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := m.replication.Export(context.Background(), s.replication.Position(), func(h Transfer, write func(io.Writer) error) error {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			return err
		}
		if buf.Len() > 5 {
			t.Fatalf("redundant mutations in %d bytes", buf.Len())
		}
		if err := s.replication.Receive(context.Background(), h, &buf); err != nil {
			return err
		}
		value, err := NewPebbleStore(s.DirectView(), PebbleMetadata).GetBytes(key)
		if h.LSN == 2 {
			if !errors.Is(err, ErrKeyNotFound) {
				t.Fatal("deleted key remained visible")
			}
		} else if err != nil || !bytes.Equal(value, []byte{byte(h.LSN - 1)}) {
			t.Fatalf("lsn=%d value=%x err=%v", h.LSN, value, err)
		}
		return nil
	})
	if err != nil || s.replication.Position().LSN != 3 {
		t.Fatalf("replication %v, %v", s.replication.Position(), err)
	}
}

func TestAttributeDeltaFormat(t *testing.T) {
	mo, so := replicationOpts(config.Master), replicationOpts(config.Slave)
	mo.Replication.AttributeDeltas, so.Replication.AttributeDeltas = true, true
	dir := t.TempDir()
	m, s := openReplicated(t, dir, mo), openReplicated(t, t.TempDir(), so)
	ctx := context.Background()
	legacy := openReplicated(t, t.TempDir(), replicationOpts(config.Slave))
	if err := m.replication.Export(ctx, legacy.replication.Position(), nil); !errors.Is(err, ErrHistory) {
		t.Fatalf("v1 peer %v", err)
	}
	value := bytes.Repeat([]byte("x"), 60000)
	store := NewPebbleStore(m.DirectView(), PebbleAttributes)
	if err := store.Put(*NewRecord(1, value)); err != nil {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, true)
	value[10] = 7
	timed, timing := WithWriteTiming(ctx)
	if err := m.WithView(timed, true, func(v *PebbleView) error {
		return NewPebbleStore(v, PebbleAttributes).Put(*NewRecord(1, value))
	}); err != nil {
		t.Fatal(err)
	}
	if timing.AdmissionWait <= 0 || timing.Publication < timing.AdmissionWait {
		t.Fatalf("timing %+v", timing)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if old, err := OpenPebbleWithOptions(dir, "blocks", false, replicationOpts(config.Master)); err == nil {
		old.Close()
		t.Fatal("v2 opened as v1")
	}
	m = openReplicated(t, dir, mo)
	err := m.replication.Export(ctx, s.replication.Position(), func(h Transfer, write func(io.Writer) error) error {
		var b bytes.Buffer
		if err := write(&b); err != nil {
			return err
		}
		if h.Snapshot || b.Len() > 100 {
			t.Fatalf("want compact incremental record, got %d", b.Len())
		}
		data := b.Bytes()
		for _, bad := range [][]byte{bytes.Clone(data[:len(data)-1]), bytes.Clone(data)} {
			bad[len(bad)-1] ^= 1
			if err := s.replication.Receive(ctx, h, bytes.NewReader(bad)); err == nil || s.replication.Position().LSN != 1 {
				t.Fatal("partial or corrupt update advanced LSN")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, false)
	read := NewPebbleStore(s.DirectView(), PebbleAttributes)
	check := func() {
		t.Helper()
		got, err := read.GetBytes(recordKey(1))
		if err != nil || !bytes.Equal(value, got) {
			t.Fatalf("attribute mismatch %v", err)
		}
	}
	check()
	value[len(value)-1]++
	if err := NewPebbleStore(m.DirectView(), PebbleAttributes).Put(*NewRecord(1, value)); err != nil {
		t.Fatal(err)
	}
	replicateWindow(t, m.replication, s.replication, false)
	check()
}
