package database

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"metagraph-db/lib/config"
	dbctx "metagraph-db/lib/db/context"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/db/txid"
	"metagraph-db/lib/storage"
)

type lockRecord struct {
	id        graphid.GraphID
	exclusive bool
}

type Tx struct {
	Id  string
	Mdb *MetagraphDb

	locked    []lockRecord
	lockedSet map[graphid.GraphID]struct{}
	onCommit  []func(ctx context.Context) error
}

// RLock joins the storage request's lock set. Legacy unbound transactions
// track their own locks for ReleaseLocked.
func (t *Tx) RLock(id graphid.GraphID, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.Mdb.writing && !id.Undefined() {
		return t.Mdb.pebbleView.LockEntity(id.Marshall(), false)
	}
	if err := t.Mdb.LockManager.RLock(id, ctx); err != nil {
		return err
	}
	if _, ok := t.lockedSet[id]; !ok {
		t.lockedSet[id] = struct{}{}
		t.locked = append(t.locked, lockRecord{id: id, exclusive: false})
	}
	return nil
}

// WLock reserves an entity through commit, including across command boundaries.
func (t *Tx) WLock(id graphid.GraphID, ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.Mdb.writing && !id.Undefined() {
		return t.Mdb.pebbleView.LockEntity(id.Marshall(), true)
	}
	if err := t.Mdb.LockManager.WLock(id, ctx); err != nil {
		return err
	}
	if _, ok := t.lockedSet[id]; !ok {
		t.lockedSet[id] = struct{}{}
		t.locked = append(t.locked, lockRecord{id: id, exclusive: true})
	}
	return nil
}

// Lock acquires an exclusive lock. Alias for WLock (backward compatibility).
func (t *Tx) Lock(id graphid.GraphID, ctx context.Context) error {
	return t.WLock(id, ctx)
}

func (t *Tx) GetLocked() []lockRecord {
	return t.locked
}

func (t *Tx) AddOnCommit(f func(ctx context.Context) error) {
	t.onCommit = append(t.onCommit, f)
}

func (t *Tx) Commit(ctx context.Context) error {
	for _, f := range t.onCommit {
		err := f(ctx)
		if err != nil {
			return err
		}
	}

	return nil
}

func (t *Tx) ReleaseLocked(ctx context.Context) {
	for _, rec := range t.GetLocked() {
		defer t.Mdb.LockManager.Unlock(rec.id, ctx)
	}
}

type MetagraphDb struct {
	LockManager *repo.LockManager

	NodeRepo      repo.Repository[*entities.Node]
	EdgeRepo      *repo.EdgeRepository
	FragmentRepo  *repo.FragmentRepository
	AttributeRepo repo.Repository[*entities.Attribute]

	MachineID graphid.MachineId
	TxGen     *txid.Generator

	Metastore *metastore.Metastore

	Config       *config.Config
	requestLocks *repo.LockManager
	pebble       *storage.PebbleDB
	pebbleView   *storage.PebbleView
	strictWrite  bool
	writing      bool
	counters     *idCounters
	allocated    [graphid.ENTITY_TYPE_FRAGMENT + 1]uint64
	reservations [graphid.ENTITY_TYPE_FRAGMENT + 1]uint64
}

func (db *MetagraphDb) Close() error {
	return db.pebble.Close()
}

func (m *MetagraphDb) Tx(ctx context.Context) (*Tx, context.Context) {
	tx := ctx.Value(dbctx.TxKey)

	if current, ok := tx.(*Tx); !ok || current.Mdb != m {
		txId := string(m.TxGen.Next())

		newTx := &Tx{
			Id:        txId,
			Mdb:       m,
			locked:    make([]lockRecord, 0),
			lockedSet: make(map[graphid.GraphID]struct{}),
		}

		txIdCtx := context.WithValue(ctx, dbctx.TxIdKey, txId)
		txCtx := context.WithValue(txIdCtx, dbctx.TxKey, newTx)
		return newTx, txCtx
	}

	return tx.(*Tx), ctx
}

// ------ NODES ------

func (m *MetagraphDb) Node_FetchById(id graphid.GraphID, ctx context.Context) (*entities.Node, error) {
	node, err := m.NodeRepo.GetByID(id)
	if err != nil {
		return nil, err
	}

	return node, nil
}

