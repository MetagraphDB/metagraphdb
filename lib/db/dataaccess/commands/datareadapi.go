package commands

import (
	"context"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"

	"github.com/pkg/errors"
)

type GetEntititesFromFragment struct {
	txcommand
	FragmentId graphid.GraphID
	Fragment   *entities.Fragment

	Result map[graphid.EntityType][]graphid.GraphID // ?
}

func (cmd *GetEntititesFromFragment) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.Fragment == nil {
		if cmd.FragmentId.Undefined() {
			return errors.New("fragment required")
		}

		if err := mdb.LockManager.Lock(cmd.FragmentId, ctx); err != nil {
			return err
		}
		defer mdb.LockManager.Unlock(cmd.FragmentId, ctx)

		fragment, err := mdb.Fragment_FetchById(cmd.FragmentId, ctx)
		if err != nil {
			return err
		}
		cmd.Fragment = fragment
	}

	nodeIds, err := mdb.FragmentRepo.GetNodeIds(cmd.Fragment.Id)
	if err != nil {
		return err
	}
	edgeIds, err := mdb.FragmentRepo.GetEdgeIds(cmd.Fragment.Id)
	if err != nil {
		return err
	}
	cmd.Result = map[graphid.EntityType][]graphid.GraphID{
		graphid.ENTITY_TYPE_NODE: nodeIds,
		graphid.ENTITY_TYPE_EDGE: edgeIds,
	}

	return nil
}

// GET FRAGMENT FROM
type GetFragmentFromEntity struct {
	txcommand

	AssignedToId     graphid.GraphID
	AssignedToEntity entities.MetaEntity

	Result *entities.Fragment
}

func (cmd *GetFragmentFromEntity) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.AssignedToEntity == nil {
		if cmd.AssignedToId.Undefined() {
			return errors.New("Either AssignedToEntity or AssignedToId required to get fragment")
		}

		switch cmd.AssignedToId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			assignedToNode, err := mdb.Node_FetchById(cmd.AssignedToId, ctx)
			if err != nil {
				return err
			}

			err = mdb.Node_FetchAssignedFragment(assignedToNode, ctx)
			if err != nil {
				return err
			}

			cmd.AssignedToEntity = assignedToNode
		case graphid.ENTITY_TYPE_EDGE:
			assignedToEdge, err := mdb.Edge_FetchById(cmd.AssignedToId, ctx)
			if err != nil {
				return err
			}

			err = mdb.Edge_FetchAssignedFragment(assignedToEdge, ctx)
			if err != nil {
				return err
			}

			cmd.AssignedToEntity = assignedToEdge
		}
	}

	mdb.LockManager.Lock(cmd.AssignedToEntity.GraphId(), ctx)
	defer mdb.LockManager.Unlock(cmd.AssignedToEntity.GraphId(), ctx)

	cmd.Result = cmd.AssignedToEntity.GetAssignedFragment()

	return nil
}

// GET ENTITY FROM FRAGMENT
type GetAssignedEntity struct {
	txcommand

	FragmentId graphid.GraphID
	Fragment   *entities.Fragment

	Result entities.MetaEntity
}

func (cmd *GetAssignedEntity) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	fragment, err := mdb.Fragment_FetchById(cmd.FragmentId, ctx)
	if err != nil {
		return err
	}

	err = mdb.Fragment_FetchAssignedEntity(fragment, ctx)
	if err != nil {
		return err
	}

	cmd.Result = fragment.AssignedEntity
	return nil
}

// GET EDGES FROM
type GetEdgesFrom struct {
	txcommand
	FromNodeId graphid.GraphID
	FromNode   *entities.Node

	Result []*entities.Edge
}

func (cmd *GetEdgesFrom) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	edgeIds, err := mdb.EdgeRepo.GetEdgeIdsFrom(cmd.FromNodeId)
	if err != nil {
		return err
	}

	edges := make([]*entities.Edge, 0, len(edgeIds))
	for _, edgeId := range edgeIds {
		if err := tx.RLock(edgeId, ctx); err != nil {
			return err
		}
		edge, err := mdb.Edge_FetchById(edgeId, ctx)
		if err != nil {
			return err
		}
		edges = append(edges, edge)
	}

	cmd.Result = edges

	return nil
}

