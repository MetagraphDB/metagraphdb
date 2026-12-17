package queryexec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

// Children are assigned to direct members, including edges. Read the same
// checked records used by occurrence traversal, never infer membership from
// ownership of the parent.
func (e *execution) fragmentChildren(id graphid.GraphID, visit func(graphid.GraphID)) error {
	return e.fragmentMemberBatches(id, func(kind graphid.EntityType, ids []uint64) error {
		children := make([]graphid.GraphID, len(ids))
		n, err := e.db.ReadMemberRecordPrefix(e.ctx, kind, ids, children)
		if err != nil {
			return err
		}
		if err := requireWholeMemberBatch(ids, n); err != nil {
			return err
		}
		for _, child := range children {
			if !child.Undefined() {
				visit(child)
			}
		}
		return nil
	})
}

func (e *execution) fragmentBreadth(root graphid.GraphID, bound int, visit func(graphid.GraphID, int) error) error {
	return e.fragmentBreadthLimited(root, bound, 0, visit)
}

func (e *execution) fragmentBreadthLimited(root graphid.GraphID, bound, limit int, visit func(graphid.GraphID, int) error) error {
	// Estimate the visited key and its entry in the breadth-first queue.
	const fragmentBytes = 64
	var overflow error
	seen := map[graphid.GraphID]bool{root: true}
	level := []graphid.GraphID{root}
	for depth := 1; len(level) > 0; depth++ {
		var next []graphid.GraphID
		for _, id := range level {
			if _, err := e.requiredFragment(id); err != nil {
				return err
			}
			if err := visit(id, depth); err != nil {
				return err
			}
			if depth == bound {
				continue
			}
			if err := e.fragmentChildren(id, func(child graphid.GraphID) {
				if !seen[child] {
					if limit > 0 && len(seen) >= limit/fragmentBytes {
						if overflow == nil {
							overflow = &BudgetError{Reason: "sort_memory_bytes", Operator: "fragment_hierarchy", Limit: limit, Used: len(seen) * fragmentBytes, Requested: fragmentBytes, Work: e.work}
						}
						return
					}
					seen[child] = true
					next = append(next, child)
				}
			}); err != nil {
				return err
			}
			if overflow != nil {
				return overflow
			}
		}
		level = next
	}
	return nil
}

type transitiveScope struct {
	root       graphid.GraphID
	depth      int
	membership *repo.FragmentMembership
}

func (e *execution) fragmentScope(root graphid.GraphID, depth int) (*repo.FragmentMembership, error) {
	if !e.readOnly {
		scope, _, err := e.patternScope(root, depth, true)
		return scope, err
	}
	if depth == 0 || depth == 1 {
		return e.db.FragmentRepo.SnapshotMembership(root)
	}
	if e.transitive.root == root && e.transitive.depth == depth {
		return e.transitive.membership, nil
	}
	included := make(map[uint64]bool)
	err := e.fragmentBreadth(root, depth, func(id graphid.GraphID, _ int) error {
		return classifyReadError(e.db.FragmentRepo.VisitMembers(id, func(member graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			included[member.Marshall()] = true
			return nil
		}))
	})
	if err != nil {
		return nil, err
	}
	has := func(id uint64) (bool, error) { return included[id], nil }
	scope := &repo.FragmentMembership{ContainsNode: has, ContainsEdge: has}
	// Reuse at most one scope when the source scans all start nodes.
	e.transitive = transitiveScope{root, depth, scope}
	return scope, nil
}

