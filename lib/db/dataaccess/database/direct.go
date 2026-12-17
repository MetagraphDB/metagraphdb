package database

import (
	"context"
	"errors"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
)

// A direct repository delete must re-read the target after taking its lock.
// In particular an edge might have committed while a node deletion waited.
func (db *MetagraphDb) deleteDirect(id graphid.GraphID) error {
	return db.deleteGraphEntity(context.Background(), id, false)
}

func (db *MetagraphDb) deleteGraphEntity(ctx context.Context, id graphid.GraphID, cascade bool) error {
	return db.WithStorageRequest(ctx, true, func(w *MetagraphDb) error {
		if err := w.pebbleView.LockEntity(id.Marshall(), true); err != nil {
			return err
		}
		var missing repo.ErrEntityNotFound
		switch id.EntityType {
		case graphid.ENTITY_TYPE_NODE:
			node, err := w.NodeRepo.GetByID(id)
			if errors.As(err, &missing) {
				return nil
			}
			if err != nil {
				return err
			}
			return w.Node_Delete(node, cascade, ctx)
		case graphid.ENTITY_TYPE_EDGE:
			edge, err := w.EdgeRepo.GetByID(id)
			if errors.As(err, &missing) {
				return nil
			}
			if err != nil {
				return err
			}
			return w.Edge_Delete(edge, cascade, ctx)
		case graphid.ENTITY_TYPE_FRAGMENT:
			f, err := w.FragmentRepo.GetByID(id)
			if errors.As(err, &missing) {
				return nil
			}
			if err != nil {
				return err
			}
			if f.GetAssignedEntityId().Undefined() {
				return w.FragmentRepo.Delete(id)
			}
			return w.Fragment_DeleteRoot(f, cascade, ctx)
		case graphid.ENTITY_TYPE_ATTRIBUTE:
			attr, err := w.AttributeRepo.GetByID(id)
			if errors.As(err, &missing) {
				return nil
			}
			if err != nil {
				return err
			}
			return w.withAttributeOwner(ctx, attr.GetEntityId(), func(request *MetagraphDb, owner entities.MetaEntity) error {
				return request.Attribute_Delete(owner, attr.Name, ctx)
			})
		}
		return graphid.ErrGIDParsing_IncorrectEntityType
	})
}

// Re-read the owner under its lock: the caller's object may predate a
// concurrent update of the first attribute or removal of the owner itself.
func (db *MetagraphDb) withAttributeOwner(ctx context.Context, id graphid.GraphID, run func(*MetagraphDb, entities.MetaEntity) error) error {
	if db.IsDirect() {
		return db.WithStorageRequest(ctx, true, func(w *MetagraphDb) error {
			return w.withAttributeOwner(ctx, id, run)
		})
	}
	if err := db.pebbleView.LockEntity(id.Marshall(), true); err != nil {
		return err
	}
	var owner entities.MetaEntity
	var err error
	switch id.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		owner, err = db.NodeRepo.GetByID(id)
	case graphid.ENTITY_TYPE_EDGE:
		owner, err = db.EdgeRepo.GetByID(id)
	default:
		return repo.ErrInvalidData
	}
	if err != nil {
		return err
	}
	return run(db, owner)
}
