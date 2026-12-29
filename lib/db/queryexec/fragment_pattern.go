package queryexec

import (
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

// Members shared by distinct fragments can be visited more than once. Each
// fragment is visited only at its shallowest level, even in cyclic hierarchies.
func (e *execution) combinedFragmentMembers(root graphid.GraphID, depth int, visit func(graphid.GraphID) error) error {
	if depth == 0 || depth == 1 {
		return e.directMembers(root, visit)
	}
	limit := e.db.Config.Query.Effective().SortMaxBytes
	return e.fragmentBreadthLimited(root, depth, limit, func(id graphid.GraphID, _ int) error {
		return e.directMembers(id, visit)
	})
}

// Transitive membership must be complete before expanding the first anchor.
// Keep encounter order so short-circuiting and work limits are reproducible.
func (e *execution) patternScope(root graphid.GraphID, depth int, bound bool) (*repo.FragmentMembership, []graphid.GraphID, error) {
	// Point checks require a snapshot. A WRITE sees its own preceding changes
	// through the batch, so build a bounded membership set for it as well.
	if e.readOnly && (depth == 0 || depth == 1) {
		scope, err := e.db.FragmentRepo.SnapshotMembership(root)
		return scope, nil, classifyReadError(err)
	}
	var starts []graphid.GraphID
	included := make(map[uint64]bool)
	limit, used := e.db.Config.Query.Effective().SortMaxBytes, 0
	err := e.combinedFragmentMembers(root, depth, func(id graphid.GraphID) error {
		raw := id.Marshall()
		if included[raw] {
			return nil
		}
		size := 24
		start := !bound && id.EntityType == graphid.ENTITY_TYPE_NODE
		if start {
			size += 24
		}
		if size > limit-used {
			return &BudgetError{Reason: "sort_memory_bytes", Operator: "fragment_pattern", Limit: limit, Used: used, Requested: size, Work: e.work}
		}
		used += size
		included[raw] = true
		if start {
			starts = append(starts, id)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	has := func(raw uint64) (bool, error) { return included[raw], nil }
	return &repo.FragmentMembership{ContainsNode: has, ContainsEdge: has}, starts, nil
}

func (e *execution) hasFragmentPattern(p *query.Predicate, outer bindings) (truth, error) {
	f, err := e.scalar(p.Left, outer)
	if err != nil {
		return unknown, err
	}
	seed := p.Pattern.FragmentSeed()
	if f.Null {
		if seed.Exists {
			return no, nil
		}
		return unknown, nil
	}
	depth := p.Left.FragmentDepth()
	scope, starts, err := e.patternScope(f.GraphID, depth, seed.Bound)
	if err != nil {
		return unknown, err
	}
	// Scoped expansion checks the edge and target. Externally bound branch
	// roots have no incoming expansion, so they need an explicit check.
	check := func(slot int) (bool, error) {
		if outer[slot].Null {
			return false, nil
		}
		return e.included(scope.ContainsNode, outer[slot].GraphID.Marshall())
	}
	for _, slot := range seed.OuterStarts {
		if ok, err := check(slot); err != nil || !ok {
			return no, err
		}
	}
	previous := e.countScope
	e.countScope = scope
	defer func() { e.countScope = previous }()
	initial := make(bindings, p.Pattern.BindingCount())
	copy(initial, outer)
	visit := func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		if ok, err := e.matchesProperties(id, seed.Properties); err != nil || !ok {
			return err
		}
		if !seed.Bound {
			initial[seed.Slot] = nodeBinding(id)
		}
		return e.fixedMatchesBatched(initial, scope, p.Pattern, matchOptions{earlyNesting: true}, func(row bindings) error {
			pass, err := e.accepts(p.Condition, row, scope)
			if err == nil && pass {
				return errExistsMatch
			}
			return err
		})
	}
	switch {
	case seed.Bound:
		if ok, err := check(seed.Slot); err != nil || !ok {
			return no, err
		}
		err = visit(outer[seed.Slot].GraphID)
	case e.readOnly && (depth == 0 || depth == 1):
		err = e.fragmentMemberBatches(f.GraphID, func(kind graphid.EntityType, batch []uint64) error {
			if kind != graphid.ENTITY_TYPE_NODE {
				return nil
			}
			return e.readMemberIDs(kind, batch, visit)
		})
	default:
		for _, id := range starts {
			if err = visit(id); err != nil {
				break
			}
		}
	}
	if err == errExistsMatch {
		return yes, nil
	}
	if err != nil {
		return unknown, err
	}
	return no, nil
}
