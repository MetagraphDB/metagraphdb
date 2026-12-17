package storage

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"math/bits"
	"slices"

	"github.com/cockroachdb/pebble"
)

func (v *PebbleView) IsSnapshot() bool {
	_, ok := v.reader.(*pebble.Snapshot)
	return ok
}

// SortRecordIDs sorts record IDs in physical Pebble key order.
func SortRecordIDs(ids []uint64) {
	slices.SortFunc(ids, func(a, b uint64) int {
		return cmp.Compare(bits.ReverseBytes64(a), bits.ReverseBytes64(b))
	})
}

// VisitRecords reads existing records from one namespace in physical key order.
// It reorders ids in place. The record and its bytes are valid only during visit.
func (s *PebbleStore) VisitRecords(ctx context.Context, ids []uint64, visit func(*Record)) (err error) {
	reader := s.NewRecordBatchReader()
	defer func() { err = errors.Join(err, reader.Close()) }()
	return reader.VisitRecords(ctx, ids, visit)
}

// RecordBatchReader reuses one iterator for consecutive batches in a view.
// A caller that reuses it across batches must hold a snapshot for the reads.
type RecordBatchReader struct {
	store *PebbleStore
	iter  *viewIterator
}

func (s *PebbleStore) NewRecordBatchReader() *RecordBatchReader {
	return &RecordBatchReader{store: s}
}

func (r *RecordBatchReader) Close() error {
	if r.iter == nil {
		return nil
	}
	err := r.iter.Close()
	r.iter = nil
	return err
}

// VisitRecords reorders ids in place, like PebbleStore.VisitRecords.
func (r *RecordBatchReader) VisitRecords(ctx context.Context, ids []uint64, visit func(*Record)) (err error) {
	if err = ctx.Err(); err != nil || len(ids) == 0 {
		return err
	}
	keys := r.store.entityKeys()
	if keys.enabled() {
		slices.Sort(ids)
	} else {
		SortRecordIDs(ids)
	}

	if r.iter == nil {
		r.iter, err = r.store.pebbleIter(nil)
		if err != nil {
			return err
		}
	}
	it := r.iter

	var physical [9]byte
	physical[0] = r.store.space
	var record Record
	first := true
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 && id == ids[i-1] {
			continue
		}
		key, local := keys.appendKey(physical[:1], id)
		if !local {
			continue
		}
		if first || !it.Valid() || bytes.Compare(it.Key(), key) < 0 {
			if !it.SeekGE(key) {
				return it.Error()
			}
		}
		first = false
		if !bytes.Equal(it.Key(), key) {
			continue
		}
		value, err := it.ValueAndErr()
		if err != nil {
			return err
		}
		record = Record{id: id, data: value}
		visit(&record)
	}
	return nil
}
