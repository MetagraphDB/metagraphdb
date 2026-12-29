package database

import (
	"context"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func (db *MetagraphDb) setAttributeHead(owner entities.MetaEntity, id graphid.GraphID) error {
	switch owner.GraphId().EntityType {
	case graphid.ENTITY_TYPE_NODE:
		owner.SetFirstAttributeId(id)
		return db.NodeRepo.Set(owner.(*entities.Node))
	case graphid.ENTITY_TYPE_EDGE:
		owner.SetFirstAttributeId(id)
		return db.EdgeRepo.SetAttributeHead(owner.GraphId(), id)
	}
	return nil
}

// AttributeWriter reuses a validated chain for consecutive updates to one
// owner in an indexed write batch. Other operations must not edit that owner
// while the writer is in use.
type AttributeWriter struct {
	db     *MetagraphDb
	owner  entities.MetaEntity
	byName map[string]*entities.Attribute
	tail   *entities.Attribute
}

func (db *MetagraphDb) NewAttributeWriter(owner entities.MetaEntity) *AttributeWriter {
	return &AttributeWriter{db: db, owner: owner}
}

func (w *AttributeWriter) Set(name string, kind entities.AttributeType, value any) error {
	// A standalone caller cannot keep a cached attribute chain across commits.
	if w.db.IsDirect() {
		return w.db.withAttributeOwner(context.Background(), w.owner.GraphId(), func(db *MetagraphDb, owner entities.MetaEntity) error {
			return db.NewAttributeWriter(owner).Set(name, kind, value)
		})
	}
	attr := entities.NewAttribute(name, kind, value, nil, nil, w.owner)
	if err := attr.ValidateForRecord(w.db.Config.Query.Effective().AttributeRecordMaxBytes); err != nil {
		return err
	}
	if w.byName == nil {
		w.byName = make(map[string]*entities.Attribute)
		// The owner is already locked and loaded in this batch. Validate
		// its links once, without looking up the owner again for the head.
		err := w.db.VisitAttributesFromHead(w.owner.GraphId(), w.owner.GetFirstAttributeId(), func(current *entities.Attribute) (bool, error) {
			if _, found := w.byName[current.Name]; !found {
				w.byName[current.Name] = current
			}
			w.tail = current
			return true, nil
		})
		if err != nil {
			return err
		}
	}
	if current, found := w.byName[name]; found {
		if !compatibleAttributeTypes(current.AttrType, kind) {
			return ErrAttributeTypeChange
		}
		current.AttrType, current.Value = kind, value
		return w.db.AttributeRepo.Set(current)
	}

	id, err := w.db.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_ATTRIBUTE)
	if err != nil {
		return err
	}
	attr.SetGraphId(id)
	if w.tail == nil {
		if err := w.db.setAttributeHead(w.owner, id); err != nil {
			return err
		}
	} else {
		w.tail.SetNextAttribute(attr)
		attr.SetPrevAttribute(w.tail)
		if err := w.db.AttributeRepo.Set(w.tail); err != nil {
			return err
		}
	}
	if err := w.db.AttributeRepo.Set(attr); err != nil {
		return err
	}
	w.byName[name], w.tail = attr, attr
	return nil
}

// A stored NULL has no concrete type. Setting a non-null value establishes it.
func compatibleAttributeTypes(a, b entities.AttributeType) bool {
	return a == b || a == entities.AttributeTypeNull || b == entities.AttributeTypeNull
}