// GET EDGES TO
type GetEdgesTo struct {
	txcommand
	ToNodeId graphid.GraphID
	ToNode   *entities.Node

	Result []*entities.Edge
}

func (cmd *GetEdgesTo) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	edgeIds, err := mdb.EdgeRepo.GetEdgeIdsTo(cmd.ToNodeId)
	if err != nil {
		return err
	}

	edges := make([]*entities.Edge, 0, len(edgeIds))
	for _, edgeId := range edgeIds {
		if err := tx.RLock(edgeId, ctx); err != nil {
			return err
		}
		edge, err := mdb.Edge_FetchById(edgeId, ctx)
		if err != nil {
			return err
		}
		edges = append(edges, edge)
	}

	cmd.Result = edges

	return nil
}

type IsEdgeFrom struct {
	txcommand
	FromNodeId graphid.GraphID
	FromNode   *entities.Node

	EdgeId graphid.GraphID
	Edge   *entities.Edge

	Result bool
}

func (cmd *IsEdgeFrom) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	edge, err := mdb.Edge_FetchById(cmd.EdgeId, ctx)
	if err != nil {
		return err
	}

	cmd.Result = edge.GetFromId() == cmd.FromNodeId
	return nil
}

type IsEdgeTo struct {
	txcommand
	ToNodeId graphid.GraphID
	ToNode   *entities.Node

	EdgeId graphid.GraphID
	Edge   *entities.Edge

	Result bool
}

func (cmd *IsEdgeTo) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	edge, err := mdb.Edge_FetchById(cmd.EdgeId, ctx)
	if err != nil {
		return err
	}

	cmd.Result = edge.GetToId() == cmd.ToNodeId
	return nil
}

type Traverse struct {
	txcommand

	FromNodeId graphid.GraphID
	FromNode   *entities.Node

	EdgeId graphid.GraphID
	Edge   *entities.Edge

	Oriented bool

	Result graphid.GraphID
}

func (cmd *Traverse) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	edge, err := mdb.Edge_FetchById(cmd.EdgeId, ctx)
	if err != nil {
		return err
	}

	if cmd.Oriented {
		if edge.GetFromId() != cmd.FromNodeId {
			return errors.Errorf("Edge %v is not originating from node %v", edge.Id.Text(), cmd.FromNodeId.Text())
		}

		cmd.Result = edge.GetToId()
		return nil
	}

	switch cmd.FromNodeId {
	case edge.GetFromId():
		cmd.Result = edge.GetToId()
		return nil
	case edge.GetToId():
		cmd.Result = edge.GetFromId()
		return nil
	default:
		return errors.Errorf("Edge %v is not originating or ending on node %v", edge.Id.Text(), cmd.FromNodeId.Text())
	}
}

type EntityResult = db.EntityResult

type GetEntity struct {
	txcommand

	EntityId graphid.GraphID
	Result   EntityResult
}

func (cmd *GetEntity) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	var entity entities.MetaEntity
	var err error

	switch cmd.EntityId.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		entity, err = mdb.Node_FetchById(cmd.EntityId, ctx)
		if err != nil {
			return err
		}
	case graphid.ENTITY_TYPE_EDGE:
		entity, err = mdb.Edge_FetchById(cmd.EntityId, ctx)
		if err != nil {
			return err
		}

		err := mdb.Edge_FetchNodes(entity.(*entities.Edge), ctx)
		if err != nil {
			return err
		}
	default:
		return errors.Errorf("invalid entity type %v", cmd.EntityId.EntityType)
	}

	firstAttr, err := mdb.Attribute_FetchFullTreeByEntity(entity, ctx)
	if err != nil {
		return err
	}

	attrs := make([]*entities.Attribute, 0)

	currentAttr := firstAttr

	for {
		if currentAttr == nil {
			break
		}
		attrs = append(attrs, currentAttr)
		currentAttr = currentAttr.NextAttribute
	}

	cmd.Result = EntityResult{
		Entity:     entity,
		Attributes: attrs,
	}

	return nil
}

