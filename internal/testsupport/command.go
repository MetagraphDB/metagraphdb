// Package testsupport exposes command adapters for in-process tests.
package testsupport

import (
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
)

type CommandFixture struct {
	Mdb *db.MetagraphDb
}

func RecordIDs[T interface{ GraphId() graphid.GraphID }](repo interface{ Iter(func(T)) error }) (ids []graphid.GraphID, err error) {
	err = repo.Iter(func(v T) { ids = append(ids, v.GraphId()) })
	return ids, err
}
