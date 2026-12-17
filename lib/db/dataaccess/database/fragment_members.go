package database

import (
	"context"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// ReadMemberRecordPrefix sorts the distinct member IDs in physical key order
// and returns the length of the valid prefix before any missing or invalid record.
// When assignments is non-nil, it must have room for one entry per ID.
func (db *MetagraphDb) ReadMemberRecordPrefix(ctx context.Context, kind graphid.EntityType, ids []uint64, assignments []graphid.GraphID) (int, error) {
	if assignments != nil && len(assignments) < len(ids) {
		return 0, fmt.Errorf("member assignments buffer has room for %d IDs, need %d", len(assignments), len(ids))
	}
	var space byte
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		space = storage.PebbleNodes
	case graphid.ENTITY_TYPE_EDGE:
		space = storage.PebbleEdges
	default:
		return 0, fmt.Errorf("invalid member kind %d", kind)
	}
	store := storage.NewPebbleStore(db.pebbleView, space)
	valid := 0
	err := store.VisitRecords(ctx, ids, func(record *storage.Record) {
		// VisitRecords skips missing records and visits the rest in the sorted
		// order. Keep the first gap, but finish the batch to surface storage errors.
		if record.Id() != ids[valid] {
			return
		}
		fragment, err := entities.AssignedFragmentFromRecord(record, kind)
		if err != nil {
			return
		}
		if assignments != nil {
			assignments[valid] = fragment
		}
		valid++
	})
	return valid, err
}
