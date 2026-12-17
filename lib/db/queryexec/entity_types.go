package queryexec

import (
	"encoding/binary"
	"slices"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	"metagraph-db/lib/query"
)

// A sorted list of catalog generations is stored with each typed entity.
// It is local to the owner: a typed source still scans nodes or edges.
type typeAssignments struct {
	owner graphid.GraphID
	ids   []uint64
}

func (e *execution) entityAssignments(id graphid.GraphID) ([]uint64, error) {
	if e.lastAssignments.owner == id {
		return e.lastAssignments.ids, nil
	}
	raw, err := e.db.Metastore.Retrieve(metastore.EntityTypesKey(id))
	if err != nil {
		return nil, err
	}
	var ids []uint64
	if raw != nil {
		data, ok := raw.([]byte)
		if !ok || len(data)%8 != 0 {
			return nil, ErrData
		}
		if err := e.chargeWork(len(data) / 8); err != nil {
			return nil, err
		}
		ids = make([]uint64, len(data)/8)
		for i := range ids {
			ids[i] = binary.BigEndian.Uint64(data[i*8:])
			if ids[i] == 0 || i > 0 && ids[i] <= ids[i-1] {
				return nil, ErrData
			}
		}
	}
	e.lastAssignments = typeAssignments{owner: id, ids: ids}
	return ids, nil
}

func (e *execution) hasEntityType(id graphid.GraphID, typ *query.Constraint) (bool, error) {
	if err := e.charge(); err != nil {
		return false, err
	}
	if id.EntityType != typ.Kind {
		return false, nil
	}
	if !typ.Explicit {
		return e.accepts(typ.Filter, bindings{writeBinding(id)}, nil)
	}
	ids, err := e.entityAssignments(id)
	if err != nil {
		return false, err
	}
	_, found := slices.BinarySearch(ids, typ.TypeID)
	return found, nil
}

// The caller has checked existence and membership in the same write batch.
// A DROP invalidates its generation immediately; prune retired generations
// on the next assignment change, without scanning the graph at DROP time.
func (e *execution) setEntityType(id graphid.GraphID, typ *query.Constraint, add bool) error {
	if !typ.Explicit || typ.Kind != id.EntityType || !e.activeTypeIDs[typ.TypeID] {
		return ErrPrecondition
	}
	ids, err := e.entityAssignments(id)
	if err != nil {
		return err
	}
	if err = e.chargeWork(len(ids) + 1); err != nil {
		return err
	}
	ids = slices.DeleteFunc(ids, func(t uint64) bool {
		return !e.activeTypeIDs[t] || t == typ.TypeID
	})
	if add {
		at, _ := slices.BinarySearch(ids, typ.TypeID)
		ids = slices.Insert(ids, at, typ.TypeID)
	}
	e.lastAssignments = typeAssignments{owner: id, ids: ids}
	key := metastore.EntityTypesKey(id)
	if len(ids) == 0 {
		return e.db.Metastore.Delete(key)
	}
	data := make([]byte, len(ids)*8)
	for i, t := range ids {
		binary.BigEndian.PutUint64(data[i*8:], t)
	}
	return e.db.Metastore.Store(key, data)
}
