package queryexec

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

var errBoundReached = errors.New("bound nesting target reached")

// Both navigation directions use the same snapshot (or projected write
// batch). A missing assignment is an empty expansion, a broken one is not.
func (e *execution) ownerFragment(owner gid) (gid, error) {
	if err := e.charge(); err != nil {
		return gid{}, err
	}
	var ids [1]gid
	valid, err := e.db.ReadMemberRecordPrefix(e.ctx, owner.EntityType, []uint64{owner.Marshall()}, ids[:])
	if err != nil {
		return gid{}, classifyReadError(err)
	}
	if valid != 1 {
		return gid{}, fmt.Errorf("%w: invalid owner %s", ErrData, owner.Text())
	}
	return ids[0], nil
}

func (e *execution) validateOwnerFragment(owner, id gid) error {
	f, err := e.requiredFragment(id)
	if err != nil {
		return err
	}
	if f.GetAssignedEntityId() != owner {
		return fmt.Errorf("%w: inconsistent owner of %s", ErrData, id.Text())
	}
	return nil
}

func (e *execution) nestingOwners(from gid, visit func(gid) error) error {
	return e.reverseMembership(from, func(id gid) error {
		f, err := e.requiredFragment(id)
		if err != nil {
			return err
		}
		owner := f.GetAssignedEntityId()
		if owner.Undefined() {
			return nil
		}
		if err := e.checkFragmentAssignment(owner, id); err != nil {
			return err
		}
		return visit(owner)
	})
}

// scratch is local to one traversal and only needed on nonterminal levels.
// The next frontier retains values, never references into this buffer.
func (e *execution) nestingMembers(owner, id gid, kind graphid.EntityType, early bool, scratch *[]gid, visit func(gid, gid) error) error {
	if err := e.validateOwnerFragment(owner, id); err != nil {
		return err
	}
	size := memberBatchSize
	if early {
		size = 1 // batchMembers grows geometrically if filters reject early rows.
	}
	return e.batchMembers(size, func(callback func(gid) error) error {
		return e.db.FragmentRepo.VisitMembersOfKind(id, kind, callback)
	}, func(k graphid.EntityType, batch []uint64) error {
		var assignments []gid
		if scratch != nil {
			if cap(*scratch) < len(batch) {
				*scratch = make([]gid, len(batch))
			}
			assignments = (*scratch)[:len(batch)]
		}
		return e.readMemberRecords(k, batch, assignments, visit)
	})
}

func (e *execution) nesting(from, bound gid, n *query.NestingStep, early bool, yield func(gid, int) error) error {
	kind := graphid.ENTITY_TYPE_NODE
	if n.Target == query.TYPE_EDGE {
		kind = graphid.ENTITY_TYPE_EDGE
	}
	emit := func(id gid, depth int) error {
		if id.EntityType != kind || !bound.Undefined() && id != bound {
			return nil
		}
		return yield(id, depth)
	}
	if n.Min == 1 && n.Max == 1 {
		if n.Up && bound.Undefined() {
			return e.nestingOwners(from, func(id gid) error { return emit(id, 1) })
		}
		owner, member := from, bound
		if n.Up {
			owner, member = member, owner
		}
		f, err := e.ownerFragment(owner)
		if err != nil || f.Undefined() {
			return err
		}
		if !bound.Undefined() {
			if err := e.validateOwnerFragment(owner, f); err != nil {
				return err
			}
			return e.seekMemberID(f, member, func(gid) error { return emit(bound, 1) })
		}
		return e.nestingMembers(owner, f, kind, early, nil, func(id, _ gid) error { return emit(id, 1) })
	}

	// Before Min, coalesce only within a depth. From Min onwards an earlier
	// visit dominates every later arrival, including for cyclic structures.
	// Charge all live frontiers, including nested invocations in yield.
	const entryBytes = 96
	initial := e.nestingBytes
	defer func() { e.nestingBytes = initial }()
	limit := e.db.Config.Query.Effective().SortMaxBytes
	reserve := func() error {
		if entryBytes > limit-e.nestingBytes {
			return &BudgetError{Reason: "sort_memory_bytes", Operator: "nesting", Limit: limit, Used: e.nestingBytes, Requested: entryBytes, Work: e.work}
		}
		e.nestingBytes += entryBytes
		return nil
	}
	seen := make(map[gid]bool)
	if n.Min == 0 {
		if err := emit(from, 0); err != nil || n.Max == 0 || from == bound {
			return err
		}
		if err := reserve(); err != nil {
			return err
		}
		seen[from] = true
	}
	type entry struct{ id, fragment gid }
	root := entry{id: from}
	if !n.Up {
		f, err := e.ownerFragment(from)
		if err != nil || f.Undefined() {
			return err
		}
		root.fragment = f
	}
	var assignments []gid
	frontier := []entry{root}
	for depth := 1; depth <= n.Max && len(frontier) > 0; depth++ {
		var next []entry
		visited := seen
		if depth < n.Min {
			visited = make(map[gid]bool)
		}
		var terminal graphid.EntityType
		var scratch *[]gid
		if depth == n.Max {
			terminal = kind
		} else if !n.Up {
			scratch = &assignments
		}
		visit := func(child, fragment gid) error {
			// A leaf below Min cannot contribute to this level or any later one.
			expandable := n.Up || !fragment.Undefined()
			if depth < n.Min && !expandable {
				return nil
			}
			if depth >= n.Min && child == bound {
				if err := emit(child, depth); err != nil {
					return err
				}
				return errBoundReached
			}
			if visited[child] {
				return nil
			}
			if err := reserve(); err != nil {
				return err
			}
			visited[child] = true
			if depth < n.Max && expandable {
				next = append(next, entry{child, fragment})
			}
			if depth >= n.Min {
				return emit(child, depth)
			}
			return nil
		}
		// Below Min the entire layer is required, even for EXISTS or LIMIT.
		short := depth >= n.Min && (early || !bound.Undefined())
		for _, parent := range frontier {
			var err error
			if n.Up {
				err = e.nestingOwners(parent.id, func(owner gid) error { return visit(owner, gid{}) })
			} else {
				err = e.nestingMembers(parent.id, parent.fragment, terminal, short, scratch, visit)
			}
			if err == errBoundReached {
				return nil
			}
			if err != nil {
				return err
			}
		}
		if depth > 1 && depth <= n.Min {
			e.nestingBytes -= len(frontier) * entryBytes
		}
		frontier = next
	}
	return nil
}
