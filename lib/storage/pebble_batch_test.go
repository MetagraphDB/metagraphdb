package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestVisitRecordsUsesSnapshot(t *testing.T) {
	db, err := OpenPebble(t.TempDir(), "blocks", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	write := func(update func(*PebbleStore) error) error {
		return db.WithView(ctx, true, func(view *PebbleView) error {
			return update(NewPebbleStore(view, PebbleNodes))
		})
	}
	if err := write(func(nodes *PebbleStore) error {
		for _, id := range []uint64{1, 256, 257} {
			if err := nodes.Put(*NewRecord(id, []byte{7})); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	err = db.WithView(ctx, false, func(view *PebbleView) error {
		if err := write(func(nodes *PebbleStore) error {
			if err := nodes.Delete(257); err != nil {
				return err
			}
			return nodes.Put(*NewRecord(2, []byte{8}))
		}); err != nil {
			return err
		}
		var ids []uint64
		err := NewPebbleStore(view, PebbleNodes).VisitRecords(ctx, []uint64{257, 7, 1, 2, 256, 257}, func(record *Record) {
			ids = append(ids, record.Id())
			if got := record.Data(); !reflect.DeepEqual(got, []byte{7}) {
				t.Errorf("unexpected value for %d: %v", record.Id(), got)
			}
		})
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(ids, []uint64{256, 1, 257}) {
			t.Fatalf("got ids %v", ids)
		}

		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		err = NewPebbleStore(view, PebbleNodes).VisitRecords(cancelled, []uint64{1}, func(*Record) {
			t.Error("visited record after cancellation")
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
