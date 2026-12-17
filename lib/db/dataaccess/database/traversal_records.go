package database

import (
	"context"
	"errors"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

// TraversalRecords keeps the node and edge iterators for one read snapshot.
type TraversalRecords struct {
	nodes *storage.RecordBatchReader
	edges *storage.RecordBatchReader
}

func (db *MetagraphDb) NewTraversalRecords() *TraversalRecords {
	return &TraversalRecords{
		nodes: storage.NewPebbleStore(db.pebbleView, storage.PebbleNodes).NewRecordBatchReader(),
		edges: storage.NewPebbleStore(db.pebbleView, storage.PebbleEdges).NewRecordBatchReader(),
	}
}

func (r *TraversalRecords) Close() error {
	return errors.Join(r.nodes.Close(), r.edges.Close())
}

func (r *TraversalRecords) ReadValidNodeIDs(ctx context.Context, ids []uint64, found map[uint64]bool) error {
	return r.nodes.VisitRecords(ctx, ids, func(record *storage.Record) {
		if entities.ValidateNodeRecord(record) == nil {
			found[record.Id()] = true
		}
	})
}

func (r *TraversalRecords) ReadAdjacentNodes(ctx context.Context, origin graphid.GraphID, incoming bool, ids []uint64, targets map[uint64]graphid.GraphID) error {
	return r.edges.VisitRecords(ctx, ids, func(record *storage.Record) {
		if target, err := entities.AdjacentNodeFromRecord(record, origin, incoming); err == nil {
			targets[record.Id()] = target
		}
	})
}
