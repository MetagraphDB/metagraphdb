package queryexec

import (
	"context"
	"errors"
	"fmt"

	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

func (e *execution) matchRows(start value, fragment *query.Expr, match query.Match, yield func(bindings, *repo.FragmentMembership) error) error {
	if e.profile != nil {
		defer e.measure(profileMatch)()
		next := yield
		yield = func(row bindings, scope *repo.FragmentMembership) error {
			e.profile[profileMatch].rows++
			return next(row, scope)
		}
	}
	var scope *repo.FragmentMembership
	if fragment != nil {
		f, err := e.scalar(fragment, bindings{start})
		if err != nil || f.Null {
			return err
		}
		outer := e.countRoot
		e.countRoot = f.GraphID
		defer func() { e.countRoot = outer }()
		scope, err = e.fragmentScope(f.GraphID, fragment.FragmentDepth())
		if err != nil {
			return err
		}
		included, err := e.included(scope.ContainsNode, start.GraphID.Marshall())
		if err != nil || !included {
			return err
		}
	}
	emit := func(target graphid.GraphID) error {
		return yield(bindings{start, nodeBinding(target)}, scope)
	}
	if match.Fixed != nil {
		return e.fixedMatches(bindings{start}, scope, match.Fixed, func(row bindings) error {
			return yield(row, scope)
		})
	}
	if match.Path != nil {
		if ok, err := e.matchesPatternFilter(start.GraphID, match.Path.Start); err != nil || !ok {
			return err
		}
		// Positive-length paths check every reached node during expansion.
		// For zero hops the start itself also occupies the target slot.
		if match.MinDepth == 0 && match.Path.NodeType != nil {
			next := yield
			yield = func(row bindings, scope *repo.FragmentMembership) error {
				if row[1].GraphID == start.GraphID && (match.Reachability || len(row[2].Path.Edges) == 0) {
					target := query.PatternFilter{Type: match.Path.NodeType, Properties: match.Path.NodeProperties}
					if ok, err := e.matchesPatternFilter(start.GraphID, target); err != nil || !ok {
						return err
					}
				}
				return next(row, scope)
			}
		}
		traversal := pathTraversal{execution: e, start: start, scope: scope, match: match}
		if match.Reachability {
			return traversal.reachable(emit)
		}
		output := func(path *Path) error {
			return yield(bindings{start, nodeBinding(path.Nodes[len(path.Nodes)-1]), {Cell: Cell{Type: query.TYPE_PATH, Path: path}}}, scope)
		}
		if match.Path.Mode == "SHORTEST" || match.Path.Mode == "ALL SHORTEST" {
			return traversal.shortest(output)
		}
		return traversal.enumerate(output)
	}
	if match.Acyclic {
		return e.acyclicPaths(start.GraphID, scope, match.MinDepth, match.MaxDepth, func(path *Path) error {
			return yield(bindings{start, nodeBinding(path.Nodes[len(path.Nodes)-1]), {Cell: Cell{Type: query.TYPE_PATH, Path: path}}}, scope)
		})
	}
	if match.Reachability {
		return e.reachable(start.GraphID, scope, match.MaxDepth, emit)
	}
	return e.outgoing(start.GraphID, scope, func(_ uint64, target graphid.GraphID) error { return emit(target) })
}

func (e *execution) included(check func(uint64) (bool, error), id uint64) (bool, error) {
	if err := e.charge(); err != nil {
		return false, err
	}
	found, err := check(id)
	return found, classifyReadError(err)
}

func nodeBinding(id graphid.GraphID) value {
	return value{Cell: Cell{Type: query.TYPE_NODE, GraphID: id}}
}

func (e *execution) acyclicPaths(start graphid.GraphID, scope *repo.FragmentMembership, minimum, maximum int, yield func(*Path) error) error {
	path := Path{Nodes: make([]graphid.GraphID, 1, maximum+1), Edges: make([]graphid.GraphID, 0, maximum)}
	path.Nodes[0] = start
	active := map[graphid.GraphID]bool{start: true}
	var walk func(graphid.GraphID) error
	walk = func(from graphid.GraphID) error {
		depth := len(path.Edges)
		path.Cost = int64(depth)
		if depth >= minimum {
			if err := yield(&path); err != nil {
				return err
			}
		}
		if depth == maximum {
			return nil
		}
		return e.outgoing(from, scope, func(raw uint64, target graphid.GraphID) error {
			if active[target] {
				return nil
			}
			edge, err := graphid.Unmarshall(raw)
			if err != nil {
				return fmt.Errorf("%w: invalid outgoing edge %d: %v", ErrData, raw, err)
			}
			active[target] = true
			path.Nodes = append(path.Nodes, target)
			path.Edges = append(path.Edges, edge)
			err = walk(target)
			path.Nodes = path.Nodes[:depth+1]
			path.Edges = path.Edges[:depth]
			delete(active, target)
			return err
		})
	}
	return walk(start)
}

func (e *execution) reachable(start graphid.GraphID, scope *repo.FragmentMembership, depth int, yield func(graphid.GraphID) error) (err error) {
	if err := yield(start); err != nil {
		return err
	}
	if depth == 0 {
		return nil
	}
	records := e.db.NewTraversalRecords()
	index := e.db.EdgeRepo.NewOutgoingEdgesReader()
	defer func() {
		if closeErr := errors.Join(records.Close(), index.Close()); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	batch := adjacentBatch{visitOutgoing: index.Visit, readEdges: records.ReadAdjacentNodes, readNodes: records.ReadValidNodeIDs}
	seen := map[graphid.GraphID]bool{start: true}
	// Источник обхода может быть получен из сканирования. При обратном ребре
	// его запись проверяется на тех же условиях, что и остальные цели.
	skipValidated := func(target graphid.GraphID) bool {
		return target != start && seen[target]
	}
	frontier := []graphid.GraphID{start}
	var next []graphid.GraphID
	for level := 0; level < depth && len(frontier) != 0; level++ {
		expandNext := level+1 < depth
		for _, from := range frontier {
			err := e.visitAdjacent(&batch, from, false, scope, skipValidated, func(_ uint64, to graphid.GraphID) error {
				if seen[to] {
					return nil
				}
				seen[to] = true
				if expandNext {
					next = append(next, to)
				}
				return yield(to)
			})
			if err != nil {
				return err
			}
		}
		frontier, next = next, frontier[:0]
	}
	return nil
}

func (e *execution) outgoing(origin graphid.GraphID, scope *repo.FragmentMembership, yield func(uint64, graphid.GraphID) error) error {
	return e.adjacent(origin, false, scope, yield)
}

func (e *execution) adjacent(origin graphid.GraphID, incoming bool, scope *repo.FragmentMembership, yield func(uint64, graphid.GraphID) error) error {
	batch := adjacentBatch{readEdges: e.db.EdgeRepo.ReadAdjacentNodes, readNodes: e.db.ReadValidNodeIDs}
	return e.visitAdjacent(&batch, origin, incoming, scope, nil, yield)
}

type adjacentBatch struct {
	edges, nodes  []uint64
	targets       adjacencyMap[graphid.GraphID]
	found         adjacencyMap[bool]
	visitOutgoing func(graphid.GraphID, func(uint64) error) error
	readEdges     func(context.Context, graphid.GraphID, bool, []uint64, map[uint64]graphid.GraphID) error
	readNodes     func(context.Context, []uint64, map[uint64]bool) error
}

type adjacencyMap[T any] struct {
	values map[uint64]T
	peak   int
}

func (m *adjacencyMap[T]) reset(size int) map[uint64]T {
	// Clearing a map still walks its backing table. A wide origin must not
	// make every later low-degree origin clear the same large allocation.
	if m.values == nil || m.peak > max(64, 4*size) {
		m.values = make(map[uint64]T, size)
		m.peak = size
	} else {
		clear(m.values)
		m.peak = max(m.peak, size)
	}
	return m.values
}

func (e *execution) visitAdjacent(batch *adjacentBatch, origin graphid.GraphID, incoming bool, scope *repo.FragmentMembership, skipValidated func(graphid.GraphID) bool, yield func(uint64, graphid.GraphID) error) error {
	batch.edges = batch.edges[:0]
	visit := func(id uint64) error {
		if e.view != nil && e.view.blockedTraversal[id] {
			return nil
		}
		if err := e.charge(); err != nil {
			return err
		}
		if scope != nil {
			included, err := e.included(scope.ContainsEdge, id)
			if err != nil || !included {
				return err
			}
		}
		batch.edges = append(batch.edges, id)
		if len(batch.edges) == memberBatchSize {
			err := e.expandBatch(origin, incoming, scope, batch, skipValidated, yield)
			batch.edges = batch.edges[:0]
			return err
		}
		return nil
	}
	var err error
	if batch.visitOutgoing != nil {
		err = batch.visitOutgoing(origin, visit)
	} else {
		err = e.db.EdgeRepo.VisitAdjacentEdges(origin, incoming, visit)
	}
	if err != nil {
		return classifyReadError(err)
	}
	if len(batch.edges) == 0 {
		return nil
	}
	return e.expandBatch(origin, incoming, scope, batch, skipValidated, yield)
}

func (e *execution) expandBatch(origin graphid.GraphID, incoming bool, scope *repo.FragmentMembership, batch *adjacentBatch, skipValidated func(graphid.GraphID) bool, yield func(uint64, graphid.GraphID) error) error {
	edges := batch.edges
	targets := batch.targets.reset(len(edges))
	if err := batch.readEdges(e.ctx, origin, incoming, edges, targets); err != nil {
		return err
	}
	batch.nodes = batch.nodes[:0]
	includedEdges := edges[:0]
	for _, id := range edges {
		target, ok := targets[id]
		if !ok {
			return fmt.Errorf("%w: cannot read adjacent edge %d", ErrData, id)
		}
		targetID := target.Marshall()
		if scope != nil {
			included, err := e.included(scope.ContainsNode, targetID)
			if err != nil {
				return err
			}
			if !included {
				continue
			}
		}
		if err := e.charge(); err != nil {
			return err
		}
		if skipValidated != nil && skipValidated(target) {
			continue
		}
		batch.nodes = append(batch.nodes, targetID)
		includedEdges = append(includedEdges, id)
	}
	if len(includedEdges) == 0 {
		return nil
	}
	found := batch.found.reset(len(batch.nodes))
	if err := batch.readNodes(e.ctx, batch.nodes, found); err != nil {
		return err
	}
	for _, id := range includedEdges {
		target := targets[id]
		if !found[target.Marshall()] {
			return fmt.Errorf("%w: cannot read required node %d", ErrData, target.Marshall())
		}
		if err := yield(id, target); err != nil {
			return err
		}
	}
	return nil
}
