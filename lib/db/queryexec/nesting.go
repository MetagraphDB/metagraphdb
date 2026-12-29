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
	id := ids[0]
	if id.Undefined() {
		return gid{}, nil
	}
	f, err := e.requiredFragment(id)
	if err != nil {
		return gid{}, err
	}
	if f.GetAssignedEntityId() != owner {
		return gid{}, fmt.Errorf("%w: inconsistent owner of %s", ErrData, id.Text())
	}
	return id, nil
}

func (e *execution) directNesting(from gid, up bool, kind graphid.EntityType, visit func(gid) error) error {
	if up {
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
	id, err := e.ownerFragment(from)
	if err != nil || id.Undefined() {
		return err
	}
	// Yield the first result immediately, then grow record batches for wide layers.
	return e.batchMembers(1, func(callback func(gid) error) error {
		return e.db.FragmentRepo.VisitMembersOfKind(id, kind, callback)
	}, func(k graphid.EntityType, batch []uint64) error {
		return e.readMemberIDs(k, batch, visit)
	})
}

func (e *execution) nesting(from, bound gid, n *query.NestingStep, yield func(gid, int) error) error {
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
		if !bound.Undefined() {
			owner, member := from, bound
			if n.Up {
				owner, member = member, owner
			}
			f, err := e.ownerFragment(owner)
			if err != nil || f.Undefined() {
				return err
			}
			return e.seekMemberID(f, member, func(gid) error { return emit(bound, 1) })
		}
		return e.directNesting(from, n.Up, kind, func(id gid) error { return emit(id, 1) })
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
	frontier := []gid{from}
	for depth := 1; depth <= n.Max && len(frontier) > 0; depth++ {
		var next []gid
		visited := seen
		if depth < n.Min {
			visited = make(map[gid]bool)
		}
		var terminal graphid.EntityType
		if depth == n.Max {
			terminal = kind
		}
		for _, id := range frontier {
			err := e.directNesting(id, n.Up, terminal, func(child gid) error {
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
				if depth < n.Max {
					next = append(next, child)
				}
				if depth >= n.Min {
					return emit(child, depth)
				}
				return nil
			})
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