func (m *MetagraphDb) Node_FetchAssignedFragment(node *entities.Node, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !node.AssignedFragmentFetched {
		if afId := node.GetAssignedFragmentId(); !afId.Undefined() {
			// assignedFragment is not nil
			if err := tx.RLock(afId, ctx); err != nil {
				return err
			}

			af, err := m.FragmentRepo.GetByID(afId)

			if _, ok := err.(repo.ErrEntityNotFound); ok {
				if m.strictWrite {
					return requiredRecord(err)
				}
				node.SetAssignedFragment(nil)
				return nil
			} else if err != nil {
				return err
			}

			node.SetAssignedFragment(af)
		}
	}

	return nil
}

func (m *MetagraphDb) Node_FetchEdges(node *entities.Node, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !node.EdgesFetched {
		fromIds, err := m.EdgeRepo.GetEdgeIdsFrom(node.Id)
		if err != nil {
			return err
		}
		toIds, err := m.EdgeRepo.GetEdgeIdsTo(node.Id)
		if err != nil {
			return err
		}

		for _, edgeId := range fromIds {
			if err := tx.RLock(edgeId, ctx); err != nil {
				return err
			}
			edge, err := m.Edge_FetchById(edgeId, ctx)
			if err != nil {
				return m.linkedRecordError(err)
			}
			if m.strictWrite && edge.GetFromId() != node.Id {
				return fmt.Errorf("%w: inconsistent outgoing edge index", repo.ErrInvalidData)
			}
			node.MountEdge(edge)
		}
		for _, edgeId := range toIds {
			if err := tx.RLock(edgeId, ctx); err != nil {
				return err
			}
			edge, err := m.Edge_FetchById(edgeId, ctx)
			if err != nil {
				return m.linkedRecordError(err)
			}
			if m.strictWrite && edge.GetToId() != node.Id {
				return fmt.Errorf("%w: inconsistent incoming edge index", repo.ErrInvalidData)
			}
			node.MountEdge(edge)
		}
	}

	node.EdgesFetched = true

	return nil
}

func (m *MetagraphDb) Node_Set(node *entities.Node, ctx context.Context) error {
	if node.GraphId().Undefined() {
		newGraphId, err := m.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_NODE)
		if err != nil {
			return err
		}

		node.SetGraphId(newGraphId)
	}

	return m.NodeRepo.Set(node)
}

func (m *MetagraphDb) Node_Delete(node *entities.Node, withClearFragment bool, ctx context.Context) error {
	if m.IsDirect() {
		return m.deleteGraphEntity(ctx, node.Id, withClearFragment)
	}
	ctx = withDeletionScope(ctx)
	if visit, err := visitDeletion(ctx, node.Id); !visit {
		return err
	}
	_, ctx = m.Tx(ctx)

	if err := m.Node_FetchAssignedFragment(node, ctx); err != nil {
		return err
	}

	if err := m.Node_FetchEdges(node, ctx); err != nil {
		return err
	}

	// Remove node from all containing fragments
	containingFragments, err := m.FragmentRepo.GetFragmentsContainingEntity(node.Id)
	if err != nil {
		return err
	}
	for _, fragId := range containingFragments {
		if err := m.Fragment_RemoveNodeInclusion(fragId, node.Id, ctx); err != nil {
			return err
		}
	}

	if err := m.Attribute_DeleteAll(node, ctx); err != nil {
		return err
	}

	edgesFrom := node.GetEdgesFrom()
	edgesTo := node.GetEdgesTo()

	for _, e := range edgesFrom {
		err := m.Edge_Delete(e, withClearFragment, ctx)
		if err != nil {
			return err
		}
	}

	for _, e := range edgesTo {
		err := m.Edge_Delete(e, withClearFragment, ctx)
		if err != nil {
			return err
		}
	}

	af := node.GetAssignedFragment()
	if af != nil {
		err := m.Fragment_Delete(af, withClearFragment, ctx)
		if err != nil {
			return err
		}
	}

	if err := m.NodeRepo.Delete(node.Id); err != nil {
		return err
	}

	return m.Metastore.Delete(metastore.EntityTypesKey(node.Id))
}

