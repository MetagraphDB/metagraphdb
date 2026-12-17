package commands

import (
	"context"
	"sort"

	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/repositories"

	"github.com/pkg/errors"
)

type Command interface {
	Execute(*db.MetagraphDb, context.Context) error
}

func deleteTargetMissing(err error) bool {
	var missing repositories.ErrEntityNotFound
	return errors.As(err, &missing)
}

// CREATE NODE
type CreateNode struct {
	txcommand
	Result *entities.Node
}

func (cmd *CreateNode) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	node := entities.NewNode()

	if err := tx.WLock(node.Id, ctx); err != nil {
		return err
	}
	err := mdb.Node_Set(node, ctx)
	if err != nil {
		return err
	}

	cmd.Result = node
	return nil
}

type DeleteNode struct {
	txcommand

	DeleteNode        *entities.Node
	DeleteNodeId      graphid.GraphID
	WithClearFragment bool

	Result bool
}

func (cmd *DeleteNode) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.DeleteNode != nil {
			cmd.DeleteNodeId = cmd.DeleteNode.GraphId()
			cmd.DeleteNode = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if err := tx.WLock(cmd.DeleteNodeId, ctx); err != nil {
		return err
	}

	if cmd.DeleteNode == nil {
		node, err := mdb.Node_FetchById(cmd.DeleteNodeId, ctx)
		if deleteTargetMissing(err) {
			cmd.Result = true
			return nil
		}
		if err != nil {
			return err
		}
		cmd.DeleteNode = node
	}

	err := mdb.Node_Delete(cmd.DeleteNode, cmd.WithClearFragment, ctx)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	cmd.Result = true
	return nil
}

// CREATE EDGE
type CreateEdge struct {
	txcommand

	NodeFromId graphid.GraphID
	NodeToId   graphid.GraphID

	Result *entities.Edge
}

func (cmd *CreateEdge) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	// Keep both endpoints alive. Storage protects the physical index entries
	// separately, so disjoint changes can share a vertex.
	first, second := cmd.NodeFromId, cmd.NodeToId
	if graphid.Less(second, first) {
		first, second = second, first
	}
	if err := tx.RLock(first, ctx); err != nil {
		return err
	}
	if err := tx.RLock(second, ctx); err != nil {
		return err
	}
	nodeFrom, err := mdb.Node_FetchById(cmd.NodeFromId, ctx)
	if err != nil {
		return err
	}

	nodeTo, err := mdb.Node_FetchById(cmd.NodeToId, ctx)
	if err != nil {
		return err
	}

	edge := entities.NewEdge(nodeFrom, nodeTo)
	if err := tx.WLock(edge.Id, ctx); err != nil {
		return err
	}

	err = mdb.Edge_Set(edge, ctx)
	if err != nil {
		return err
	}

	cmd.Result = edge

	return nil
}

// CREATE FRAGMENT
type CreateFragment struct {
	txcommand

	NodeIds []graphid.GraphID
	EdgeIds []graphid.GraphID

	AssignToEntityId graphid.GraphID
	AssignToEntity   entities.MetaEntity

	assignToEdge *entities.Edge
	assignToNode *entities.Node

	Result *entities.Fragment
}

