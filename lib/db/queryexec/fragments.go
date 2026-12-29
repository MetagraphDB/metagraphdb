package queryexec

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

const memberBatchSize = 4096

func (e *execution) fragmentMemberBatches(fragment graphid.GraphID, read func(graphid.EntityType, []uint64) error) error {
	return e.batchMembers(memberBatchSize, func(visit func(graphid.GraphID) error) error {
		return e.db.FragmentRepo.VisitMembers(fragment, visit)
	}, read)
}

func (e *execution) batchMembers(size int, stream func(func(graphid.GraphID) error) error, read func(graphid.EntityType, []uint64) error) error {
	batch := make([]uint64, 0, 16)
	var batchType graphid.EntityType
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := read(batchType, batch)
		size = min(memberBatchSize, size*4)
		batch = batch[:0]
		return err
	}
	err := stream(func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		if len(batch) != 0 && (batchType != id.EntityType || len(batch) == size) {
			if err := flush(); err != nil {
				return err
			}
		}
		batchType = id.EntityType
		batch = append(batch, id.Marshall())
		return nil
	})
	if err != nil {
		return classifyReadError(err)
	}
	return flush()
}

func (e *execution) seekFragmentMember(fragment *query.Expr, row bindings, member graphid.GraphID, yield func(graphid.GraphID) error) error {
	root, err := e.scalar(fragment, row)
	if err != nil || root.Null {
		return err
	}
	return e.seekMemberID(root.GraphID, member, yield)
}

func (e *execution) seekMemberID(root, member graphid.GraphID, yield func(graphid.GraphID) error) error {
	kind := member.EntityType
	if kind != graphid.ENTITY_TYPE_NODE && kind != graphid.ENTITY_TYPE_EDGE {
		return nil
	}
	// A projected graph or a private WRITE batch can have pending block
	// changes. The cached snapshot check is only valid on an immutable view.
	if !e.readOnly || e.view != nil {
		if err := e.charge(); err != nil {
			return err
		}
		check := e.db.FragmentRepo.NodeExistsInFragment
		if kind == graphid.ENTITY_TYPE_EDGE {
			check = e.db.FragmentRepo.EdgeExistsInFragment
		}
		found, err := check(root, member)
		if err != nil || !found {
			return classifyReadError(err)
		}
		return e.readMemberIDs(kind, []uint64{member.Marshall()}, yield)
	}
	scope, err := e.db.FragmentRepo.SnapshotMembership(root)
	if err != nil {
		return classifyReadError(err)
	}
	check := scope.ContainsNode
	if kind == graphid.ENTITY_TYPE_EDGE {
		check = scope.ContainsEdge
	}
	found, err := e.included(check, member.Marshall())
	if err != nil || !found {
		return err
	}
	return e.readMemberIDs(kind, []uint64{member.Marshall()}, yield)
}

func (e *execution) intersectFragmentMembers(left, right *query.Expr, row bindings, yield func(graphid.GraphID) error) error {
	l, err := e.scalar(left, row)
	if err != nil || l.Null {
		return err
	}
	r, err := e.scalar(right, row)
	if err != nil || r.Null {
		return err
	}
	return e.batchMembers(memberBatchSize, func(visit func(graphid.GraphID) error) error {
		return e.db.FragmentRepo.VisitSharedMembers(l.GraphID, r.GraphID, e.chargeWork, visit)
	}, func(kind graphid.EntityType, batch []uint64) error {
		return e.readMemberIDs(kind, batch, yield)
	})
}

func (e *execution) readMemberIDs(kind graphid.EntityType, batch []uint64, yield func(graphid.GraphID) error) error {
	return e.readMemberRecords(kind, batch, nil, func(id, _ gid) error { return yield(id) })
}

// ReadMemberRecordPrefix sorts batch in place. Pair each assignment with the
// corresponding ID after the sort and never consume an invalid suffix.
func (e *execution) readMemberRecords(kind graphid.EntityType, batch []uint64, assignments []gid, yield func(id, fragment gid) error) error {
	valid, err := e.db.ReadMemberRecordPrefix(e.ctx, kind, batch, assignments)
	if err != nil {
		return err
	}
	for i, raw := range batch[:valid] {
		id, err := graphid.Unmarshall(raw)
		if err != nil {
			return fmt.Errorf("%w: invalid member ID: %v", ErrData, err)
		}
		var fragment gid
		if assignments != nil {
			fragment = assignments[i]
		}
		if err := yield(id, fragment); err != nil {
			return err
		}
	}
	return requireWholeMemberBatch(batch, valid)
}

