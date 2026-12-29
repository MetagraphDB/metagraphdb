package storage

import (
	"bytes"
	"context"
	"errors"

	"github.com/cockroachdb/pebble"
)

// PropertyIndexReady identifies an atomically installed set of indexes.
// Non-query mutations cannot maintain that set. Invalidate it in the same
// batch, under the lock also used by builders and indexed writers.
const indexLayoutSuffix = "/property-index-v1"
const PropertyIndexReady = "mdb/query/property-index/v1/ready"
const PropertyIndexPrefix = "mdb/query/property-index/v1/data/"

func (v *PebbleView) invalidatePropertyIndexes() error {
	if !v.unindexedMutation {
		return nil
	}
	s := NewPebbleStore(v, PebbleMetadata)
	key := []byte(PropertyIndexReady)
	_, err := s.GetBytes(key)
	if errors.Is(err, ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.DeleteBytes(key)
}

// IndexRange serializes even an empty value range with updates of that
// value. A full rebuild holds the root exclusively, while normal writers
// hold the ready marker shared. No metadata namespace scan lock is needed.
func (s *PebbleStore) IndexRange(prefix []byte, visit func([]byte) error) (err error) {
	if s.space != PebbleMetadata || !bytes.HasPrefix(prefix, []byte(PropertyIndexPrefix)) {
		return errors.New("invalid property index range")
	}
	if db := s.DirectDB(); db != nil {
		return db.WithView(context.Background(), false, func(v *PebbleView) error {
			return NewPebbleStore(v, s.space).IndexRange(prefix, visit)
		})
	}
	if s.view.tx != nil {
		if err = s.LockForUpdate(prefix); err != nil {
			return err
		}
	}
	lower := s.physicalKey(prefix)
	it, err := s.view.reader.NewIter(&pebble.IterOptions{LowerBound: lower, UpperBound: nextPrefix(lower)})
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := it.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	for ok := it.First(); ok; ok = it.Next() {
		if err = visit(it.Key()[1:]); err != nil {
			return err
		}
	}
	return it.Error()
}

// InstallPropertyIndexes is called by the builder after writing every link.
// The local format marker is deliberately excluded from graph replication.
func (s *PebbleStore) InstallPropertyIndexes(data []byte) error {
	if s.space != PebbleMetadata || s.view.tx == nil {
		return errors.New("index installation requires a metadata transaction")
	}
	s.view.installsIndex = true
	return s.PutBytes([]byte(PropertyIndexReady), data)
}

// IndexesSynchronized covers only mutations already validated in this batch.
// An independent metering callback cannot certify index maintenance.
func (s *PebbleStore) IndexesSynchronized() { s.view.unindexedMutation = false }