func (cmd *CreateFragment) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.AssignToEntity != nil {
			cmd.AssignToEntityId = cmd.AssignToEntity.GraphId()
			cmd.AssignToEntity = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	// Phase 1: Resolve AssignToEntity (no locks)
	if cmd.AssignToEntity == nil {
		if cmd.AssignToEntityId.Undefined() {
			return errors.New("either AssignToEntity or AssignToEntityId required")
		}
	}

	// Keep access to the request's indexed batch on its execution goroutine.
	edgeObjects := make([]*entities.Edge, len(cmd.EdgeIds))
	for i, edgeId := range cmd.EdgeIds {
		edge, err := mdb.Edge_FetchById(edgeId, ctx)
		if err != nil {
			return err
		}
		edgeObjects[i] = edge
	}

	// Phase 3: Collect, deduplicate, sort, and acquire locks in consistent order
	seen := make(map[graphid.GraphID]struct{})
	var lockOrder []graphid.GraphID
	addID := func(id graphid.GraphID) {
		if id.Undefined() {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		lockOrder = append(lockOrder, id)
	}

	addID(cmd.AssignToEntityId)
	for _, nodeId := range cmd.NodeIds {
		addID(nodeId)
	}
	for i, edgeId := range cmd.EdgeIds {
		addID(edgeId)
		addID(edgeObjects[i].GetFromId())
		addID(edgeObjects[i].GetToId())
	}

	sort.Slice(lockOrder, func(i, j int) bool {
		return graphid.Less(lockOrder[i], lockOrder[j])
	})
	for _, id := range lockOrder {
		lock := tx.RLock
		if id == cmd.AssignToEntityId {
			lock = tx.WLock
		}
		if err := lock(id, ctx); err != nil {
			return err
		}
	}

	// Phase 4: Fetch AssignToEntity after locks are held
	if cmd.AssignToEntity == nil {
		switch cmd.AssignToEntityId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			assignToNode, err := mdb.Node_FetchById(cmd.AssignToEntityId, ctx)
			if err != nil {
				return err
			}
			cmd.AssignToEntity = assignToNode
		case graphid.ENTITY_TYPE_EDGE:
			assignToEdge, err := mdb.Edge_FetchById(cmd.AssignToEntityId, ctx)
			if err != nil {
				return err
			}
			cmd.AssignToEntity = assignToEdge
		default:
			return errors.New("either edge or node required to create fragment")
		}
	}

	nodes := make([]*entities.Node, len(cmd.NodeIds))
	for i, nodeId := range cmd.NodeIds {
		node, err := mdb.Node_FetchById(nodeId, ctx)
		if err != nil {
			return err
		}
		nodes[i] = node
	}
	for _, edge := range edgeObjects {
		if err := mdb.Edge_FetchNodes(edge, ctx); err != nil {
			return err
		}
	}

	fragment := entities.NewFragment(
		nodes,
		edgeObjects,
	)

	if cmd.assignToEdge != nil && cmd.assignToNode != nil {
		return errors.New("Either edge or node required to create fragment")
	}

	fragment.AssignToEntity(cmd.AssignToEntity)

	// Generate fragment Id atomically
	newId, err := mdb.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_FRAGMENT)
	if err != nil {
		return err
	}
	fragment.Id = newId

	if err := tx.WLock(fragment.Id, ctx); err != nil {
		return err
	}

	err = mdb.Fragment_Set(fragment, ctx)
	if err != nil {
		return err
	}

	// Add node inclusions (skip if it's the assigned entity to avoid duplicates)
	for _, node := range nodes {
		// Skip if this node is the assigned entity (avoid duplicate)
		if cmd.AssignToEntity.GraphId().EntityType == graphid.ENTITY_TYPE_NODE &&
			node.Id.Marshall() == cmd.AssignToEntity.GraphId().Marshall() {
			continue
		}
		err = mdb.Fragment_AddNodeInclusion(fragment.Id, node.Id, ctx)
		if err != nil {
			return err
		}
	}

	// Add edge inclusions (skip if it's the assigned entity to avoid duplicates)
	for _, edge := range edgeObjects {
		// Skip if this edge is the assigned entity (avoid duplicate)
		if cmd.AssignToEntity.GraphId().EntityType == graphid.ENTITY_TYPE_EDGE &&
			edge.Id.Marshall() == cmd.AssignToEntity.GraphId().Marshall() {
			continue
		}
		err = mdb.Fragment_AddEdgeInclusion(fragment.Id, edge.Id, ctx)
		if err != nil {
			return err
		}
	}

	cmd.AssignToEntity.SetAssignedFragment(fragment)

	switch cmd.AssignToEntity.GraphId().EntityType {
	case graphid.ENTITY_TYPE_NODE:
		err = mdb.Node_Set(fragment.AssignedEntity.(*entities.Node), ctx)
		if err != nil {
			return err
		}
	case graphid.ENTITY_TYPE_EDGE:
		err = mdb.Edge_Set(fragment.AssignedEntity.(*entities.Edge), ctx)
		if err != nil {
			return err
		}
	}
	cmd.Result = fragment
	return nil
}

type AddToFragment struct {
	txcommand

	EntityId graphid.GraphID
	Entity   entities.MetaEntity

	FragmentId graphid.GraphID
	Fragment   *entities.Fragment

	Result bool
}

func (cmd *AddToFragment) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.Entity != nil {
			cmd.EntityId = cmd.Entity.GraphId()
			cmd.Entity = nil
		}
		if cmd.Fragment != nil {
			cmd.FragmentId = cmd.Fragment.Id
			cmd.Fragment = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.Entity == nil {
		if cmd.EntityId.Undefined() {
			return errors.New("entity required")
		}

		if err := tx.RLock(cmd.EntityId, ctx); err != nil {
			return err
		}

		switch cmd.EntityId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			n, err := mdb.Node_FetchById(cmd.EntityId, ctx)
			if err != nil {
				return err
			}

			cmd.Entity = n
		case graphid.ENTITY_TYPE_EDGE:
			e, err := mdb.Edge_FetchById(cmd.EntityId, ctx)
			if err != nil {
				return err
			}

			cmd.Entity = e
		}
	}

	if cmd.Fragment == nil {
		if cmd.FragmentId.Undefined() {
			return errors.New("fragment required")
		}

		if err := tx.RLock(cmd.FragmentId, ctx); err != nil {
			return err
		}

		f, err := mdb.Fragment_FetchById(cmd.FragmentId, ctx)
		if err != nil {
			return err
		}
		cmd.Fragment = f
	}

	switch cmd.Entity.GraphId().EntityType {
	case graphid.ENTITY_TYPE_NODE:
		// Состав хранится отдельно от метаданных фрагмента.
		// Добавление не требует чтения и блокировок остальных участников.
		err := mdb.Fragment_AddNodeInclusion(cmd.Fragment.Id, cmd.Entity.GraphId(), ctx)
		if err != nil {
			return err
		}
		if cmd.Fragment.NodesFetched {
			cmd.Fragment.AddNode(cmd.Entity.(*entities.Node))
		}

	case graphid.ENTITY_TYPE_EDGE:
		err := mdb.Fragment_AddEdgeInclusion(cmd.Fragment.Id, cmd.Entity.GraphId(), ctx)
		if err != nil {
			return err
		}
		if cmd.Fragment.EdgesFetched {
			cmd.Fragment.AddEdge(cmd.Entity.(*entities.Edge))
		}
	}

	// Membership is stored in the two indexes. Rewriting the unchanged
	// fragment record would take an unnecessary exclusive owner lock.
	return nil
}