// ------ EDGES ------

func (m *MetagraphDb) Edge_FetchById(id graphid.GraphID, ctx context.Context) (*entities.Edge, error) {
	edge, err := m.EdgeRepo.GetByID(id)
	if err != nil {
		return nil, err
	}

	return edge, nil
}

func (m *MetagraphDb) Edge_FetchAssignedFragment(edge *entities.Edge, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !edge.AssignedFragmentFetched {
		if afId := edge.GetAssignedFragmentId(); !afId.Undefined() {
			// assignedFragment is not nil
			if err := tx.RLock(afId, ctx); err != nil {
				return err
			}
			af, err := m.FragmentRepo.GetByID(afId)

			if _, ok := err.(repo.ErrEntityNotFound); ok {
				if m.strictWrite {
					return requiredRecord(err)
				}
				edge.SetAssignedFragment(nil)
				return nil
			} else if err != nil {
				return err
			}

			edge.SetAssignedFragment(af)
		}
	}

	return nil
}

func (m *MetagraphDb) Edge_FetchNodes(edge *entities.Edge, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !edge.NodesFetched {
		if nfId := edge.GetFromId(); !nfId.Undefined() {
			if err := tx.RLock(nfId, ctx); err != nil {
				return err
			}
			nf, err := m.Node_FetchById(nfId, ctx)
			if _, ok := err.(repo.ErrEntityNotFound); ok {
				if m.strictWrite {
					return requiredRecord(err)
				}
				edge.From = nil
			} else if err != nil {
				return err
			} else {
				edge.From = nf
			}
		} else {
			if m.strictWrite {
				return fmt.Errorf("%w: edge has no source vertex", repo.ErrInvalidData)
			}
			return errors.New("edge is corrupted, no from_id")
		}

		if ntId := edge.GetToId(); !ntId.Undefined() {
			if err := tx.RLock(ntId, ctx); err != nil {
				return err
			}
			nt, err := m.Node_FetchById(ntId, ctx)
			if _, ok := err.(repo.ErrEntityNotFound); ok {
				if m.strictWrite {
					return requiredRecord(err)
				}
				edge.To = nil
			} else if err != nil {
				return err
			} else {
				edge.To = nt
			}
		} else {
			if m.strictWrite {
				return fmt.Errorf("%w: edge has no target vertex", repo.ErrInvalidData)
			}
			return errors.New("edge is corrupted, no to_id")
		}
	}

	return nil
}

func (m *MetagraphDb) Edge_Set(edge *entities.Edge, ctx context.Context) error {
	if edge.GraphId().Undefined() {
		newGraphId, err := m.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_EDGE)
		if err != nil {
			return err
		}

		edge.SetGraphId(newGraphId)
	}

	return m.EdgeRepo.Set(edge)
}

func (m *MetagraphDb) Edge_Delete(edge *entities.Edge, withClearFragment bool, ctx context.Context) error {
	if m.IsDirect() {
		return m.deleteGraphEntity(ctx, edge.Id, withClearFragment)
	}
	ctx = withDeletionScope(ctx)
	if visit, err := visitDeletion(ctx, edge.Id); !visit {
		return err
	}
	_, ctx = m.Tx(ctx)

	if err := m.Edge_FetchAssignedFragment(edge, ctx); err != nil {
		return err
	}

	if err := m.Edge_FetchNodes(edge, ctx); err != nil {
		return err
	}

	// Remove edge from all containing fragments
	containingFragments, err := m.FragmentRepo.GetFragmentsContainingEntity(edge.Id)
	if err != nil {
		return err
	}
	for _, fragId := range containingFragments {
		if err := m.Fragment_RemoveEdgeInclusion(fragId, edge.Id, ctx); err != nil {
			return err
		}
	}

	if err := m.Attribute_DeleteAll(edge, ctx); err != nil {
		return err
	}

	af := edge.GetAssignedFragment()
	if af != nil {
		err := m.Fragment_Delete(af, withClearFragment, ctx)
		if err != nil {
			return err
		}
	}
	if edge.From != nil {
		edge.From.UnmountEdge(edge)
	}
	if edge.To != nil {
		edge.To.UnmountEdge(edge)
	}

	if err := m.EdgeRepo.Delete(edge.Id); err != nil {
		return err
	}

	return m.Metastore.Delete(metastore.EntityTypesKey(edge.Id))
}

