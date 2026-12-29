package repositories

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

func encodeKey(parts ...uint64) []byte {
	result := make([]byte, 0, len(parts)*8)
	for _, part := range parts {
		result = binary.BigEndian.AppendUint64(result, part)
	}
	return result
}

func decodeKey(data []byte) []uint64 {
	if len(data)%8 != 0 {
		return []uint64{}
	}
	result := make([]uint64, 0, len(data)/8)
	for i := 0; i < len(data); i += 8 {
		result = append(result, binary.BigEndian.Uint64(data[i:i+8]))
	}
	return result
}

type FragmentRepository struct {
	graphDelete         func(graphid.GraphID) error
	fragmentStore       *storage.PebbleStore
	nodeMembershipStore *storage.PebbleStore
	edgeMembershipStore *storage.PebbleStore
	reverseStore        *storage.PebbleStore
	owned               *storage.PebbleDB
}

func NewFragmentRepository(path string) (*FragmentRepository, error) {
	engine, err := storage.OpenPebble(path, "keys", false)
	if err != nil {
		return nil, err
	}
	result := NewPebbleFragmentRepo(engine.DirectView())
	result.owned = engine
	return result, nil
}

// A standalone inclusion changes the forward and reverse indexes together.
// A graph database also has primary records to validate before insertion.
func (fr *FragmentRepository) writeFragment(id, member graphid.GraphID, run func(*FragmentRepository) error) error {
	return fr.fragmentStore.DirectDB().WithView(context.Background(), true, func(view *storage.PebbleView) error {
		bound := NewPebbleFragmentRepo(view)
		if !member.Undefined() && fr.graphDelete != nil {
			space := storage.PebbleNodes
			if member.EntityType == graphid.ENTITY_TYPE_EDGE {
				space = storage.PebbleEdges
			}
			if err := requireRecord(view, space, member); err != nil {
				return err
			}
		}
		if err := view.LockEntity(id.Marshall(), member.Undefined()); err != nil {
			return err
		}
		return run(bound)
	})
}

func (fr *FragmentRepository) AddNodeInclusion(fragmentId, nodeId graphid.GraphID) error {
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, nodeId, func(bound *FragmentRepository) error {
			return bound.AddNodeInclusion(fragmentId, nodeId)
		})
	}
	// 1. Check if fragment exists
	key := fragmentId.Marshall()
	if !fr.fragmentStore.Has(key) {
		return NewErrEntityNotFound(fragmentId)
	}

	// Step 1: Check membership (O(1))
	membershipKey := encodeKey(key, nodeId.Marshall())
	if err := fr.nodeMembershipStore.LockForUpdate(membershipKey); err != nil {
		return err
	}
	if fr.nodeMembershipStore.HasBytes(membershipKey) {
		return ErrNodeAlreadyInFragment
	}

	// Step 2: Save membership
	err := fr.SaveNodeMembership(fragmentId, nodeId)
	if err != nil {
		return err
	}

	// Step 3: Add reverse relation
	return fr.AddReverseRelation(nodeId, fragmentId)
}

func (fr *FragmentRepository) AddEdgeInclusion(fragmentId, edgeId graphid.GraphID) error {
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, edgeId, func(bound *FragmentRepository) error {
			return bound.AddEdgeInclusion(fragmentId, edgeId)
		})
	}
	// 1. Check if fragment exists
	key := fragmentId.Marshall()
	if !fr.fragmentStore.Has(key) {
		return NewErrEntityNotFound(fragmentId)
	}

	// Step 1: Check membership (O(1))
	membershipKey := encodeKey(key, edgeId.Marshall())
	if err := fr.edgeMembershipStore.LockForUpdate(membershipKey); err != nil {
		return err
	}
	if fr.edgeMembershipStore.HasBytes(membershipKey) {
		return ErrEdgeAlreadyInFragment
	}

	// Step 2: Save membership
	err := fr.SaveEdgeMembership(fragmentId, edgeId)
	if err != nil {
		return err
	}

	// Step 3: Add reverse relation
	return fr.AddReverseRelation(edgeId, fragmentId)
}

func (fr *FragmentRepository) RemoveNodeInclusion(fragmentId graphid.GraphID, nodeId graphid.GraphID) error {
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, graphid.GraphID{}, func(bound *FragmentRepository) error {
			return bound.RemoveNodeInclusion(fragmentId, nodeId)
		})
	}
	// 1. Check membership - O(1) lookup
	membershipKey := encodeKey(fragmentId.Marshall(), nodeId.Marshall())
	if err := fr.nodeMembershipStore.LockForUpdate(membershipKey); err != nil {
		return err
	}
	if !fr.nodeMembershipStore.HasBytes(membershipKey) {
		return ErrNodeNotInFragment
	}

	// 2. Delete membership record
	if err := fr.DeleteNodeMembership(fragmentId, nodeId); err != nil {
		return err
	}

	// 3. Remove reverse relation
	return fr.RemoveReverseRelation(nodeId, fragmentId)
}