// REMOVE FROM FRAGMENT
type RemoveFromFragment struct {
	txcommand

	EntityId graphid.GraphID
	Entity   entities.MetaEntity

	FragmentId graphid.GraphID
	Fragment   *entities.Fragment

	Result bool
}

func (cmd *RemoveFromFragment) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.Entity != nil {
			cmd.EntityId = cmd.Entity.GraphId()
			cmd.Entity = nil
		}
		if cmd.Fragment != nil {
			cmd.FragmentId = cmd.Fragment.Id
			cmd.Fragment = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.Entity == nil {
		if cmd.EntityId.Undefined() {
			return errors.New("entity required")
		}

		if err := tx.RLock(cmd.EntityId, ctx); err != nil {
			return err
		}

		switch cmd.EntityId.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			n, err := mdb.Node_FetchById(cmd.EntityId, ctx)
			if err != nil {
				return err
			}

			cmd.Entity = n
		case graphid.ENTITY_TYPE_EDGE:
			e, err := mdb.Edge_FetchById(cmd.EntityId, ctx)
			if err != nil {
				return err
			}

			cmd.Entity = e
		}
	}

	if cmd.Fragment == nil {
		if cmd.FragmentId.Undefined() {
			return errors.New("fragment required")
		}

		if err := tx.RLock(cmd.FragmentId, ctx); err != nil {
			return err
		}

		f, err := mdb.Fragment_FetchById(cmd.FragmentId, ctx)
		if err != nil {
			return err
		}
		cmd.Fragment = f
	}

	switch cmd.Entity.GraphId().EntityType {
	case graphid.ENTITY_TYPE_NODE:
		err := mdb.Fragment_RemoveNodeInclusion(cmd.Fragment.Id, cmd.Entity.GraphId(), ctx)
		if err != nil {
			return err
		}

	case graphid.ENTITY_TYPE_EDGE:
		err := mdb.Fragment_RemoveEdgeInclusion(cmd.Fragment.Id, cmd.Entity.GraphId(), ctx)
		if err != nil {
			return err
		}
	}

	return nil
}

// DELETE EDGE
type DeleteEdge struct {
	txcommand

	DeleteEdge        *entities.Edge
	DeleteEdgeId      graphid.GraphID
	WithClearFragment bool

	Result bool
}

func (cmd *DeleteEdge) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.DeleteEdge != nil {
			cmd.DeleteEdgeId = cmd.DeleteEdge.GraphId()
			cmd.DeleteEdge = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.DeleteEdge == nil {
		edge, err := mdb.Edge_FetchById(cmd.DeleteEdgeId, ctx)
		if deleteTargetMissing(err) {
			cmd.Result = true
			return nil
		}
		if err != nil {
			return err
		}
		cmd.DeleteEdge = edge
	}

	err := mdb.Edge_Delete(cmd.DeleteEdge, cmd.WithClearFragment, ctx)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	cmd.Result = true
	return nil
}

// DELETE FRAGMENT
type DeleteFragment struct {
	txcommand

	DeleteFragment    *entities.Fragment
	DeleteFragmentId  graphid.GraphID
	WithClearFragment bool

	Result bool
}

func (cmd *DeleteFragment) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		if cmd.DeleteFragment != nil {
			cmd.DeleteFragmentId = cmd.DeleteFragment.Id
			cmd.DeleteFragment = nil
		}
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if cmd.DeleteFragment == nil {
		fragment, err := mdb.Fragment_FetchById(cmd.DeleteFragmentId, ctx)
		if deleteTargetMissing(err) {
			cmd.Result = true
			return nil
		}
		if err != nil {
			return err
		}
		cmd.DeleteFragment = fragment
	}

	err := mdb.Fragment_DeleteRoot(cmd.DeleteFragment, cmd.WithClearFragment, ctx)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	cmd.Result = true
	return nil
}
