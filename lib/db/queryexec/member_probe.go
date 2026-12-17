package queryexec

import (
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

const maxMemberProbeFragments = 8

type memberProbe struct {
	members  map[graphid.GraphID]struct{}
	complete bool
}

// probeMemberID reuses members already validated in this snapshot. A miss
// needs a complete scan, but a hit can stop at the first matching member.
func (e *execution) probeMemberID(p *query.Predicate, outer bindings) (truth, error, bool) {
	fragment, slot, ok := memberProbeInputs(p)
	if !ok || slot >= len(outer) || outer[slot].Null {
		return unknown, nil, false
	}
	probe := e.memberProbes[fragment]
	if probe == nil {
		if len(e.memberProbes) == maxMemberProbeFragments {
			return unknown, nil, false
		}
		probe = &memberProbe{members: make(map[graphid.GraphID]struct{})}
		if e.memberProbes == nil {
			e.memberProbes = make(map[graphid.GraphID]*memberProbe)
		}
		e.memberProbes[fragment] = probe
	}
	target := outer[slot].GraphID
	_, found := probe.members[target]
	if found || probe.complete {
		if err := e.charge(); err != nil {
			return unknown, err, true
		}
		return truthOf(found), nil, true
	}

	err := e.stream(p.Stream, outer, func(member value) error {
		if err := e.charge(); err != nil {
			return err
		}
		// Each added ID consumes work, so the query budget also bounds this map.
		probe.members[member.GraphID] = struct{}{}
		if member.GraphID == target {
			return errExistsMatch
		}
		return nil
	})
	switch err {
	case errExistsMatch:
		return yes, nil, true
	case nil:
		probe.complete = true
		return no, nil, true
	default:
		return unknown, err, true
	}
}

func memberProbeInputs(p *query.Predicate) (graphid.GraphID, int, bool) {
	var zero graphid.GraphID
	if p.Pattern != nil || p.Stream.Kind() != query.OP_MEMBERS || p.Condition == nil || p.Condition.Op != query.PRED_EQUAL {
		return zero, 0, false
	}
	source := p.Stream.Input()
	if source.Kind() != query.OP_SEEK {
		return zero, 0, false
	}
	id := source.Input()
	if id.Kind() != query.OP_PARAMETER && id.Kind() != query.OP_ID_LITERAL {
		return zero, 0, false
	}
	left, right := p.Condition.Left, p.Condition.Right
	if left.Kind() != query.OP_FIELD_ID || right.Kind() != query.OP_FIELD_ID ||
		left.Input().Kind() != query.OP_BINDING || right.Input().Kind() != query.OP_BINDING {
		return zero, 0, false
	}
	outer, inner := left.Input().BindingIndex(), right.Input().BindingIndex()
	if outer == p.StreamSlot {
		outer, inner = inner, outer
	}
	if outer >= p.StreamSlot || inner != p.StreamSlot {
		return zero, 0, false
	}
	return id.GraphID(), outer, true
}