func requireWholeMemberBatch(batch []uint64, valid int) error {
	if valid != len(batch) {
		return fmt.Errorf("%w: cannot read required member %d", ErrData, batch[valid])
	}
	return nil
}

type fragmentChain struct {
	id       graphid.GraphID
	previous *fragmentChain
}

func (e *execution) nestedFragments(root graphid.GraphID, unique bool, yield func(value) error) error {
	return e.hierarchy(root, unique, 0, yield)
}

func (e *execution) hierarchy(root graphid.GraphID, unique bool, maxDepth int, yield func(value) error) error {
	if unique && maxDepth > 0 {
		// First discovery must be at the minimum depth, otherwise a longer
		// branch could suppress a shorter route to a shared descendant.
		return e.fragmentBreadth(root, maxDepth, func(id graphid.GraphID, d int) error {
			if d == 1 {
				return nil
			}
			return yield(value{Cell: Cell{Type: query.TYPE_FRAGMENT, GraphID: id}})
		})
	}
	var chain *fragmentChain
	type visit struct {
		id, parent graphid.GraphID
		depth      int64
		exit       bool
	}
	type fragmentContents struct {
		children []graphid.GraphID
		members  int
	}
	var contents map[graphid.GraphID]fragmentContents
	if !unique {
		contents = make(map[graphid.GraphID]fragmentContents)
	}
	var assignments []graphid.GraphID
	stack := []visit{{id: root, depth: 1}}
	// Unique traversal keeps every visit. Occurrence traversal keeps only the
	// active chain, so a shared fragment can contribute on separate branches.
	visited := make(map[graphid.GraphID]bool)
	for len(stack) != 0 {
		last := len(stack) - 1
		v := stack[last]
		stack = stack[:last]
		if v.exit {
			chain = chain.previous
			delete(visited, v.id)
			continue
		}
		if err := e.charge(); err != nil {
			return err
		}
		if visited[v.id] {
			continue
		}
		cached, found := contents[v.id]
		if v.depth > 1 && !found {
			if _, err := e.db.FragmentRepo.GetByID(v.id); err != nil {
				var missing repo.ErrEntityNotFound
				if errors.As(err, &missing) {
					return fmt.Errorf("%w: cannot read required fragment %d: %w", ErrData, v.id.Marshall(), err)
				}
				return classifyReadError(err)
			}
		}
		visited[v.id] = true
		if !unique {
			chain = &fragmentChain{id: v.id, previous: chain}
			stack = append(stack, visit{id: v.id, exit: true})
			if maxDepth > 0 && v.depth == int64(maxDepth) {
				if err := yield(value{Cell: Cell{Type: query.TYPE_OCCURRENCE, GraphID: v.id}, parent: v.parent, depth: v.depth, chain: chain}); err != nil {
					return err
				}
				continue
			}
		}
		if found {
			// Каждый участник по-прежнему учитывается в лимите запроса.
			if err := e.chargeWork(cached.members); err != nil {
				return err
			}
			for _, child := range cached.children {
				stack = append(stack, visit{id: child, parent: v.id, depth: v.depth + 1})
			}
		} else {
			firstChild := len(stack)
			err := e.fragmentMemberBatches(v.id, func(kind graphid.EntityType, batch []uint64) error {
				if cap(assignments) < len(batch) {
					assignments = make([]graphid.GraphID, len(batch))
				}
				valid, err := e.db.ReadMemberRecordPrefix(e.ctx, kind, batch, assignments[:len(batch)])
				if err != nil {
					return err
				}
				if err := requireWholeMemberBatch(batch, valid); err != nil {
					return err
				}
				cached.members += valid
				for _, child := range assignments[:valid] {
					if !child.Undefined() {
						stack = append(stack, visit{id: child, parent: v.id, depth: v.depth + 1})
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
			if contents != nil {
				cached.children = make([]graphid.GraphID, len(stack)-firstChild)
				for i, child := range stack[firstChild:] {
					cached.children[i] = child.id
				}
				contents[v.id] = cached
			}
		}
		kind := query.TYPE_OCCURRENCE
		if unique {
			if v.depth == 1 {
				continue
			}
			kind = query.TYPE_FRAGMENT
		}
		if err := yield(value{
			Cell:  Cell{Type: kind, GraphID: v.id},
			chain: chain, parent: v.parent, depth: v.depth, memberCount: int64(cached.members), countKnown: true,
		}); err != nil {
			return err
		}
	}
	return nil
}
