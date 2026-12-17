package database

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	"metagraph-db/lib/storage"
)

const idReservationSize = 1024

// The allocator is shared by all requests on this database. Allocations do
// not wait for a commit. An aborted transaction may leave gaps.
type idCounter struct {
	key      metastore.MetastoreKey
	last     atomic.Uint64
	reserved atomic.Uint64 // upper bound confirmed durable by Pebble
}

type idCounters [graphid.ENTITY_TYPE_FRAGMENT + 1]idCounter

func (db *MetagraphDb) loadCounters() error {
	db.counters = new(idCounters)
	for kind, name := range graphid.EntityTypeToString {
		c := &db.counters[kind]
		key, err := metastore.NewMetastoreKey("auto_inc", name)
		if err != nil {
			return err
		}
		c.key = key
		value, err := db.Metastore.Retrieve(key)
		if err != nil {
			return err
		}
		if value != nil {
			last, ok := value.(uint64)
			if !ok || last >= uint64(graphid.MaxEntityId) {
				return fmt.Errorf("invalid %s ID counter", name)
			}
			c.last.Store(last)
			c.reserved.Store(last)
		}
	}
	return nil
}

func (db *MetagraphDb) GetNewAutoIncGraphId(kind graphid.EntityType) (graphid.GraphID, error) {
	if _, ok := graphid.EntityTypeToString[kind]; !ok {
		return graphid.GraphID{}, graphid.ErrGIDParsing_IncorrectEntityType
	}
	if db.pebbleView.IsSnapshot() {
		return graphid.GraphID{}, errors.New("cannot allocate GraphID on a snapshot")
	}
	if !db.writing {
		var id graphid.GraphID
		err := db.WithStorageRequest(context.Background(), true, func(request *MetagraphDb) error {
			var err error
			id, err = request.GetNewAutoIncGraphId(kind)
			return err
		})
		if err != nil {
			return graphid.GraphID{}, err
		}
		return id, nil
	}
	spaces := [...]byte{
		graphid.ENTITY_TYPE_NODE:      storage.PebbleNodes,
		graphid.ENTITY_TYPE_EDGE:      storage.PebbleEdges,
		graphid.ENTITY_TYPE_ATTRIBUTE: storage.PebbleAttributes,
		graphid.ENTITY_TYPE_FRAGMENT:  storage.PebbleFragments,
	}
	store := storage.NewPebbleStore(db.pebbleView, spaces[kind])
	c := &db.counters[kind]
	for {
		last := c.last.Load()
		// Unmarshall rejects MaxEntityId itself.
		if last >= uint64(graphid.MaxEntityId)-1 {
			return graphid.GraphID{}, fmt.Errorf("%s ID space exhausted", graphid.EntityTypeToString[kind])
		}
		if c.last.CompareAndSwap(last, last+1) {
			id := graphid.GraphID{EntityType: kind, EntityId: graphid.EntityId(last + 1), MachineId: db.MachineID}
			// A direct import may have supplied an explicit ID ahead of the counter.
			if err := db.pebbleView.LockEntity(id.Marshall(), true); err != nil {
				return graphid.GraphID{}, err
			}
			if _, err := store.Get(id.Marshall()); err == nil {
				continue
			} else if !errors.Is(err, storage.ErrKeyNotFound) {
				return graphid.GraphID{}, err
			}
			db.allocated[kind] = last + 1
			return id, nil
		}
	}
}

// Reserve only on a miss. The first commit using a new interval persists its
// upper bound in that same batch. Concurrent requests may allocate in memory,
// but must independently cover their IDs until a reservation is durable.
func (db *MetagraphDb) persistCounters() error {
	for kind, high := range db.allocated {
		c := &db.counters[kind]
		if high <= c.reserved.Load() {
			continue
		}
		if err := db.Metastore.LockForUpdate(c.key); err != nil {
			return err
		}
		if high <= c.reserved.Load() {
			continue
		}
		// Sample under the metadata lock. Even if a prior publisher has not
		// updated reserved yet, this marker cannot go backwards.
		end := min(c.last.Load()+idReservationSize-1, uint64(graphid.MaxEntityId)-1)
		if err := db.Metastore.Store(c.key, end); err != nil {
			return err
		}
		db.reservations[kind] = end
	}
	return nil
}

// Call only after a successful synchronous commit. A delayed publisher
// must not lower the durable watermark of a newer reservation.
func (db *MetagraphDb) publishReservations() {
	for kind, end := range db.reservations {
		if end == 0 {
			continue
		}
		r := &db.counters[kind].reserved
		for old := r.Load(); old < end; old = r.Load() {
			if r.CompareAndSwap(old, end) {
				break
			}
		}
	}
}
