package storage

import (
	"context"
	"errors"
	"slices"
	"testing"

	"metagraph-db/lib/db/graphid"
)

func TestEntityIDKeys(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	const machine = 7
	options := PebbleOptions{EntityKeyMachineID: machine}
	id := func(number graphid.EntityId, machine graphid.MachineId) uint64 {
		return (graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: number, MachineId: machine}).Marshall()
	}
	engine, err := OpenPebbleWithOptions(dir, "blocks", false, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.WithView(ctx, true, func(view *PebbleView) error {
		store := NewPebbleStore(view, PebbleNodes)
		for _, number := range []graphid.EntityId{257, 256, 1, 200_000} {
			if err := store.Put(*NewRecord(id(number, machine), []byte{1})); err != nil {
				return err
			}
		}
		return store.Delete(id(257, machine))
	}); err != nil {
		t.Fatal(err)
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	// A mismatched binary configuration must not reinterpret or clear the data.
	for _, wrong := range []PebbleOptions{{}, {EntityKeyMachineID: machine + 1}} {
		if opened, err := OpenPebbleWithOptions(dir, "blocks", true, wrong); err == nil {
			opened.Close()
			t.Fatalf("opened entity_id keys with incompatible machine ID %d", wrong.EntityKeyMachineID)
		}
	}
	engine, err = OpenPebbleWithOptions(dir, "blocks", false, options)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if err := engine.WithView(ctx, false, func(view *PebbleView) error {
		store := NewPebbleStore(view, PebbleNodes)
		ids, err := store.recordIDs()
		if err != nil || !slices.Equal(ids, []uint64{id(1, machine), id(256, machine), id(200_000, machine)}) {
			t.Fatalf("ordered primary records: %v, %v", ids, err)
		}
		if _, err := store.Get(id(256, machine+1)); !errors.Is(err, ErrKeyNotFound) {
			t.Fatalf("foreign machine lookup: %v", err)
		}
		iter := store.Iter()
		defer iter.Close()
		item, err := iter.SeekAfterEntity(id(1, machine))
		if err != nil {
			t.Fatal(err)
		}
		if raw, ok := item.RecordID(); !ok || raw != id(256, machine) || len(item.key) != 4 {
			t.Fatalf("expected compact key for 256, got %x, %d", item.key, raw)
		}
		var found []uint64
		err = store.VisitRecords(ctx, []uint64{id(200_000, machine), id(1, machine+1), id(256, machine)}, func(record *Record) {
			found = append(found, record.Id())
		})
		if err != nil || !slices.Equal(found, []uint64{id(256, machine), id(200_000, machine)}) {
			t.Fatalf("batch read local IDs: %v, %v", found, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