// A back edge to the active DFS path is a cycle. Reaching a completed
// fragment again is normal for two parents with a shared descendant.
func (e *execution) fragmentCycle(root graphid.GraphID) ([]graphid.GraphID, error) {
	type step struct {
		id   graphid.GraphID
		exit bool
	}
	stack := []step{{id: root}}
	var path []graphid.GraphID
	// A nonzero value is a 1-based position on the active path. Zero
	// means that all descendants have already been checked.
	active := make(map[graphid.GraphID]int)
	for len(stack) != 0 {
		i := len(stack) - 1
		s := stack[i]
		stack = stack[:i]
		if s.exit {
			active[s.id] = 0
			path = path[:len(path)-1]
			continue
		}
		if pos, seen := active[s.id]; seen {
			if pos != 0 {
				return append(path[pos-1:], s.id), nil
			}
			continue
		}
		if _, err := e.requiredFragment(s.id); err != nil {
			return nil, err
		}
		path = append(path, s.id)
		active[s.id] = len(path)
		stack = append(stack, step{id: s.id, exit: true})
		if err := e.fragmentChildren(s.id, func(id graphid.GraphID) {
			stack = append(stack, step{id: id})
		}); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (e *execution) directMembers(id graphid.GraphID, visit func(graphid.GraphID) error) error {
	return e.fragmentMemberBatches(id, func(kind graphid.EntityType, batch []uint64) error {
		return e.readMemberIDs(kind, batch, visit)
	})
}

func (e *execution) fragmentSet(id graphid.GraphID) (map[graphid.GraphID]bool, error) {
	set := make(map[graphid.GraphID]bool)
	err := e.directMembers(id, func(item graphid.GraphID) error { set[item] = true; return nil })
	return set, err
}

func (e *execution) fragmentFunction(expr *query.Expr, row bindings) (value, error) {
	out := value{Cell: Cell{Type: expr.Type()}}
	left, err := e.scalar(expr.Arg(0), row)
	if err != nil || left.Null {
		out.Null = true
		return out, err
	}
	switch expr.Name() {
	case "TYPEOF":
		out.String = strings.ToUpper(graphid.EntityTypeToString[left.GraphID.EntityType])
		if expr.Arg(0).Type() == query.TYPE_OCCURRENCE {
			out.String = "OCCURRENCE"
		}
		return out, nil
	case "FRAGMENT_CHAIN":
		if err := e.chargeWork(int(left.depth)); err != nil {
			return value{}, err
		}
		if left.depth > int64(e.resultLimit()/4) {
			return value{}, ErrBudget
		}
		out.List = make([]Cell, int(left.depth))
		for i, link := len(out.List)-1, left.chain; i >= 0; i-- {
			if link == nil {
				return value{}, ErrData
			}
			out.List[i] = Cell{Type: query.TYPE_GRAPH_ID, GraphID: link.id}
			link = link.previous
		}
		return out, nil
	case "HAS_FRAGMENT_CYCLE", "FRAGMENT_CYCLE":
		cycle, err := e.fragmentCycle(left.GraphID)
		if err != nil {
			return value{}, err
		}
		if expr.Type() == query.TYPE_BOOL {
			out.Bool = len(cycle) > 0
		} else {
			if len(cycle) > e.resultLimit()/4 {
				return value{}, ErrBudget
			}
			out.List = make([]Cell, len(cycle))
			for i, id := range cycle {
				out.List[i] = Cell{Type: query.TYPE_GRAPH_ID, GraphID: id}
			}
		}
		return out, nil
	case "SUBGRAPH":
		out.List, err = e.fragmentSubgraph(left.GraphID)
		return out, err
	}
	right, err := e.scalar(expr.Arg(1), row)
	if err != nil || right.Null {
		out.Null = true
		return out, err
	}
	set, err := e.fragmentSet(right.GraphID)
	if err != nil {
		return value{}, err
	}
	// Remove each shared item, leaving exactly the right-only items.
	subset, overlap := true, false
	err = e.directMembers(left.GraphID, func(id graphid.GraphID) error {
		if set[id] {
			overlap = true
			delete(set, id)
		} else {
			subset = false
		}
		return nil
	})
	switch expr.Name() {
	case "IS_SUBSET":
		out.Bool = subset
	case "OVERLAPS":
		out.Bool = overlap
	case "SAME_MEMBERS":
		out.Bool = subset && len(set) == 0
	default:
		return value{}, fmt.Errorf("unexpected fragment relation %q", expr.Name())
	}
	return out, err
}

func (e *execution) fragmentStream(expr *query.Expr, row bindings, yield func(value) error) error {
	emit := func(id graphid.GraphID) error { return yield(value{Cell: Cell{Type: query.TYPE_MEMBER, GraphID: id}}) }
	if expr.Name() == "MEMBER_INTERSECTION" {
		return e.intersectFragmentMembers(expr.Arg(0), expr.Arg(1), row, emit)
	}
	left, err := e.scalar(expr.Arg(0), row)
	if err != nil || left.Null {
		return err
	}
	if expr.ArgCount() == 1 {
		return e.boundaryEdges(left.GraphID, expr.Name(), yield)
	}
	right, err := e.scalar(expr.Arg(1), row)
	if err != nil || right.Null {
		return err
	}
	if expr.Name() == "COMMON_ANCESTORS" {
		return e.commonAncestors(left.GraphID, right.GraphID, yield)
	}
	set, err := e.fragmentSet(right.GraphID)
	if err != nil {
		return err
	}
	err = e.directMembers(left.GraphID, func(id graphid.GraphID) error {
		both := set[id]
		delete(set, id)
		if !both || expr.Name() == "MEMBER_UNION" {
			return emit(id)
		}
		return nil
	})
	if err != nil || expr.Name() == "MEMBER_DIFFERENCE" {
		return err
	}
	for id := range set {
		if err := e.charge(); err != nil {
			return err
		}
		if err := emit(id); err != nil {
			return err
		}
	}
	return nil
}

// Only membership of the two endpoints determines a crossing. The edge itself
// can be a member of either fragment, both, or neither.
func (e *execution) boundaryEdges(root graphid.GraphID, mode string, yield func(value) error) error {
	scope, err := e.fragmentScope(root, 0)
	if err != nil {
		return classifyReadError(err)
	}
	return e.directMembers(root, func(id graphid.GraphID) error {
		if id.EntityType != graphid.ENTITY_TYPE_NODE {
			return nil
		}
		visit := func(raw uint64, other graphid.GraphID) error {
			inside, err := e.included(scope.ContainsNode, other.Marshall())
			if err != nil || inside {
				return err
			}
			edge, err := graphid.Unmarshall(raw)
			if err != nil {
				return fmt.Errorf("%w: invalid boundary edge %d", ErrData, raw)
			}
			return yield(value{Cell: Cell{Type: query.TYPE_EDGE, GraphID: edge}})
		}
		if mode != "INCOMING_EDGES" {
			if err := e.adjacent(id, false, nil, visit); err != nil {
				return err
			}
		}
		if mode != "OUTGOING_EDGES" {
			return e.adjacent(id, true, nil, visit)
		}
		return nil
	})
}

func (e *execution) commonAncestors(a, b graphid.GraphID, yield func(value) error) error {
	ancestors := func(id graphid.GraphID, visit func(value) error) error {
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
		return e.containingFragments(owner, true, 0, visit)
	}
	seen := make(map[graphid.GraphID]bool)
	if err := ancestors(a, func(v value) error {
		if v.GraphID != a && v.GraphID != b {
			seen[v.GraphID] = true
		}
		return nil
	}); err != nil {
		return err
	}
	return ancestors(b, func(v value) error {
		if !seen[v.GraphID] {
			return nil
		}
		v.depth = 0
		return yield(v)
	})
}

func (e *execution) fragmentSubgraph(root graphid.GraphID) ([]Cell, error) {
	set, err := e.fragmentSet(root)
	if err != nil {
		return nil, err
	}
	// Add endpoints without treating them as members. Stable list order
	// matters for equality and DISTINCT, even without ORDER BY on rows.
	for id := range set {
		if id.EntityType != graphid.ENTITY_TYPE_EDGE {
			continue
		}
		if err := e.charge(); err != nil {
			return nil, err
		}
		edge, err := e.db.EdgeRepo.GetByID(id)
		if err != nil {
			return nil, classifyReadError(err)
		}
		for _, endpoint := range []graphid.GraphID{edge.GetFromId(), edge.GetToId()} {
			if _, ok := set[endpoint]; !ok {
				set[endpoint] = false
			}
		}
	}
	limit := e.resultLimit()
	if len(set) > limit/12 {
		return nil, ErrBudget
	}
	ids := make([]graphid.GraphID, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b graphid.GraphID) int { return cmp.Compare(a.Marshall(), b.Marshall()) })
	var result []Cell
	used := 0
	for _, id := range ids {
		if err := e.charge(); err != nil {
			return nil, err
		}
		var memberOf graphid.GraphID
		if set[id] {
			memberOf = root
		}
		cell, err := e.projectMemberEntity(id, memberOf)
		if err != nil {
			return nil, err
		}
		n := cell.payloadBytes() + 4
		if n > limit-used {
			return nil, &BudgetError{Reason: "response_projection_bytes", Operator: "subgraph", Used: used, Requested: n, Limit: limit, Work: e.work}
		}
		used += n
		result = append(result, cell)
	}
	return result, nil
}
