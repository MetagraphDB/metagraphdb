package repositories

import (
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"sync"

	csmap "github.com/mhmtszr/concurrent-swiss-map"

	log "github.com/sirupsen/logrus"
)

type EntityMap[K graphid.GraphID, V any] struct {
	data map[K]V
	lock sync.RWMutex
}

func NewEntityMap[K graphid.GraphID, V any]() *EntityMap[K, V] {
	return &EntityMap[K, V]{
		data: make(map[K]V),
	}
}

func (em *EntityMap[K, V]) Set(id K, val V) {
	em.lock.Lock()
	defer em.lock.Unlock()

	em.data[id] = val
}

func (em *EntityMap[K, V]) Get(id K) (V, bool) {
	em.lock.RLock()
	defer em.lock.RUnlock()

	res, ok := em.data[id]
	return res, ok
}

// ######################## NODE ########################

type SyncNodeRepository struct {
	_data *EntityMap[graphid.GraphID, *entities.Node]
}

func NewSyncNodeRepo() *SyncNodeRepository {
	return &SyncNodeRepository{
		_data: NewEntityMap[graphid.GraphID, *entities.Node](),
	}
}

func (nr *SyncNodeRepository) Set(node *entities.Node) error {
	log.WithFields(log.Fields{"repository": "SyncNodeRepo", "id": node.Id.Text()}).Info("Set node")
	nr._data.Set(node.Id, node)
	return nil
}

func (nr *SyncNodeRepository) GetByID(id graphid.GraphID) (*entities.Node, error) {
	log.WithFields(log.Fields{"repository": "SyncNodeRepo", "id": id.Text()}).Info("Get node by id")
	node, ok := nr._data.Get(id)
	if !ok {
		err := NewErrEntityNotFound(id)
		log.WithFields(log.Fields{"repository": "SyncNodeRepo"}).WithError(err).Debug(err)
		return nil, err
	}
	return node, nil
}

// ######################## EDGE ########################

type SyncEdgeRepository struct {
	_data *csmap.CsMap[graphid.GraphID, *entities.Edge]
}

func NewSyncEdgeRepo() *SyncEdgeRepository {
	return &SyncEdgeRepository{
		_data: csmap.Create(
			csmap.WithCustomHasher[graphid.GraphID, *entities.Edge](func(key graphid.GraphID) uint64 {
				return key.Marshall()
			}),
		),
	}
}

func (er *SyncEdgeRepository) Set(e *entities.Edge) error {
	log.WithFields(log.Fields{"repository": "SyncEdgeRepo", "id": e.Id.Text()}).Info("Set edge")
	er._data.Store(e.Id, e)
	return nil
}

func (er *SyncEdgeRepository) GetByID(id graphid.GraphID) (*entities.Edge, error) {
	log.WithFields(log.Fields{"repository": "SyncEdgeRepo", "id": id.Text()}).Info("Get edge by id")
	edge, ok := er._data.Load(id)
	if !ok {
		return nil, NewErrEntityNotFound(id)
	}
	return edge, nil
}

func (er *SyncEdgeRepository) Count() int {
	log.WithFields(log.Fields{"repository": "SyncEdgeRepo"}).Debug("Count")
	return er._data.Count()
}

func (er *SyncEdgeRepository) Clear() {
	log.Debug("Clear")
	er._data.Range(func(key graphid.GraphID, edge *entities.Edge) (stop bool) {
		edge.Clear()
		edge = nil
		return false
	})

	er._data.Clear()
}

// ######################## FRAGMENT ########################

type SyncFragmentRepository struct {
	_data *csmap.CsMap[graphid.GraphID, *entities.Fragment]
}

func NewSyncFragmentRepo() *SyncFragmentRepository {
	return &SyncFragmentRepository{
		_data: csmap.Create(
			csmap.WithCustomHasher[graphid.GraphID, *entities.Fragment](func(key graphid.GraphID) uint64 {
				return key.Marshall()
			}),
		),
	}
}

func (fr *SyncFragmentRepository) Set(f *entities.Fragment) error {
	log.Debug("Set fragment")
	fr._data.Store(f.Id, f)
	return nil
}

func (fr *SyncFragmentRepository) GetByID(id graphid.GraphID) (*entities.Fragment, error) {
	log.Debug("Get fragment by id")
	fragment, ok := fr._data.Load(id)
	if !ok {
		return nil, NewErrEntityNotFound(id)
	}
	return fragment, nil
}

func (fr *SyncFragmentRepository) Count() int {
	log.Debug("Count")
	return fr._data.Count()
}

func (fr *SyncFragmentRepository) Clear() {
	log.Debug("Clear")
	fr._data.Range(func(key graphid.GraphID, fragment *entities.Fragment) (stop bool) {
		fragment.Clear()
		fragment = nil
		return false
	})

	fr._data.Clear()
}