func (fr *FragmentRepository) RemoveEdgeInclusion(fragmentId graphid.GraphID, edgeId graphid.GraphID) error {
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, graphid.GraphID{}, func(bound *FragmentRepository) error {
			return bound.RemoveEdgeInclusion(fragmentId, edgeId)
		})
	}
	// 1. Check membership - O(1) lookup
	membershipKey := encodeKey(fragmentId.Marshall(), edgeId.Marshall())
	if err := fr.edgeMembershipStore.LockForUpdate(membershipKey); err != nil {
		return err
	}
	if !fr.edgeMembershipStore.HasBytes(membershipKey) {
		return ErrEdgeNotInFragment
	}

	// 2. Delete membership record
	if err := fr.DeleteEdgeMembership(fragmentId, edgeId); err != nil {
		return err
	}

	// 3. Remove reverse relation
	return fr.RemoveReverseRelation(edgeId, fragmentId)
}

func (fr *FragmentRepository) DeleteInclusions(fragmentId graphid.GraphID) error {
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, graphid.GraphID{}, func(bound *FragmentRepository) error {
			return bound.DeleteInclusions(fragmentId)
		})
	}
	nodeIds, err := fr.GetNodeIds(fragmentId)
	if err != nil {
		return err
	}

	// Remove all nodes (best-effort - save first non-membership error but continue).
	// ErrNodeNotInFragment is ignored: the membership record may already be gone
	// on a repeated call, which is expected and safe.
	var firstError error
	for _, nodeId := range nodeIds {
		if err := fr.RemoveNodeInclusion(fragmentId, nodeId); err != nil {
			if err != ErrNodeNotInFragment && firstError == nil {
				firstError = err
			}
		}
	}

	// Get all edge IDs
	edgeIds, err := fr.GetEdgeIds(fragmentId)
	if err != nil {
		return err
	}

	// Remove all edges (best-effort - save first non-membership error but continue).
	// ErrEdgeNotInFragment is ignored for the same reason as ErrNodeNotInFragment.
	for _, edgeId := range edgeIds {
		if err := fr.RemoveEdgeInclusion(fragmentId, edgeId); err != nil {
			if err != ErrEdgeNotInFragment && firstError == nil {
				firstError = err
			}
		}
	}

	return firstError
}

func (fr *FragmentRepository) GetByID(fragmentId graphid.GraphID) (*entities.Fragment, error) {
	record, err := fr.fragmentStore.Get(fragmentId.Marshall())
	if errors.Is(err, storage.ErrKeyNotFound) {
		return nil, NewErrEntityNotFound(fragmentId)
	}
	if err != nil {
		return nil, err
	}
	fragment, err := entities.FragmentFromRecord(record)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidData, err)
	}
	return fragment, nil
}

func (fr *FragmentRepository) Set(fragment *entities.Fragment) error {
	record, err := fragment.ToRecord()
	if err != nil {
		return err
	}
	return fr.fragmentStore.PutOwned(*record, fragment.GetAssignedEntityId().Marshall())
}

func (fr *FragmentRepository) Delete(fragmentId graphid.GraphID) error {
	if fr.graphDelete != nil {
		return fr.graphDelete(fragmentId)
	}
	if fr.fragmentStore.DirectDB() != nil {
		return fr.writeFragment(fragmentId, graphid.GraphID{}, func(bound *FragmentRepository) error {
			return bound.Delete(fragmentId)
		})
	}
	// 1. Check if fragment exists — if not, return nil (idempotent).
	// Cascading cleanup is intentionally skipped: we must not delete memberships
	// for a fragment that is already gone, as those records may no longer exist
	// or may have been cleaned up by a prior delete.
	key := fragmentId.Marshall()
	if !fr.fragmentStore.Has(key) {
		return nil
	}

	// 2. Delete all inclusions (nodes + edges + memberships + reverse relations)
	err := fr.DeleteInclusions(fragmentId)
	if err != nil {
		return err
	}

	// 3. Delete fragment metadata
	return fr.fragmentStore.Delete(key)
}

func (fr *FragmentRepository) Iter(f func(*entities.Fragment)) error {
	iter := fr.fragmentStore.Iter()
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
		fragment, err := entities.FragmentFromRecord(storage.NewRecord(key, i.Value()))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidData, err)
		}
		f(fragment)
	}
	return nil
}