// ------ FRAGMENTS ------

func (m *MetagraphDb) Fragment_FetchById(id graphid.GraphID, ctx context.Context) (*entities.Fragment, error) {
	frag, err := m.FragmentRepo.GetByID(id)
	if err != nil {
		return nil, err
	}

	return frag, nil
}

func (m *MetagraphDb) Fragment_FetchAssignedEntity(frag *entities.Fragment, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !frag.AssignedEntityFetched {
		aeId := frag.GetAssignedEntityId()
		if err := tx.RLock(aeId, ctx); err != nil {
			return err
		}

		switch aeId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			n, err := m.Node_FetchById(aeId, ctx)
			if err != nil {
				return m.linkedRecordError(err)
			}
			frag.AssignedEntity = n
		case graphid.ENTITY_TYPE_EDGE:
			e, err := m.Edge_FetchById(aeId, ctx)
			if err != nil {
				return m.linkedRecordError(err)
			}
			frag.AssignedEntity = e
		}
		if m.strictWrite && (frag.AssignedEntity == nil || frag.AssignedEntity.GetAssignedFragmentId() != frag.Id) {
			return fmt.Errorf("%w: inconsistent fragment assignment", repo.ErrInvalidData)
		}
		frag.AssignedEntityFetched = true
	}

	return nil
}

func (m *MetagraphDb) Fragment_FetchNodes(frag *entities.Fragment, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)
	if !frag.NodesFetched {
		nodeIds, err := m.Fragment_GetNodeIds(frag.Id, ctx)
		if err != nil {
			return err
		}
		if m.writing {
			frag.Nodes, err = fetchWriteMembers(ctx, nodeIds, m.Node_FetchById)
			frag.NodesFetched = err == nil
			return err
		}

		// Acquire locks sequentially (tx.locked not goroutine-safe)
		for _, nId := range nodeIds {
			if err := tx.RLock(nId, ctx); err != nil {
				return err
			}
		}

		// Fetch in parallel
		nodes := make([]*entities.Node, len(nodeIds))
		errs := make([]error, len(nodeIds))
		var wg sync.WaitGroup
		for i, nId := range nodeIds {
			wg.Add(1)
			go func(i int, nId graphid.GraphID) {
				defer wg.Done()
				n, err := m.Node_FetchById(nId, ctx)
				if err != nil {
					errs[i] = err
					return
				}
				nodes[i] = n
			}(i, nId)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return err
			}
		}

		frag.Nodes = nodes
		frag.NodesFetched = true
	}

	return nil
}

func (m *MetagraphDb) Fragment_FetchEdges(frag *entities.Fragment, ctx context.Context) error {
	tx, ctx := m.Tx(ctx)

	if !frag.EdgesFetched {
		edgeIds, err := m.Fragment_GetEdgeIds(frag.Id, ctx)
		if err != nil {
			return err
		}
		if m.writing {
			frag.Edges, err = fetchWriteMembers(ctx, edgeIds, m.Edge_FetchById)
			frag.EdgesFetched = err == nil
			return err
		}

		// Acquire locks sequentially (tx.locked not goroutine-safe)
		for _, eId := range edgeIds {
			if err := tx.RLock(eId, ctx); err != nil {
				return err
			}
		}

		// Fetch in parallel
		edges := make([]*entities.Edge, len(edgeIds))
		errs := make([]error, len(edgeIds))
		var wg sync.WaitGroup
		for i, eId := range edgeIds {
			wg.Add(1)
			go func(i int, eId graphid.GraphID) {
				defer wg.Done()
				e, err := m.Edge_FetchById(eId, ctx)
				if err != nil {
					errs[i] = err
					return
				}
				edges[i] = e
			}(i, eId)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return err
			}
		}

		frag.Edges = edges
		frag.EdgesFetched = true
	}

	return nil
}

func (m *MetagraphDb) Fragment_Set(frag *entities.Fragment, ctx context.Context) error {
	if frag.Id.Undefined() {
		newGraphId, err := m.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_FRAGMENT)
		if err != nil {
			return err
		}

		frag.SetGraphId(newGraphId)
	}

	return m.FragmentRepo.Set(frag)
}

