package repositories

import (
	"errors"
	"fmt"
	"reflect"

	log "github.com/sirupsen/logrus"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

type EntityRepo[T storage.Recordable] struct {
	graphDelete    func(graphid.GraphID) error
	storageManager *storage.PebbleStore
	unmarshaller   func(*storage.Record) (T, error)
	owned          *storage.PebbleDB
}

func NewPersistentRepo[T storage.Recordable](path string, decode func(*storage.Record) (T, error)) (*EntityRepo[T], error) {
	engine, err := storage.OpenPebble(path, "keys", false)
	if err != nil {
		return nil, err
	}
	result := NewPebbleEntityRepo(engine.DirectView(), storage.PebbleNodes, decode)
	result.owned = engine
	return result, nil
}

func (er *EntityRepo[T]) Set(entity T) (err error) {
	entityRecord, err := entity.ToRecord()
	if err != nil {
		return err
	}
	log.WithFields(log.Fields{"repository": reflect.TypeOf(er), "id": entityRecord.Id()}).Trace("Set entity")
	if attr, ok := any(entity).(*entities.Attribute); ok {
		return er.storageManager.PutOwned(*entityRecord, attr.GetEntityId().Marshall())
	}
	return er.storageManager.Put(*entityRecord)
}

func (er *EntityRepo[T]) Delete(id graphid.GraphID) (err error) {
	if er.graphDelete != nil {
		return er.graphDelete(id)
	}
	idUint64 := id.Marshall()
	log.WithFields(log.Fields{"repository": reflect.TypeOf(er), "id": idUint64}).Trace("Delete entity")
	err = er.storageManager.Delete(idUint64)
	return
}

func (er *EntityRepo[T]) GetByID(id graphid.GraphID) (ent T, err error) {
	log.WithFields(log.Fields{"repository": reflect.TypeOf(er), "id": id.Marshall()}).Trace("Get by id")

	entityRecord, err := er.storageManager.Get(id.Marshall())
	if err != nil {
		if errors.Is(err, storage.ErrKeyNotFound) {
			err = NewErrEntityNotFound(id)
		}
		return
	}

	entity, err := er.unmarshaller(entityRecord)
	if err != nil {
		return entity, fmt.Errorf("%w: %w", ErrInvalidData, err)
	}

	return entity, nil
}

func (er *EntityRepo[T]) Iter(f func(T)) error {
	log.WithFields(log.Fields{"repository": reflect.TypeOf(er)}).Trace("Iter")
	iter := er.storageManager.Iter()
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
		entity, marshallingError := er.unmarshaller(storage.NewRecord(key, i.Value()))
		if marshallingError != nil {
			return marshallingError
		}

		f(entity)
	}

	return nil
}

func (er *EntityRepo[T]) Close() error {
	if er.owned != nil {
		return er.owned.Close()
	}
	return nil
}