func (fr *FragmentRepository) GetNodeIds(fragmentId graphid.GraphID) ([]graphid.GraphID, error) {
	return fr.memberIDs(fragmentId, storage.PebbleFragmentNodes)
}

func (fr *FragmentRepository) GetEdgeIds(fragmentId graphid.GraphID) ([]graphid.GraphID, error) {
	return fr.memberIDs(fragmentId, storage.PebbleFragmentEdges)
}

func (fr *FragmentRepository) memberIDs(id graphid.GraphID, space byte) ([]graphid.GraphID, error) {
	if db := fr.fragmentStore.DirectDB(); db != nil {
		var ids []graphid.GraphID
		err := db.WithView(context.Background(), false, func(v *storage.PebbleView) error {
			var err error
			ids, err = NewPebbleFragmentRepo(v).memberIDs(id, space)
			return err
		})
		return ids, err
	}
	if !fr.fragmentStore.Has(id.Marshall()) {
		return nil, NewErrEntityNotFound(id)
	}
	if space == storage.PebbleFragmentNodes {
		return pebbleMemberIDs(fr.nodeMembershipStore, id)
	}
	return pebbleMemberIDs(fr.edgeMembershipStore, id)
}

func (fr *FragmentRepository) Close() error {
	if fr.owned != nil {
		return fr.owned.Close()
	}
	return nil
}

func hasMembership(store *storage.PebbleStore, key []byte) (bool, error) {
	_, err := store.GetBytes(key)
	if errors.Is(err, storage.ErrKeyNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (fr *FragmentRepository) NodeExistsInFragment(fragmentId, nodeId graphid.GraphID) (bool, error) {
	key := encodeKey(fragmentId.Marshall(), nodeId.Marshall())
	return hasMembership(fr.nodeMembershipStore, key)
}

func (fr *FragmentRepository) EdgeExistsInFragment(fragmentId, edgeId graphid.GraphID) (bool, error) {
	key := encodeKey(fragmentId.Marshall(), edgeId.Marshall())
	return hasMembership(fr.edgeMembershipStore, key)
}

// Значение записи служит маркером присутствия.
// Пустое значение в файле данных обозначает удалённый ключ.
func (fr *FragmentRepository) SaveNodeMembership(fragmentId, nodeId graphid.GraphID) error {
	key := encodeKey(fragmentId.Marshall(), nodeId.Marshall())
	return fr.nodeMembershipStore.PutBytes(key, []byte{1})
}

func (fr *FragmentRepository) SaveEdgeMembership(fragmentId, edgeId graphid.GraphID) error {
	key := encodeKey(fragmentId.Marshall(), edgeId.Marshall())
	return fr.edgeMembershipStore.PutBytes(key, []byte{1})
}

func (fr *FragmentRepository) DeleteNodeMembership(fragmentId, nodeId graphid.GraphID) error {
	key := encodeKey(fragmentId.Marshall(), nodeId.Marshall())
	return fr.nodeMembershipStore.DeleteBytes(key)
}

func (fr *FragmentRepository) DeleteEdgeMembership(fragmentId, edgeId graphid.GraphID) error {
	key := encodeKey(fragmentId.Marshall(), edgeId.Marshall())
	return fr.edgeMembershipStore.DeleteBytes(key)
}

// Reverse Relation Operations

// AddReverseRelation adds a reverse mapping from entity to fragment.
// This enables efficient lookup of all fragments containing a given entity.
func (fr *FragmentRepository) AddReverseRelation(entityId, fragmentId graphid.GraphID) error {
	key := encodeKey(entityId.Marshall(), fragmentId.Marshall())
	return fr.reverseStore.PutBytes(key, []byte{1})
}

// RemoveReverseRelation removes a reverse mapping from entity to fragment.
// This operation is idempotent - removing a non-existent relation returns no error.
func (fr *FragmentRepository) RemoveReverseRelation(entityId, fragmentId graphid.GraphID) error {
	key := encodeKey(entityId.Marshall(), fragmentId.Marshall())
	return fr.reverseStore.DeleteBytes(key)
}

// GetFragmentsContainingEntity returns all fragments containing the given entity.
// Uses prefix-based iteration for efficient lookup - O(m) where m is the number of
// fragments containing the entity, rather than O(n) where n is total entries.
func (fr *FragmentRepository) GetFragmentsContainingEntity(entityId graphid.GraphID) ([]graphid.GraphID, error) {
	return pebbleMemberIDs(fr.reverseStore, entityId)
}
