package repositories

import (
	"context"
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

type EdgeRepository struct {
	graphDelete    func(graphid.GraphID) error
	edgeStore      *storage.PebbleStore
	edgesFromStore *storage.PebbleStore
	edgesToStore   *storage.PebbleStore
	owned          *storage.PebbleDB
}

// NewEdgeRepository opens a standalone Pebble edge repository.
func NewEdgeRepository(path string) (*EdgeRepository, error) {
	return openEdgeRepository(path, "keys")
}

func openEdgeRepository(path, layout string) (*EdgeRepository, error) {
	engine, err := storage.OpenPebble(path, layout, false)
	if err != nil {
		return nil, err
	}
	result := NewPebbleEdgeRepo(engine.DirectView())
	result.owned = engine
	return result, nil
}

// encodeIndexKey builds a 16-byte composite key [nodeId BigEndian][edgeId BigEndian].
func encodeIndexKey(nodeId, edgeId graphid.GraphID) []byte {
	return encodeKey(nodeId.Marshall(), edgeId.Marshall())
}

// Set writes the edge and both adjacency indexes.
func (er *EdgeRepository) Set(edge *entities.Edge) error {
	if db := er.edgeStore.DirectDB(); db != nil {
		return db.WithView(context.Background(), true, func(view *storage.PebbleView) error {
			bound := NewPebbleEdgeRepo(view)
			// A standalone edge-only database has no node repository.
			if er.graphDelete != nil {
				a, b := edge.GetFromId(), edge.GetToId()
				if graphid.Less(b, a) {
					a, b = b, a
				}
				for _, id := range []graphid.GraphID{a, b} {
					if !id.Undefined() {
						if err := requireRecord(view, storage.PebbleNodes, id); err != nil {
							return err
						}
					}
				}
			}
			if err := bound.Delete(edge.Id); err != nil {
				return err
			}
			return bound.Set(edge)
		})
	}
	record, err := edge.ToRecord()
	if err != nil {
		return err
	}
	if err := er.edgeStore.Put(*record); err != nil {
		return err
	}

	fromKey := encodeIndexKey(edge.GetFromId(), edge.Id)
	if err := er.edgesFromStore.PutBytes(fromKey, []byte{1}); err != nil {
		return err
	}

	toKey := encodeIndexKey(edge.GetToId(), edge.Id)
	return er.edgesToStore.PutBytes(toKey, []byte{1})
}

// Delete removes the edge and both adjacency indexes.
// It reads the edge first to obtain fromId and toId needed for index cleanup.
// If the edge is already absent, Delete returns nil (idempotent).
func (er *EdgeRepository) Delete(edgeId graphid.GraphID) error {
	if er.graphDelete != nil {
		return er.graphDelete(edgeId)
	}
	if db := er.edgeStore.DirectDB(); db != nil {
		return db.WithView(context.Background(), true, func(view *storage.PebbleView) error {
			return NewPebbleEdgeRepo(view).Delete(edgeId)
		})
	}
	// Read edge first to get fromId and toId
	edge, err := er.GetByID(edgeId)
	if err != nil {
		if _, ok := err.(ErrEntityNotFound); ok {
			return nil // already deleted, idempotent
		}
		return err
	}

	fromKey := encodeIndexKey(edge.GetFromId(), edgeId)
	if err := er.edgesFromStore.DeleteBytes(fromKey); err != nil {
		return err
	}

	toKey := encodeIndexKey(edge.GetToId(), edgeId)
	if err := er.edgesToStore.DeleteBytes(toKey); err != nil {
		return err
	}

	return er.edgeStore.Delete(edgeId.Marshall())
}

// GetByID retrieves an edge by its ID.
func (er *EdgeRepository) GetByID(edgeId graphid.GraphID) (*entities.Edge, error) {
	record, err := er.edgeStore.Get(edgeId.Marshall())
	if err != nil {
		if errors.Is(err, storage.ErrKeyNotFound) {
			return nil, NewErrEntityNotFound(edgeId)
		}
		return nil, err
	}
	edge, err := entities.EdgeFromRecord(record)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidData, err)
	}
	return edge, nil
}

// Iter calls f for each edge.
func (er *EdgeRepository) Iter(f func(*entities.Edge)) error {
	iter := er.edgeStore.Iter()
	defer iter.Close()
	for {
		i, err := iter.Next()
		if errors.Is(err, storage.ErrStopIteration) {
			break
		}
		if err != nil {
			return err
		}

		key := storage.RecordID(i.Key())
		edge, err := entities.EdgeFromRecord(storage.NewRecord(key, i.Value()))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidData, err)
		}
		f(edge)
	}
	return nil
}

// GetEdgeIdsFrom returns all edge IDs originating from the given node via the outgoing index.
func (er *EdgeRepository) GetEdgeIdsFrom(nodeId graphid.GraphID) ([]graphid.GraphID, error) {
	return pebbleMemberIDs(er.edgesFromStore, nodeId)
}

// GetEdgeIdsTo returns all edge IDs pointing to the given node via the incoming index.
func (er *EdgeRepository) GetEdgeIdsTo(nodeId graphid.GraphID) ([]graphid.GraphID, error) {
	return pebbleMemberIDs(er.edgesToStore, nodeId)
}

// scanIndexStore performs a prefix-scan on the given index store using nodeId as the prefix.
func (er *EdgeRepository) Close() error {
	if er.owned != nil {
		return er.owned.Close()
	}
	return nil
}

// SetAttributeHead changes only the primary record. Rewriting both adjacency
// entries here would take endpoint locks even for a property-only update.
// Fetch the bound record so a stale caller cannot overwrite a rewire.
func (er *EdgeRepository) SetAttributeHead(id, head graphid.GraphID) error {
	if db := er.edgeStore.DirectDB(); db != nil {
		return db.WithView(context.Background(), true, func(v *storage.PebbleView) error {
			return NewPebbleEdgeRepo(v).SetAttributeHead(id, head)
		})
	}
	edge, err := er.GetByID(id)
	if err != nil {
		return err
	}
	edge.SetFirstAttributeId(head)
	r, err := edge.ToRecord()
	if err != nil {
		return err
	}
	return er.edgeStore.Put(*r)
}
