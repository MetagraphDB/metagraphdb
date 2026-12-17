package database

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/storage"
)

var ErrAttributeTypeChange = errors.New("can not change type of attribute")

// ScanQueryAttributes scans the attribute records in this snapshot once.
func (db *MetagraphDb) ScanQueryAttributes(kind graphid.EntityType, name string, charge func() error, visit func(entities.QueryAttribute) error) error {
	store := storage.NewPebbleStore(db.pebbleView, storage.PebbleAttributes)
	return store.VisitValues(func(data []byte) error {
		if err := charge(); err != nil {
			return err
		}
		attr, err := entities.AttributeForQuery(data, name, kind)
		if err != nil {
			return fmt.Errorf("%w: %w", repo.ErrInvalidData, err)
		}
		if attr.Owner.Undefined() {
			return nil
		}
		return visit(attr)
	})
}

// VisitAttributes follows the current view's attribute links. Returning false stops the scan.
func (db *MetagraphDb) VisitAttributes(entity graphid.GraphID, visit func(*entities.Attribute) (bool, error)) error {
	var id graphid.GraphID
	var err error
	switch entity.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		id, err = db.ReadNodeAttributeHead(entity)
	case graphid.ENTITY_TYPE_EDGE:
		id, err = db.ReadEdgeAttributeHead(entity)
	default:
		return fmt.Errorf("%w: invalid attribute owner kind", repo.ErrInvalidData)
	}
	if err != nil {
		return err
	}
	return db.VisitAttributesFromHead(entity, id, visit)
}

// VisitAttributesFromHead uses the first link already read from the same
// snapshot as the attribute chain.
func (db *MetagraphDb) VisitAttributesFromHead(entity, id graphid.GraphID, visit func(*entities.Attribute) (bool, error)) error {
	if !id.Undefined() && id.EntityType != graphid.ENTITY_TYPE_ATTRIBUTE {
		return fmt.Errorf("%w: invalid attribute head for %s", repo.ErrInvalidData, entity.Text())
	}
	var previous graphid.GraphID
	for !id.Undefined() {
		attr, err := db.ReadAttributeLink(id)
		if err != nil {
			return requiredRecord(err)
		}
		if attr.GetEntityId() != entity || attr.GetPrevAttrId() != previous {
			return fmt.Errorf("%w: invalid attribute chain at %s", repo.ErrInvalidData, id.Text())
		}
		more, err := visit(attr)
		if err != nil || !more {
			return err
		}
		previous, id = id, attr.GetNextAttrId()
	}
	return nil
}

func (db *MetagraphDb) strictAttributeTree(entity graphid.GraphID) (*entities.Attribute, error) {
	var head, previous *entities.Attribute
	err := db.VisitAttributes(entity, func(attr *entities.Attribute) (bool, error) {
		if head == nil {
			head = attr
		} else {
			previous.SetNextAttribute(attr)
			attr.SetPrevAttribute(previous)
		}
		previous = attr
		return true, nil
	})
	return head, err
}

func requiredRecord(err error) error {
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", repo.ErrInvalidData, missing)
	}
	return err
}

func (db *MetagraphDb) linkedRecordError(err error) error {
	if db.strictWrite {
		return requiredRecord(err)
	}
	return err
}
