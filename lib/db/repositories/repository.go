package repositories

import (
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
)

type Repository[T storage.Recordable] interface {
	GetByID(id graphid.GraphID) (T, error)
	Set(T) error
	Delete(id graphid.GraphID) error
	Iter(f func(T)) error
	Close() error
}
