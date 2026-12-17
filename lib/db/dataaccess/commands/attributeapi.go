package commands

import (
	"context"
	"errors"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

type SetAttribute struct {
	txcommand

	ToEntityId    graphid.GraphID
	AttrName      string
	AttributeType entities.AttributeType
	Value         any

	Result *entities.Attribute
}

func (cmd *SetAttribute) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if err := tx.WLock(cmd.ToEntityId, ctx); err != nil {
		return err
	}

	var entity entities.MetaEntity
	var err error

	switch cmd.ToEntityId.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		entity, err = mdb.Node_FetchById(cmd.ToEntityId, ctx)
		if err != nil {
			return err
		}
	case graphid.ENTITY_TYPE_EDGE:
		entity, err = mdb.Edge_FetchById(cmd.ToEntityId, ctx)
		if err != nil {
			return err
		}
	}

	attr := entities.NewAttribute(cmd.AttrName, cmd.AttributeType, cmd.Value, nil, nil, entity)
	if err := mdb.Attribute_SetToEntity(entity, attr, ctx); err != nil {
		return err
	}
	cmd.Result = attr
	return nil
}

type GetAllAttributes struct {
	txcommand

	EntityId graphid.GraphID

	Result []*entities.Attribute
}

func (cmd *GetAllAttributes) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if err := tx.RLock(cmd.EntityId, ctx); err != nil {
		return err
	}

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
	}

	firstAttr, err := mdb.Attribute_FetchFullTreeByEntity(entity, ctx)
	if err != nil {
		return err
	}
	attrs := make([]*entities.Attribute, 0)
	if firstAttr == nil {
		cmd.Result = attrs
		return nil
	}

	currentAttr := firstAttr

	for {
		if currentAttr == nil {
			break
		}
		attrs = append(attrs, currentAttr)
		currentAttr = currentAttr.NextAttribute
	}

	cmd.Result = attrs
	return nil
}

type GetAttributeByName struct {
	txcommand

	EntityId graphid.GraphID
	AttrName entities.AttributeName

	Result *entities.Attribute
}

func (cmd *GetAttributeByName) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, false)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if err := tx.RLock(cmd.EntityId, ctx); err != nil {
		return err
	}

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
	}

	firstAttr, err := mdb.Attribute_FetchFullTreeByEntity(entity, ctx)
	if err != nil {
		return err
	}

	if firstAttr == nil {
		return errors.New("attribute not found")
	}

	currentAttr := firstAttr

	for {
		if currentAttr == nil {
			break
		} else if currentAttr.Name == cmd.AttrName {
			cmd.Result = currentAttr
			return nil
		}

		currentAttr = currentAttr.NextAttribute
	}

	return errors.New("attribute not found")
}

type DeleteAttribute struct {
	txcommand

	DeleteAttributeName entities.AttributeName
	EntityId            graphid.GraphID
	Entity              entities.MetaEntity

	Result bool
}

func (cmd *DeleteAttribute) Execute(mdb *db.MetagraphDb, ctx context.Context) error {
	if mdb.IsDirect() {
		return runStandalone(cmd, mdb, ctx, true)
	}
	tx, ctx := mdb.Tx(ctx)
	defer cmd.ReleaseLocked(mdb, tx, ctx)

	if err := tx.WLock(cmd.EntityId, ctx); err != nil {
		return err
	}

	var entity entities.MetaEntity
	var err error

	switch cmd.EntityId.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		entity, err = mdb.Node_FetchById(cmd.EntityId, ctx)
	case graphid.ENTITY_TYPE_EDGE:
		entity, err = mdb.Edge_FetchById(cmd.EntityId, ctx)
	}
	if deleteTargetMissing(err) {
		cmd.Result = true
		return nil
	}
	if err != nil {
		return err
	}

	if err := mdb.Attribute_Delete(entity, cmd.DeleteAttributeName, ctx); err != nil {
		return err
	}

	cmd.Result = true
	return nil
}
