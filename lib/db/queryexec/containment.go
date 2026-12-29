package queryexec

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

func (e *execution) containingFragments(entity graphid.GraphID, transitive bool, maxDepth int, yield func(value) error) error {
	// Both reverse index layouts enumerate each member ID once.
	if !transitive || maxDepth == 1 {
		return e.reverseMembership(entity, func(id graphid.GraphID) error {
			if _, err := e.requiredFragment(id); err != nil {
				return err
			}
			return yield(containingValue(id, 1))
		})
	}

	// Emit on first discovery in breadth-first order. Only owners whose
	// parents can still be reached belong in the next frontier.
	const fragmentBytes = 80 // seen entry and space for both frontiers
	limit := e.db.Config.Query.Effective().SortMaxBytes
	seen := make(map[graphid.GraphID]struct{})
	frontier := []graphid.GraphID{entity}
	var next []graphid.GraphID
	for depth := 1; len(frontier) > 0; depth++ {
		for _, owner := range frontier {
			err := e.reverseMembership(owner, func(id graphid.GraphID) error {
				if _, ok := seen[id]; ok {
					return nil
				}
				if len(seen) >= limit/fragmentBytes {
					return &BudgetError{Reason: "sort_memory_bytes", Operator: "containing_fragments", Limit: limit, Used: len(seen) * fragmentBytes, Requested: fragmentBytes, Work: e.work}
				}
				seen[id] = struct{}{}
				fragment, err := e.requiredFragment(id)
				if err != nil {
					return err
				}
				if maxDepth == 0 || depth < maxDepth {
					assigned := fragment.GetAssignedEntityId()
					if !assigned.Undefined() {
						if err := e.checkFragmentAssignment(assigned, fragment.Id); err != nil {
							return err
						}
						next = append(next, assigned)
					}
				}
				return yield(containingValue(id, int64(depth)))
			})
			if err != nil {
				return err
			}
		}
		frontier, next = next, frontier[:0]
	}
	return nil
}

func (e *execution) reverseMembership(entity graphid.GraphID, visit func(graphid.GraphID) error) error {
	return classifyReadError(e.db.FragmentRepo.VisitContainingFragments(entity, func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		return visit(id)
	}))
}

func (e *execution) requiredFragment(id graphid.GraphID) (*entities.Fragment, error) {
	if err := e.charge(); err != nil {
		return nil, err
	}
	fragment, err := e.db.FragmentRepo.GetByID(id)
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		return nil, fmt.Errorf("%w: cannot read required fragment %s: %w", ErrData, id.Text(), err)
	}
	return fragment, classifyReadError(err)
}

func (e *execution) checkFragmentAssignment(entity, fragment graphid.GraphID) error {
	if err := e.charge(); err != nil {
		return err
	}
	if entity.EntityType != graphid.ENTITY_TYPE_NODE && entity.EntityType != graphid.ENTITY_TYPE_EDGE {
		return fmt.Errorf("%w: invalid entity assignment of %s", ErrData, fragment.Text())
	}
	raw := entity.Marshall()
	assignments := make(map[uint64]graphid.GraphID, 1)
	if err := e.db.ReadMemberFragments(e.ctx, entity.EntityType, []uint64{raw}, assignments); err != nil {
		return classifyReadError(err)
	}
	if assignments[raw] != fragment {
		return fmt.Errorf("%w: inconsistent entity assignment of %s", ErrData, fragment.Text())
	}
	return nil
}

func containingValue(id graphid.GraphID, depth int64) value {
	return value{Cell: Cell{Type: query.TYPE_FRAGMENT, GraphID: id}, depth: depth}
}