type GetEntitiesBatch struct {
	txcommand

	EntityIds      []graphid.GraphID
	OmitAttributes bool
	Result         []EntityResult
}

func (cmd *GetEntitiesBatch) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if ctx.Err() != nil {
		cmd.Result = nil
		return nil
	}
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	if results, handled, err := mdb.ReadOrderedEntities(ctx, cmd.EntityIds, cmd.OmitAttributes); handled {
		cmd.Result = results
		return err
	}

	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	cmd.Result = make([]EntityResult, 0, len(cmd.EntityIds))
	var endpointCache map[graphid.GraphID]*entities.Node
	if mdb.Config != nil && mdb.Config.System.EnableLocks {
		endpointCache = make(map[graphid.GraphID]*entities.Node)
	}

	for _, entityId := range cmd.EntityIds {
		if ctx.Err() != nil {
			break
		}
		var entity entities.MetaEntity
		var err error

		switch entityId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			entity, err = mdb.Node_FetchById(entityId, ctx)
			if err != nil {
				continue
			}
		case graphid.ENTITY_TYPE_EDGE:
			entity, err = mdb.Edge_FetchById(entityId, ctx)
			if err != nil {
				continue
			}

			err = fetchBatchEdgeNodes(mdb, tx, entity.(*entities.Edge), endpointCache, ctx)
			if err != nil {
				continue
			}
		default:
			continue
		}

		if cmd.OmitAttributes {
			cmd.Result = append(cmd.Result, EntityResult{Entity: entity})
			continue
		}

		firstAttr, err := mdb.Attribute_FetchFullTreeByEntity(entity, ctx)
		if err != nil {
			continue
		}

		attrs := make([]*entities.Attribute, 0)
		currentAttr := firstAttr
		for {
			if currentAttr == nil {
				break
			}
			attrs = append(attrs, currentAttr)
			currentAttr = currentAttr.NextAttribute
		}

		cmd.Result = append(cmd.Result, EntityResult{
			Entity:     entity,
			Attributes: attrs,
		})
	}

	return nil
}

// fetchBatchEdgeNodes повторно использует вершины, пока транзакция удерживает
// блокировки чтения. Ошибки чтения не сохраняются. Повторный RLock проверяет
// отмену и вытеснение транзакции при каждом обращении к сохранённой вершине.
func fetchBatchEdgeNodes(mdb *db.MetagraphDb, tx *db.Tx, edge *entities.Edge, cache map[graphid.GraphID]*entities.Node, ctx context.Context) error {
	if cache == nil || edge.NodesFetched {
		return mdb.Edge_FetchNodes(edge, ctx)
	}

	fetch := func(id graphid.GraphID) (*entities.Node, error) {
		if err := tx.RLock(id, ctx); err != nil {
			return nil, err
		}
		if node, ok := cache[id]; ok {
			return node.CopyForRead(), nil
		}
		node, err := mdb.Node_FetchById(id, ctx)
		if _, ok := err.(repo.ErrEntityNotFound); ok {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		cache[id] = node
		return node, nil
	}

	if edge.GetFromId().Undefined() {
		return errors.New("edge is corrupted, no from_id")
	}
	from, err := fetch(edge.GetFromId())
	if err != nil {
		return err
	}
	edge.From = from

	if edge.GetToId().Undefined() {
		return errors.New("edge is corrupted, no to_id")
	}
	to, err := fetch(edge.GetToId())
	if err != nil {
		return err
	}
	edge.To = to
	return nil
}

type GetFragmentsContainingEntity struct {
	txcommand

	EntityId graphid.GraphID
	Result   []graphid.GraphID
}

func (cmd *GetFragmentsContainingEntity) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	// Validate entity ID
	if cmd.EntityId.Undefined() {
		return errors.New("entity ID required")
	}

	// Use repository method to get fragments
	fragmentIds, err := mdb.FragmentRepo.GetFragmentsContainingEntity(cmd.EntityId)
	if err != nil {
		return err
	}

	cmd.Result = fragmentIds
	return nil
}
