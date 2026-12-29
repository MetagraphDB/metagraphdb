package queryexec

import (
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

// A lookup belongs to one execution attempt, not to the compiled plan.
// The first full scan still protects the namespace and the attributes it
// reads until commit. Retrying discards the entire table with the batch.
type mergeLookup struct {
	candidates map[string][2]graphid.GraphID
	from, to   graphid.GraphID
	remaining  int
	building   bool
}

// Only reuse a scan when every mutation is either MERGE on the same key
// or an assignment to a different property. A guarded write can change
// which records a later MERGE can see, even if the key stays unchanged.
func (e *execution) prepareMergeLookup(steps []query.WriteStep, rows, limit int) {
	if e.guard != nil || len(steps) == 0 {
		return
	}
	var first query.WriteStep
	merges := 0
	for _, s := range steps {
		switch s.Op {
		case query.WRITE_MERGE_NODE, query.WRITE_MERGE_EDGE:
			if merges == 0 {
				first = s
			} else if first.Op != s.Op || first.Attribute != s.Attribute {
				return
			}
			merges++
		case query.WRITE_BIND:
		case query.WRITE_SET_ATTRIBUTE:
			if merges == 0 || s.Attribute == first.Attribute {
				return
			}
		default:
			return
		}
	}
	if merges > 1 || merges == 1 && rows > 1 {
		e.mergeLookup = &mergeLookup{remaining: limit}
	}
}

func (e *execution) visitMergeCandidates(step query.WriteStep, kind graphid.EntityType, key Cell, visit func(graphid.GraphID) error) error {
	p := indexedProperty{kind, step.Attribute}
	if e.indexes.has(p) {
		e.mergeLookup = nil
		return e.indexCandidates(p, key, visit)
	}
	m := e.mergeLookup
	if m == nil {
		return e.db.VisitQueryEntities(kind, visit)
	}
	if m.candidates == nil {
		m.candidates = make(map[string][2]graphid.GraphID)
		m.building = true
		err := e.db.VisitQueryEntities(kind, visit)
		m.building = false
		return err
	}
	// Recheck candidates with the same visibility, endpoint and property
	// checks as a scan. Two distinct IDs suffice to prove ambiguity.
	for _, id := range m.candidates[rowIdentity([]Cell{key})] {
		if id.Undefined() {
			break
		}
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func (e *execution) rememberMergeCandidate(key Cell, id graphid.GraphID) {
	m := e.mergeLookup
	if m == nil || m.candidates == nil || key.Null {
		return
	}
	// Reserve room for two IDs, map overhead and the typed key. On pressure
	// abandon the optimization and finish the current scan normally.
	const entry = 128
	if len(key.String) > m.remaining-entry {
		e.mergeLookup = nil
		return
	}
	encoded := rowIdentity([]Cell{key})
	pair := m.candidates[encoded]
	if pair[0].Undefined() {
		size := entry + len(encoded)
		if size > m.remaining {
			e.mergeLookup = nil
			return
		}
		pair[0] = id
		m.remaining -= size
	} else if pair[1].Undefined() {
		pair[1] = id
	} else {
		return
	}
	m.candidates[encoded] = pair
}
