package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
)

func TestIDReservationCommitRollbackAndRestart(t *testing.T) {
	cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}}
	open := func() *MetagraphDb {
		db, err := NewMetagraphDB(cfg)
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db := open()
	const kind = graphid.ENTITY_TYPE_NODE
	counter := &db.counters[kind]
	next := func(request *MetagraphDb, want uint64) {
		t.Helper()
		id, err := request.GetNewAutoIncGraphId(kind)
		if err != nil || uint64(id.EntityId) != want {
			t.Fatalf("got %v, want %d: %v", id, want, err)
		}
	}
	check := func(want uint64) {
		t.Helper()
		onDisk, err := db.Metastore.Retrieve(counter.key)
		if err != nil || onDisk != want || counter.reserved.Load() != want {
			t.Fatalf("disk=%v memory=%v want=%d: %v", onDisk, counter.reserved.Load(), want, err)
		}
	}
	next(db, 1)
	check(idReservationSize)
	// A covered allocation must not wait for the per-kind metadata lock.
	err := db.WithStorageRequest(ctx, true, func(holder *MetagraphDb) error {
		if err := holder.Metastore.LockForUpdate(counter.key); err != nil {
			return err
		}
		return db.WithStorageRequest(ctx, true, func(w *MetagraphDb) error {
			for i := uint64(2); i <= idReservationSize; i++ {
				next(w, i)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	check(idReservationSize)
	// Cancel after a replacement marker has been staged. The in-memory
	// reservation must never get ahead of the WAL.
	wait, stop := context.WithCancel(ctx)
	defer stop()
	err = db.WithStorageRequest(wait, true, func(w *MetagraphDb) error {
		next(w, idReservationSize+1)
		if err := w.persistCounters(); err != nil {
			return err
		}
		stop()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	check(idReservationSize)
	next(db, idReservationSize+2)
	check(2*idReservationSize + 1)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	next(db, 2*idReservationSize+2)
}

func TestIDReservationAtUpperLimit(t *testing.T) {
	db, err := NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "keys", MachineID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &db.counters[graphid.ENTITY_TYPE_EDGE]
	c.last.Store(uint64(graphid.MaxEntityId) - 2)
	id, err := db.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_EDGE)
	if err != nil || id.EntityId != graphid.MaxEntityId-1 || c.reserved.Load() != uint64(id.EntityId) {
		t.Fatalf("id=%v reserved=%d err=%v", id, c.reserved.Load(), err)
	}
	if _, err := db.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_EDGE); err == nil {
		t.Fatal("wrapped ID")
	}
}
