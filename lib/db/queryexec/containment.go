package queryexec

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

type containingFragment struct {
	id    graphid.GraphID
	depth int64
}

func (e *execution) containingFragments(entity graphid.GraphID, transitive bool, maxDepth int, yield func(value) error) error {
	if !transitive {
		return e.reverseMembership(entity, func(id graphid.GraphID) error {
			if _, err := e.requiredFragment(id); err != nil {
				return err
			}
			return yield(containingValue(id, 1))
		})
	}

	// Breadth-first discovery assigns the shortest depth on the first visit.
	var fragments []containingFragment
	seen := make(map[graphid.GraphID]bool)
	discover := func(id graphid.GraphID, depth int64) {
		if seen[id] {
			return
		}
		seen[id] = true
		fragments = append(fragments, containingFragment{id: id, depth: depth})
	}
	if err := e.reverseMembership(entity, func(id graphid.GraphID) error {
		discover(id, 1)
		return nil
	}); err != nil {
		return err
	}
	for i := 0; i < len(fragments); i++ {
		found := fragments[i]
		fragment, err := e.requiredFragment(found.id)
		if err != nil {
			return err
		}
		if maxDepth > 0 && found.depth >= int64(maxDepth) {
			continue
		}
		assigned := fragment.GetAssignedEntityId()
		if assigned.Undefined() {
			continue
		}
		if err := e.checkFragmentAssignment(assigned, fragment.Id); err != nil {
			return err
		}
		if err := e.reverseMembership(assigned, func(id graphid.GraphID) error {
			discover(id, found.depth+1)
			return nil
		}); err != nil {
			return err
		}
	}
	for _, fragment := range fragments {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		if err := yield(containingValue(fragment.id, fragment.depth)); err != nil {
			return err
		}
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
