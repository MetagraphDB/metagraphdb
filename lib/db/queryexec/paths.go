package queryexec

import (
	"container/heap"
	"fmt"
	"math"
	"slices"
	"unsafe"

	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

func (p *Path) clone() *Path {
	return &Path{Cost: p.Cost, Nodes: slices.Clone(p.Nodes), Edges: slices.Clone(p.Edges), Reversed: slices.Clone(p.Reversed)}
}

func (p *Path) minBytes() int {
	return 10*(len(p.Nodes)+len(p.Edges)) + len(p.Reversed)
}

type pathTraversal struct {
	*execution
	start value
	scope *repo.FragmentMembership
	match query.Match
}

func (t *pathTraversal) expand(from graphid.GraphID, visit func(graphid.GraphID, graphid.GraphID, bool) error) error {
	o := t.match.Path
	incoming := o.Incoming
	step := func(raw uint64, target graphid.GraphID) error {
		edge, err := graphid.Unmarshall(raw)
		if err != nil {
			return fmt.Errorf("%w: invalid edge %d: %v", ErrData, raw, err)
		}
		if ok, err := t.matchesPatternFilter(edge, query.PatternFilter{Type: o.EdgeType, Properties: o.EdgeProperties}); err != nil || !ok {
			return err
		}
		if ok, err := t.matchesPatternFilter(target, query.PatternFilter{Type: o.NodeType, Properties: o.NodeProperties}); err != nil || !ok {
			return err
		}
		if o.Each != nil {
			row := bindings{t.start, nodeBinding(target), {Cell: Cell{Type: query.TYPE_EDGE, GraphID: edge}}}
			if ok, err := t.accepts(o.Each, row, t.scope); err != nil || !ok {
				return err
			}
		}
		return visit(edge, target, incoming && from != target)
	}
	if err := t.adjacent(from, o.Incoming, t.scope, step); err != nil || !o.Both {
		return err
	}
	incoming = true
	return t.adjacent(from, true, t.scope, func(raw uint64, target graphid.GraphID) error {
		// A loop was already encountered in the outgoing adjacency.
		if target == from {
			return nil
		}
		return step(raw, target)
	})
}

// With unit weights, one shortest simple path exists for every reachable
// non-start vertex. Deleting a cycle cannot exceed the upper hop bound or
// violate a lower bound <= 1. Only COUNT(*) can discard the path and all
// tie ordering. Keep the general search for any path-dependent semantics.
func (t *pathTraversal) unitCount() bool {
	m, o := t.match, t.match.Path
	return o.Mode == "SHORTEST" && o.Weight == "" && m.MinDepth <= 1 &&
		t.scope == nil && !o.Incoming && !o.Both && o.Each == nil &&
		o.NodeType == nil && o.EdgeType == nil && len(o.NodeProperties)+len(o.EdgeProperties) == 0
}

func (t *pathTraversal) reachable(yield func(graphid.GraphID) error) error {
	// BoundedDijkstra's unit-cost COUNT(*) case can use the same FIFO
	// traversal as WALK. Preserve its explicit memory and work limits.
	shortest := t.match.Path.Mode == "SHORTEST"
	const entryBytes = 32 // packed GraphID in the visited set
	const idBytes = int(unsafe.Sizeof(graphid.GraphID{}))
	limit := t.db.Config.Query.Effective().SortMaxBytes
	used := entryBytes + idBytes
	if shortest {
		if used > limit {
			return t.pathBudget(limit, 0, used)
		}
		if err := t.charge(); err != nil {
			return err
		}
	}
	if t.match.MinDepth == 0 {
		if err := yield(t.start.GraphID); err != nil {
			return err
		}
	}
	seen := map[uint64]struct{}{t.start.GraphID.Marshall(): {}}
	frontier := []graphid.GraphID{t.start.GraphID}
	var next []graphid.GraphID
	for level := 0; level < t.match.MaxDepth && len(frontier) > 0; level++ {
		more := level+1 < t.match.MaxDepth
		for _, from := range frontier {
			if err := t.expand(from, func(_ graphid.GraphID, target graphid.GraphID, _ bool) error {
				id := target.Marshall()
				if _, ok := seen[id]; ok {
					return nil
				}
				if shortest {
					if err := t.charge(); err != nil {
						return err
					}
					if entryBytes > limit-used {
						return t.pathBudget(limit, used, entryBytes)
					}
					used += entryBytes
					if more && len(next) == cap(next) {
						grow := min(max(1, cap(next)/2), (limit-used)/idBytes)
						if grow == 0 {
							return t.pathBudget(limit, used, idBytes)
						}
						expanded := make([]graphid.GraphID, len(next), len(next)+grow)
						copy(expanded, next)
						next = expanded
						used += grow * idBytes
					}
				}
				seen[id] = struct{}{}
				if more {
					next = append(next, target)
				}
				return yield(target)
			}); err != nil {
				return err
			}
		}
		frontier, next = next, frontier[:0]
	}
	return nil
}

func (t *pathTraversal) enumerate(yield func(*Path) error) error {
	m := t.match
	path := Path{Nodes: make([]graphid.GraphID, 1, m.MaxDepth+1), Edges: make([]graphid.GraphID, 0, m.MaxDepth)}
	path.Nodes[0] = t.start.GraphID
	mode := m.Path.Mode
	var walk func(graphid.GraphID) error
	walk = func(from graphid.GraphID) error {
		depth := len(path.Edges)
		path.Cost = int64(depth)
		closing := mode == "CYCLE" && depth > 0 && from == t.start.GraphID
		if depth >= m.MinDepth && (mode != "CYCLE" || closing) {
			if err := yield(&path); err != nil {
				return err
			}
		}
		if closing || depth == m.MaxDepth {
			return nil
		}
		return t.expand(from, func(edge, target graphid.GraphID, reversed bool) error {
			if slices.Contains(path.Edges, edge) {
				return nil
			}
			if mode != "TRAIL" && !(mode == "CYCLE" && target == t.start.GraphID) && slices.Contains(path.Nodes, target) {
				return nil
			}
			path.Nodes = append(path.Nodes, target)
			path.Edges = append(path.Edges, edge)
			path.Reversed = append(path.Reversed, reversed)
			err := walk(target)
			path.Nodes = path.Nodes[:depth+1]
			path.Edges = path.Edges[:depth]
			path.Reversed = path.Reversed[:depth]
			return err
		})
	}
	return walk(t.start.GraphID)
}

// Each queue entry owns one reference. Children share the parent prefix
// until the last descendant is retired. A slot on the free list uses parent
// as its next link. Blocks never move, even while the heap grows.
type pathPrefix struct {
	parent     *pathPrefix
	node, edge graphid.GraphID
	cost       int64
	hops, refs int
	reversed   bool
}

func (p *pathPrefix) contains(id graphid.GraphID) bool {
	for ; p != nil; p = p.parent {
		if p.node == id {
			return true
		}
	}
	return false
}

func (p *pathPrefix) materialize() *Path {
	path := &Path{Cost: p.cost, Nodes: make([]graphid.GraphID, p.hops+1), Edges: make([]graphid.GraphID, p.hops), Reversed: make([]bool, p.hops)}
	for ; p != nil; p = p.parent {
		path.Nodes[p.hops] = p.node
		if p.hops > 0 {
			path.Edges[p.hops-1] = p.edge
			path.Reversed[p.hops-1] = p.reversed
		}
	}
	return path
}

type pathQueue []*pathPrefix

func (q pathQueue) Len() int { return len(q) }
func (q pathQueue) Less(i, j int) bool {
	if q[i].cost != q[j].cost {
		return q[i].cost < q[j].cost
	}
	return q[i].hops < q[j].hops
}
func (q pathQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *pathQueue) Push(v any)   { *q = append(*q, v.(*pathPrefix)) }
func (q *pathQueue) Pop() any {
	i := len(*q) - 1
	p := (*q)[i]
	(*q)[i] = nil
	*q = (*q)[:i]
	return p
}

type pathFrontier struct {
	traversal   *pathTraversal
	queue       pathQueue
	free        *pathPrefix
	limit, used int
}

func (f *pathFrontier) reserve(bytes int) error {
	if bytes > f.limit-f.used {
		return f.traversal.pathBudget(f.limit, f.used, bytes)
	}
	f.used += bytes
	return nil
}

func (f *pathFrontier) enqueue(item pathPrefix) error {
	const slot = int(unsafe.Sizeof(item))
	const ptr = int(unsafe.Sizeof((*pathPrefix)(nil)))
	if len(f.queue) == cap(f.queue) {
		grow := min(max(1, cap(f.queue)/2), (f.limit-f.used)/ptr)
		if err := f.reserve(max(grow, 1) * ptr); err != nil {
			return err
		}
		next := make(pathQueue, len(f.queue), cap(f.queue)+grow)
		copy(next, f.queue)
		f.queue = next
	}
	if f.free == nil {
		count := max(1, min(256, len(f.queue), (f.limit-f.used)/slot))
		if err := f.reserve(count * slot); err != nil {
			return err
		}
		block := make([]pathPrefix, count)
		for i := range block {
			block[i].parent = f.free
			f.free = &block[i]
		}
	}
	entry := f.free
	f.free = entry.parent
	*entry = item
	entry.refs = 1
	if entry.parent != nil {
		entry.parent.refs++
	}
	heap.Push(&f.queue, entry)
	return nil
}

func (f *pathFrontier) release(p *pathPrefix) {
	for p != nil {
		p.refs--
		if p.refs != 0 {
			return
		}
		parent := p.parent
		p.parent = f.free
		f.free = p
		p = parent
	}
}

func (t *pathTraversal) shortest(yield func(*Path) error, count func(graphid.GraphID) error) error {
	m := t.match
	all := m.Path.Mode == "ALL SHORTEST"
	f := pathFrontier{traversal: t, limit: t.db.Config.Query.Effective().SortMaxBytes}
	if err := f.enqueue(pathPrefix{node: t.start.GraphID}); err != nil {
		return err
	}
	type distance struct {
		cost int64
		hops int
	}
	best := make(map[graphid.GraphID]distance)
	for len(f.queue) > 0 {
		if err := t.charge(); err != nil {
			return err
		}
		p := heap.Pop(&f.queue).(*pathPrefix)
		from, hops := p.node, p.hops
		if hops >= m.MinDepth {
			previous, found := best[from]
			// A more expensive but shorter prefix can still reach additional
			// nodes before the hop cap. A lower bound >1 can also invalidate
			// a cheaper prefix, so in that case retain all simple prefixes.
			if found && m.MinDepth <= 1 && previous.hops <= hops && (!all || previous.cost < p.cost) {
				f.release(p)
				continue
			}
			if !found || all && p.cost == previous.cost {
				if !found {
					if err := f.reserve(64); err != nil {
						return err
					}
					best[from] = distance{cost: p.cost, hops: hops}
				}
				if count != nil {
					if err := count(from); err != nil {
						return err
					}
				} else {
					size := int(unsafe.Sizeof(Path{})) + (2*hops+1)*int(unsafe.Sizeof(graphid.GraphID{})) + hops
					if err := f.reserve(size); err != nil {
						return err
					}
					if err := yield(p.materialize()); err != nil {
						return err
					}
					f.used -= size // retained results are charged by their consumer
				}
			}
		}
		if hops < m.MaxDepth {
			err := t.expand(from, func(edge, target graphid.GraphID, reversed bool) error {
				if p.contains(target) {
					return nil
				}
				weight := int64(1)
				if m.Path.Weight != "" {
					v, err := t.readAttribute(edge, m.Path.Weight, false)
					if err != nil {
						return err
					}
					if v.Null {
						return nil
					}
					if v.Type != query.TYPE_INTEGER || v.Int64 < 0 {
						return fmt.Errorf("%w: WEIGHT BY требует неотрицательный Int64", query.ErrConversion)
					}
					weight = v.Int64
				}
				if weight > math.MaxInt64-p.cost {
					return fmt.Errorf("%w: переполнение стоимости пути", query.ErrConversion)
				}
				return f.enqueue(pathPrefix{parent: p, node: target, edge: edge, hops: hops + 1, cost: p.cost + weight, reversed: reversed})
			})
			if err != nil {
				return err
			}
		}
		f.release(p)
	}
	return nil
}

func (t *pathTraversal) pathBudget(limit, used, size int) error {
	return &BudgetError{Reason: "path_memory_bytes", Operator: "BoundedDijkstra", Limit: limit, Used: used, Requested: size, Work: t.work}
}

func (e *execution) pathFunction(name string, input value) (value, error) {
	result := value{Cell: Cell{Type: query.TYPE_INTEGER}}
	switch name {
	case "COST":
		result.Int64 = input.Path.Cost
	case "NODES", "EDGES":
		ids := input.Path.Nodes
		if name == "EDGES" {
			ids = input.Path.Edges
		}
		if err := e.chargeWork(len(ids)); err != nil {
			return value{}, err
		}
		result.Type = query.TYPE_LIST
		result.List = make([]Cell, len(ids))
		for i, id := range ids {
			result.List[i] = Cell{Type: query.TYPE_GRAPH_ID, GraphID: id}
		}
	case "DEGREE", "IN_DEGREE", "OUT_DEGREE":
		for _, incoming := range []bool{false, true} {
			if name == "IN_DEGREE" && !incoming || name == "OUT_DEGREE" && incoming {
				continue
			}
			err := e.adjacent(input.GraphID, incoming, nil, func(uint64, graphid.GraphID) error {
				result.Int64++
				return nil
			})
			if err != nil {
				return value{}, err
			}
		}
	default:
		return value{}, fmt.Errorf("unknown path function %s", name)
	}
	return result, nil
}

func (e *execution) pathStage(s *query.PathStage, row bindings, emit func(bindings) error) error {
	start := row[s.From]
	if start.Null {
		return nil
	}
	return e.matchRows(start, nil, s.Match, matchOptions{}, func(local bindings, _ *repo.FragmentMembership) error {
		next := row
		if s.BindTarget {
			next = append(next, local[1])
		}
		if s.BindPath {
			next = append(next, local[2])
		}
		return emit(next)
	})
}
