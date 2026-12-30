package repositories

import (
	"context"
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

func NewPebbleEntityRepo[T storage.Recordable](view *storage.PebbleView, space byte, decode func(*storage.Record) (T, error)) *EntityRepo[T] {
	return &EntityRepo[T]{storageManager: storage.NewPebbleStore(view, space), unmarshaller: decode}
}

func NewPebbleEdgeRepo(view *storage.PebbleView) *EdgeRepository {
	return &EdgeRepository{
		edgeStore:      storage.NewPebbleStore(view, storage.PebbleEdges),
		edgesFromStore: storage.NewPebbleStore(view, storage.PebbleEdgesFrom),
		edgesToStore:   storage.NewPebbleStore(view, storage.PebbleEdgesTo),
	}
}

func NewPebbleFragmentRepo(view *storage.PebbleView) *FragmentRepository {
	return &FragmentRepository{
		fragmentStore:       storage.NewPebbleStore(view, storage.PebbleFragments),
		nodeMembershipStore: storage.NewPebbleStore(view, storage.PebbleFragmentNodes),
		edgeMembershipStore: storage.NewPebbleStore(view, storage.PebbleFragmentEdges),
		reverseStore:        storage.NewPebbleStore(view, storage.PebbleFragmentReverse),
	}
}

func pebbleMemberIDs(store *storage.PebbleStore, parent graphid.GraphID) ([]graphid.GraphID, error) {
	raw, err := store.PebbleMemberIDs(parent.Marshall())
	if err != nil {
		if errors.Is(err, storage.ErrInvalidMemberIndex) {
			return nil, fmt.Errorf("%w: member index for %s: %w", ErrInvalidData, parent.Text(), err)
		}
		return nil, err
	}
	ids := make([]graphid.GraphID, 0, len(raw))
	for _, value := range raw {
		id, err := graphid.Unmarshall(value)
		if err != nil || id.Marshall() != value {
			return nil, fmt.Errorf("%w: invalid member ID %d", ErrInvalidData, value)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

type BatchReader[T any] interface {
	ReadMany(context.Context, []uint64, map[uint64]T) error
}

// FragmentMembership holds point checks in the fragment's snapshot.
type FragmentMembership struct {
	ContainsNode func(uint64) (bool, error)
	ContainsEdge func(uint64) (bool, error)
}

func (fr *FragmentRepository) SnapshotMembership(id graphid.GraphID) (*FragmentMembership, error) {
	nodes, err := snapshotMembershipCheck(fr.nodeMembershipStore, id)
	if err != nil {
		return nil, err
	}
	edges, err := snapshotMembershipCheck(fr.edgeMembershipStore, id)
	if err != nil {
		return nil, err
	}
	return &FragmentMembership{ContainsNode: nodes, ContainsEdge: edges}, nil
}

func snapshotMembershipCheck(store *storage.PebbleStore, fragment graphid.GraphID) (func(uint64) (bool, error), error) {
	check, err := store.SnapshotMemberCheck(fragment.Marshall())
	if err != nil {
		return nil, err
	}
	return func(id uint64) (bool, error) {
		found, err := check(id)
		if errors.Is(err, storage.ErrInvalidMemberIndex) {
			return false, fmt.Errorf("%w: fragment %d: %w", ErrInvalidData, fragment.Marshall(), err)
		}
		return found, err
	}, nil
}

func (er *EntityRepo[T]) ReadMany(ctx context.Context, ids []uint64, values map[uint64]T) error {
	return readMany(ctx, er.storageManager, ids, values, er.unmarshaller)
}

func (er *EdgeRepository) ReadMany(ctx context.Context, ids []uint64, values map[uint64]*entities.Edge) error {
	return readMany(ctx, er.edgeStore, ids, values, entities.EdgeFromRecord)
}

// VisitAdjacentEdges validates the selected index without collecting it in memory.
func (er *EdgeRepository) VisitAdjacentEdges(origin graphid.GraphID, incoming bool, visit func(uint64) error) error {
	index := er.edgesFromStore
	if incoming {
		index = er.edgesToStore
	}
	return visitAdjacentEdges(origin, index.VisitMemberIDs, visit)
}

// OutgoingEdgesReader reuses an index iterator while traversing a snapshot.
type OutgoingEdgesReader struct {
	index *storage.RecordBatchReader
}

func (er *EdgeRepository) NewOutgoingEdgesReader() *OutgoingEdgesReader {
	return &OutgoingEdgesReader{index: er.edgesFromStore.NewRecordBatchReader()}
}

func (r *OutgoingEdgesReader) Visit(origin graphid.GraphID, visit func(uint64) error) error {
	return visitAdjacentEdges(origin, r.index.VisitMemberIDs, visit)
}

func (r *OutgoingEdgesReader) Close() error {
	return r.index.Close()
}

func visitAdjacentEdges(origin graphid.GraphID, scan func(uint64, func(uint64) error) error, visit func(uint64) error) error {
	err := scan(origin.Marshall(), func(raw uint64) error {
		id, err := graphid.Unmarshall(raw)
		if err != nil || id.EntityType != graphid.ENTITY_TYPE_EDGE || id.Marshall() != raw {
			return fmt.Errorf("%w: invalid adjacent edge ID %d", ErrInvalidData, raw)
		}
		return visit(raw)
	})
	if errors.Is(err, storage.ErrInvalidMemberIndex) {
		return fmt.Errorf("%w: adjacency index for %d: %w", ErrInvalidData, origin.Marshall(), err)
	}
	return err
}

func (er *EdgeRepository) ReadAdjacentNodes(ctx context.Context, origin graphid.GraphID, incoming bool, ids []uint64, targets map[uint64]graphid.GraphID) error {
	return readMany(ctx, er.edgeStore, ids, targets, func(record *storage.Record) (graphid.GraphID, error) {
		return entities.AdjacentNodeFromRecord(record, origin, incoming)
	})
}

func readMany[T any](ctx context.Context, store *storage.PebbleStore, ids []uint64, values map[uint64]T, decode func(*storage.Record) (T, error)) error {
	return store.VisitRecords(ctx, ids, func(record *storage.Record) {
		if value, err := decode(record); err == nil {
			values[record.Id()] = value
		}
	})
}

// VisitMembers streams the membership indexes of an already resolved fragment.
func (fr *FragmentRepository) VisitMembers(fragment graphid.GraphID, visit func(graphid.GraphID) error) error {
	return fr.VisitMembersOfKind(fragment, 0, visit)
}

// VisitMembersOfKind skips the other index when the terminal kind is known.
// A zero kind streams nodes followed by edges.
func (fr *FragmentRepository) VisitMembersOfKind(fragment graphid.GraphID, kind graphid.EntityType, visit func(graphid.GraphID) error) error {
	if db := fr.fragmentStore.DirectDB(); db != nil {
		return db.WithView(context.Background(), false, func(v *storage.PebbleView) error {
			return NewPebbleFragmentRepo(v).VisitMembersOfKind(fragment, kind, visit)
		})
	}
	for _, group := range []struct {
		store *storage.PebbleStore
		kind  graphid.EntityType
	}{
		{fr.nodeMembershipStore, graphid.ENTITY_TYPE_NODE},
		{fr.edgeMembershipStore, graphid.ENTITY_TYPE_EDGE},
	} {
		if kind != 0 && kind != group.kind {
			continue
		}
		err := group.store.VisitMemberIDs(fragment.Marshall(), func(raw uint64) error {
			id, err := graphid.Unmarshall(raw)
			if err != nil || id.EntityType != group.kind || id.Marshall() != raw {
				return fmt.Errorf("%w: invalid member ID %d in fragment %d", ErrInvalidData, raw, fragment.Marshall())
			}
			return visit(id)
		})
		if errors.Is(err, storage.ErrInvalidMemberIndex) {
			return fmt.Errorf("%w: fragment %d: %w", ErrInvalidData, fragment.Marshall(), err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// VisitSharedMembers reads only the common entries of the two membership indexes.
func (fr *FragmentRepository) VisitSharedMembers(left, right graphid.GraphID, charge func(int) error, visit func(graphid.GraphID) error) error {
	for _, group := range []struct {
		store *storage.PebbleStore
		kind  graphid.EntityType
	}{
		{fr.nodeMembershipStore, graphid.ENTITY_TYPE_NODE},
		{fr.edgeMembershipStore, graphid.ENTITY_TYPE_EDGE},
	} {
		err := group.store.IntersectMemberIDs(left.Marshall(), right.Marshall(), charge, func(raw uint64) error {
			id, err := graphid.Unmarshall(raw)
			if err != nil || id.EntityType != group.kind || id.Marshall() != raw {
				return fmt.Errorf("%w: invalid shared member ID %d", ErrInvalidData, raw)
			}
			return visit(id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// VisitContainingFragments reads the reverse membership index of a node or edge.
func (fr *FragmentRepository) VisitContainingFragments(entity graphid.GraphID, visit func(graphid.GraphID) error) error {
	err := fr.reverseStore.VisitMemberIDs(entity.Marshall(), func(raw uint64) error {
		id, err := graphid.Unmarshall(raw)
		if err != nil || id.EntityType != graphid.ENTITY_TYPE_FRAGMENT || id.Marshall() != raw {
			return fmt.Errorf("%w: invalid containing fragment ID %d for %s", ErrInvalidData, raw, entity.Text())
		}
		return visit(id)
	})
	if errors.Is(err, storage.ErrInvalidMemberIndex) {
		return fmt.Errorf("%w: reverse membership index for %s: %w", ErrInvalidData, entity.Text(), err)
	}
	return err
}

// BindGraphDeletes connects standalone deletes to the graph cleanup rules.
// Request-bound repositories remain primitive operations within that batch.
func BindGraphDeletes(nodes *EntityRepo[*entities.Node], edges *EdgeRepository, fragments *FragmentRepository, attrs *EntityRepo[*entities.Attribute], remove func(graphid.GraphID) error) {
	typed := func(kind graphid.EntityType) func(graphid.GraphID) error {
		return func(id graphid.GraphID) error {
			if id.EntityType != kind {
				return graphid.ErrGIDParsing_IncorrectEntityType
			}
			return remove(id)
		}
	}
	nodes.graphDelete = typed(graphid.ENTITY_TYPE_NODE)
	edges.graphDelete = typed(graphid.ENTITY_TYPE_EDGE)
	fragments.graphDelete = typed(graphid.ENTITY_TYPE_FRAGMENT)
	attrs.graphDelete = typed(graphid.ENTITY_TYPE_ATTRIBUTE)
}

func requireRecord(view *storage.PebbleView, space byte, id graphid.GraphID) error {
	store := storage.NewPebbleStore(view, space)
	// Get holds a shared entity lock through the commit.
	_, err := store.Get(id.Marshall())
	if errors.Is(err, storage.ErrKeyNotFound) {
		return NewErrEntityNotFound(id)
	}
	return err
}