func (m *MetagraphDb) Fragment_Delete(frag *entities.Fragment, withClearFragment bool, ctx context.Context) error {
	if m.IsDirect() {
		return m.deleteGraphEntity(ctx, frag.Id, withClearFragment)
	}
	ctx = withDeletionScope(ctx)
	if visit, err := visitDeletion(ctx, frag.Id); !visit {
		return err
	}
	_, ctx = m.Tx(ctx)

	if withClearFragment {
		err := m.Fragment_FetchNodes(frag, ctx)
		if err != nil {
			return err
		}

		err = m.Fragment_FetchEdges(frag, ctx)
		if err != nil {
			return err
		}

		for _, node := range frag.Nodes {
			err := m.Node_Delete(node, withClearFragment, ctx)
			if err != nil {
				return err
			}
		}

		for _, edge := range frag.Edges {
			err := m.Edge_Delete(edge, withClearFragment, ctx)
			if err != nil {
				return err
			}
		}
	}

	if err := m.Fragment_FetchAssignedEntity(frag, ctx); err != nil {
		return err
	}
	ent := frag.AssignedEntity

	aeId := ent.GraphId()
	ent.SetAssignedFragment(nil)
	switch aeId.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		err := m.Node_Set(ent.(*entities.Node), ctx)
		if err != nil {
			return err
		}
	case graphid.ENTITY_TYPE_EDGE:
		err := m.Edge_Set(ent.(*entities.Edge), ctx)
		if err != nil {
			return err
		}
	}

	if err := m.FragmentRepo.Delete(frag.Id); err != nil {
		return err
	}

	return nil
}

func (m *MetagraphDb) Fragment_AddNodeInclusion(fragmentId graphid.GraphID, nodeId graphid.GraphID, ctx context.Context) error {
	if err := m.FragmentRepo.AddNodeInclusion(fragmentId, nodeId); err != nil {
		return fmt.Errorf("failed to add node inclusion (fragment=%d, node=%d): %w", fragmentId.Marshall(), nodeId.Marshall(), err)
	}

	return nil
}

func (m *MetagraphDb) Fragment_AddEdgeInclusion(fragmentId graphid.GraphID, edgeId graphid.GraphID, ctx context.Context) error {
	if err := m.FragmentRepo.AddEdgeInclusion(fragmentId, edgeId); err != nil {
		return fmt.Errorf("failed to add edge inclusion (fragment=%d, edge=%d): %w", fragmentId.Marshall(), edgeId.Marshall(), err)
	}

	return nil
}

func (m *MetagraphDb) Fragment_RemoveNodeInclusion(fragmentId graphid.GraphID, nodeId graphid.GraphID, ctx context.Context) error {
	if err := m.FragmentRepo.RemoveNodeInclusion(fragmentId, nodeId); err != nil {
		return fmt.Errorf("failed to remove node inclusion (fragment=%d, node=%d): %w", fragmentId.Marshall(), nodeId.Marshall(), err)
	}
	return nil
}

func (m *MetagraphDb) Fragment_RemoveEdgeInclusion(fragmentId graphid.GraphID, edgeId graphid.GraphID, ctx context.Context) error {
	if err := m.FragmentRepo.RemoveEdgeInclusion(fragmentId, edgeId); err != nil {
		return fmt.Errorf("failed to remove edge inclusion (fragment=%d, edge=%d): %w", fragmentId.Marshall(), edgeId.Marshall(), err)
	}
	return nil
}

func (m *MetagraphDb) Fragment_GetNodeIds(fragmentId graphid.GraphID, ctx context.Context) ([]graphid.GraphID, error) {
	nodeIds, err := m.FragmentRepo.GetNodeIds(fragmentId)
	if err != nil {
		return nil, fmt.Errorf("failed to get node IDs for fragment %d: %w", fragmentId.Marshall(), err)
	}
	return nodeIds, nil
}

func (m *MetagraphDb) Fragment_GetEdgeIds(fragmentId graphid.GraphID, ctx context.Context) ([]graphid.GraphID, error) {
	edgeIds, err := m.FragmentRepo.GetEdgeIds(fragmentId)
	if err != nil {
		return nil, fmt.Errorf("failed to get edge IDs for fragment %d: %w", fragmentId.Marshall(), err)
	}
	return edgeIds, nil
}

