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

type pathTraversal struct {
	*execution
	start value
	scope *repo.FragmentMembership
	match query.Match
}

func (t *pathTraversal) expand(from graphid.GraphID, visit func(graphid.GraphID, graphid.GraphID) error) error {
	o := t.match.Path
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
		return visit(edge, target)
	}
	if err := t.adjacent(from, o.Incoming, t.scope, step); err != nil || !o.Both {
		return err
	}
	return t.adjacent(from, true, t.scope, func(raw uint64, target graphid.GraphID) error {
		// A loop was already encountered in the outgoing adjacency.
		if target == from {
			return nil
		}
		return step(raw, target)
	})
}

func (t *pathTraversal) reachable(yield func(graphid.GraphID) error) error {
	if err := yield(t.start.GraphID); err != nil {
		return err
	}
	seen := map[graphid.GraphID]bool{t.start.GraphID: true}
	frontier := []graphid.GraphID{t.start.GraphID}
	var next []graphid.GraphID
	for level := 0; level < t.match.MaxDepth && len(frontier) > 0; level++ {
		for _, from := range frontier {
			if err := t.expand(from, func(_ graphid.GraphID, target graphid.GraphID) error {
				if seen[target] {
					return nil
				}
				seen[target] = true
				next = append(next, target)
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
		return t.expand(from, func(edge, target graphid.GraphID) error {
			if slices.Contains(path.Edges, edge) {
				return nil
			}
			if mode != "TRAIL" && !(mode == "CYCLE" && target == t.start.GraphID) && slices.Contains(path.Nodes, target) {
				return nil
			}
			path.Nodes = append(path.Nodes, target)
			path.Edges = append(path.Edges, edge)
			err := walk(target)
			path.Nodes = path.Nodes[:depth+1]
			path.Edges = path.Edges[:depth]
			return err
		})
	}
	return walk(t.start.GraphID)
}

// Queue entries own their slices. No mutation of a candidate can affect a
// previously emitted route, including when the result is later sorted.
type pathQueue []*Path

func (q pathQueue) Len() int { return len(q) }
func (q pathQueue) Less(i, j int) bool {
	if q[i].Cost != q[j].Cost {
		return q[i].Cost < q[j].Cost
	}
	return len(q[i].Edges) < len(q[j].Edges)
}
func (q pathQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *pathQueue) Push(v any)   { *q = append(*q, v.(*Path)) }
func (q *pathQueue) Pop() any {
	i := len(*q) - 1
	p := (*q)[i]
	(*q)[i] = nil
	*q = (*q)[:i]
	return p
}

func pathBytes(depth int) int {
	return int(unsafe.Sizeof(Path{})) + 2*int(unsafe.Sizeof((*Path)(nil))) + (depth*2+1)*int(unsafe.Sizeof(graphid.GraphID{}))
}

func (t *pathTraversal) shortest(yield func(*Path) error) error {
	m := t.match
	all := m.Path.Mode == "ALL SHORTEST"
	queue := pathQueue{&Path{Nodes: []graphid.GraphID{t.start.GraphID}}}
	limit, used := t.db.Config.Query.Effective().SortMaxBytes, pathBytes(0)
	type distance struct {
		cost int64
		hops int
	}
	best := make(map[graphid.GraphID]distance)
	for len(queue) > 0 {
		if err := t.charge(); err != nil {
			return err
		}
		p := heap.Pop(&queue).(*Path)
		hops := len(p.Edges)
		used -= pathBytes(hops)
		from := p.Nodes[hops]
		if hops >= m.MinDepth {
			previous, found := best[from]
			// A more expensive but shorter prefix can still reach additional
			// nodes before the hop cap. A lower bound >1 can also invalidate
			// a cheaper prefix, so in that case retain all simple prefixes.
			if found && m.MinDepth <= 1 && previous.hops <= hops && (!all || previous.cost < p.Cost) {
				continue
			}
			if !found || all && p.Cost == previous.cost {
				if !found {
					const entrySize = 64
					if entrySize > limit-used {
						return t.pathBudget(limit, used, entrySize)
					}
					used += entrySize
					best[from] = distance{cost: p.Cost, hops: hops}
				}
				if err := yield(p); err != nil {
					return err
				}
			}
		}
		if hops >= m.MaxDepth {
			continue
		}
		err := t.expand(from, func(edge, target graphid.GraphID) error {
			if slices.Contains(p.Nodes, target) {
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
			if weight > math.MaxInt64-p.Cost {
				return fmt.Errorf("%w: переполнение стоимости пути", query.ErrConversion)
			}
			size := pathBytes(hops + 1)
			if size > limit-used {
				return t.pathBudget(limit, used, size)
			}
			used += size
			candidate := &Path{Cost: p.Cost + weight, Nodes: make([]graphid.GraphID, hops+2), Edges: make([]graphid.GraphID, hops+1)}
			copy(candidate.Nodes, p.Nodes)
			copy(candidate.Edges, p.Edges)
			candidate.Nodes[hops+1] = target
			candidate.Edges[hops] = edge
			heap.Push(&queue, candidate)
			return nil
		})
		if err != nil {
			return err
		}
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
	return e.matchRows(start, nil, s.Match, func(local bindings, _ *repo.FragmentMembership) error {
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