// ------ ATTRIBUTES ------

func (m *MetagraphDb) Attribute_FetchFullTreeByEntity(entity entities.MetaEntity, ctx context.Context) (*entities.Attribute, error) {
	if m.strictWrite {
		return m.strictAttributeTree(entity.GraphId())
	}
	var err error
	tx, ctx := m.Tx(ctx)

	firstAttrId := entity.GetFirstAttributeId()
	if firstAttrId.Undefined() {
		return nil, nil
	}

	currentAttr, err := m.Attribute_FetchById(firstAttrId, ctx)
	if err != nil {
		return nil, err
	}

	firstAttribute := currentAttr

	for {
		if err := tx.RLock(currentAttr.Id, ctx); err != nil {
			return nil, err
		}

		err = m.Attribute_FetchPrevNext(currentAttr, ctx)
		if err != nil {
			return nil, err
		}
		if currentAttr.NextAttribute != nil {
			currentAttr = currentAttr.NextAttribute
		} else {
			break
		}
	}

	return firstAttribute, nil

}

func (m *MetagraphDb) Attribute_FetchById(id graphid.GraphID, ctx context.Context) (*entities.Attribute, error) {
	attr, err := m.AttributeRepo.GetByID(id)
	if err != nil {
		return nil, err
	}

	return attr, nil
}

func (m *MetagraphDb) Attribute_FetchPrevNext(attr *entities.Attribute, ctx context.Context) error {
	if !attr.PrevAttrFetched {
		if !attr.GetPrevAttrId().Undefined() {
			prev, err := m.Attribute_FetchById(attr.GetPrevAttrId(), ctx)
			if err != nil {
				return err
			}
			attr.SetPrevAttribute(prev)
			prev.SetNextAttribute(attr)
			prev.NextAttrFetched = true
		}
		attr.PrevAttrFetched = true
	}

	if !attr.NextAttrFetched {
		if !attr.GetNextAttrId().Undefined() {
			next, err := m.Attribute_FetchById(attr.GetNextAttrId(), ctx)
			if err != nil {
				return err
			}
			attr.SetNextAttribute(next)
			next.SetPrevAttribute(attr)
			next.PrevAttrFetched = true
		}
		attr.NextAttrFetched = true
	}

	return nil
}

func (m *MetagraphDb) Attribute_SetToEntity(entity entities.MetaEntity, attr *entities.Attribute, ctx context.Context) error {
	if m.IsDirect() {
		return m.withAttributeOwner(ctx, entity.GraphId(), func(w *MetagraphDb, owner entities.MetaEntity) error {
			return w.Attribute_SetToEntity(owner, attr, ctx)
		})
	}
	if err := attr.ValidateForRecord(m.Config.Query.Effective().AttributeRecordMaxBytes); err != nil {
		return err
	}
	if entity.GetFirstAttributeId().Undefined() {
		// sets first attrubute
		newGraphId, err := m.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_ATTRIBUTE)
		if err != nil {
			return err
		}

		attr.SetGraphId(newGraphId)

		if err := m.setAttributeHead(entity, attr.Id); err != nil {
			return err
		}

		err = m.AttributeRepo.Set(attr)
		if err != nil {
			return err
		}
		return nil
	} else {
		// exist some attributes. Need to set it to the end of the list
		currentAttr, err := m.Attribute_FetchFullTreeByEntity(entity, ctx)
		if err != nil {
			return err
		}

		for {
			// Updating attribute in the middle of tree
			if currentAttr.Name == attr.Name {
				if !compatibleAttributeTypes(attr.AttrType, currentAttr.AttrType) {
					return ErrAttributeTypeChange
				}

				attr.SetGraphId(currentAttr.Id)
				attr.SetNextAttribute(currentAttr.NextAttribute)
				attr.SetPrevAttribute(currentAttr.PrevAttribute)

				err := m.AttributeRepo.Set(attr)
				if err != nil {
					return err
				}
				break
			}

			nextAttr := currentAttr.NextAttribute

			// No attribute next to current. Need to create one
			if nextAttr == nil {
				newGraphId, err := m.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_ATTRIBUTE)
				if err != nil {
					return err
				}

				attr.SetGraphId(newGraphId)

				currentAttr.SetNextAttribute(attr)
				attr.SetPrevAttribute(currentAttr)

				err = m.AttributeRepo.Set(currentAttr)
				if err != nil {
					return err
				}
				err = m.AttributeRepo.Set(attr)
				if err != nil {
					return err
				}
				break
			}

			// Traverse to next attribute
			currentAttr = nextAttr
		}
		return nil
	}
}

func (m *MetagraphDb) Attribute_Delete(entity entities.MetaEntity, attrName entities.AttributeName, ctx context.Context) error {
	if m.IsDirect() {
		return m.withAttributeOwner(ctx, entity.GraphId(), func(w *MetagraphDb, owner entities.MetaEntity) error {
			return w.Attribute_Delete(owner, attrName, ctx)
		})
	}
	var prevAttr *entities.Attribute
	currentAttr, err := m.Attribute_FetchFullTreeByEntity(entity, ctx)
	if err != nil {
		return err
	}

	for currentAttr != nil {
		if currentAttr.Name == attrName {
			// Attribute with such name is found
			if prevAttr == nil {
				// Attribute is in the beginning of the list
				nextAttr := currentAttr.NextAttribute
				if nextAttr != nil {
					nextAttr.SetPrevAttribute(nil)
					err := m.AttributeRepo.Set(nextAttr)
					if err != nil {
						return err
					}
					entity.SetFirstAttributeId(nextAttr.Id)
				} else {
					// Entity has only one attribute
					entity.SetFirstAttributeId(graphid.UndefinedGraphId())
				}
			} else {
				// Attribute is in the middle of the list
				nextAttr := currentAttr.NextAttribute
				if nextAttr != nil {
					nextAttr.SetPrevAttribute(prevAttr)
					err := m.AttributeRepo.Set(nextAttr)
					if err != nil {
						return err
					}
				}
				prevAttr.SetNextAttribute(nextAttr)
				err = m.AttributeRepo.Set(prevAttr)
				if err != nil {
					return err
				}
			}

			err = m.AttributeRepo.Delete(currentAttr.Id)
			if err != nil {
				return err
			}

			switch entity.GraphId().EntityType {
			case graphid.ENTITY_TYPE_NODE:
				err := m.NodeRepo.Set(entity.(*entities.Node))
				if err != nil {
					return err
				}
			case graphid.ENTITY_TYPE_EDGE:
				err := m.EdgeRepo.SetAttributeHead(entity.GraphId(), entity.GetFirstAttributeId())
				if err != nil {
					return err
				}
			}

			return nil
		}

		prevAttr = currentAttr
		currentAttr = currentAttr.NextAttribute
	}
	return nil
}

// Attribute_DeleteAll removes all attributes belonging to the given entity.
// Used during cascade deletion of nodes/edges.
func (m *MetagraphDb) Attribute_DeleteAll(entity entities.MetaEntity, ctx context.Context) error {
	if m.IsDirect() {
		return m.withAttributeOwner(ctx, entity.GraphId(), func(w *MetagraphDb, owner entities.MetaEntity) error {
			if err := w.Attribute_DeleteAll(owner, ctx); err != nil {
				return err
			}
			switch ent := owner.(type) {
			case *entities.Node:
				return w.NodeRepo.Set(ent)
			case *entities.Edge:
				return w.EdgeRepo.SetAttributeHead(ent.GraphId(), ent.GetFirstAttributeId())
			}
			return repo.ErrInvalidData
		})
	}
	firstAttrId := entity.GetFirstAttributeId()
	if firstAttrId.Undefined() {
		return nil
	}

	currentAttr, err := m.Attribute_FetchFullTreeByEntity(entity, ctx)
	if err != nil {
		return err
	}

	for currentAttr != nil {
		nextAttr := currentAttr.NextAttribute
		if err := m.AttributeRepo.Delete(currentAttr.Id); err != nil {
			return err
		}
		currentAttr = nextAttr
	}

	entity.SetFirstAttributeId(graphid.UndefinedGraphId())
	return nil
}
