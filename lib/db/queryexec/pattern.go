package queryexec

import (
	"fmt"
	"slices"

	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

func (e *execution) fixedMatches(seed bindings, scope *repo.FragmentMembership, plan *query.FixedPattern, yield func(bindings) error) error {
	return e.fixedMatchesBatched(seed, scope, plan, matchOptions{}, yield)
}

func (e *execution) fixedMatchesBatched(seed bindings, scope *repo.FragmentMembership, plan *query.FixedPattern, opts matchOptions, yield func(bindings) error) error {
	start := seed[plan.Anchor]
	if start.Null {
		return nil
	}
	if ok, err := e.matchesPatternFilter(start.GraphID, plan.Start); err != nil || !ok {
		return err
	}
	steps, differences := plan.Steps(), plan.Differences()
	if len(steps) == 0 {
		return yield(seed)
	}
	row := make(bindings, plan.BindingCount())
	copy(row, seed)
	chosenEdges := make([]uint64, len(steps))
	type propertyCheck struct {
		node graphid.GraphID
		test query.NodeProperty
	}
	properties := make(map[propertyCheck]bool)
	type adjacency struct {
		node     graphid.GraphID
		incoming bool
	}
	type expansionSource struct {
		slot     int
		incoming bool
	}
	type adjacentEdge struct {
		id     uint64
		target graphid.GraphID
	}
	expansions := make(map[expansionSource]int)
	for _, step := range steps {
		if step.NewTarget && step.Nesting == nil && !step.FromEdge {
			expansions[expansionSource{slot: step.From, incoming: step.Incoming}]++
		}
	}
	// Reuse a fully validated adjacency for repeated expansions in this snapshot.
	// Keep scan order and parallel edges. An early stop never publishes a partial entry.
	expanded := make(map[adjacency][]adjacentEdge)
	joined := make(map[adjacency]map[graphid.GraphID][]uint64)
	matchesWhere := func(depth int) bool {
		for _, diff := range differences {
			if diff.After == depth && row[diff.Left].GraphID == row[diff.Right].GraphID {
				return false
			}
		}
		return true
	}
	var expand func(int) error
	expand = func(depth int) error {
		if depth == len(steps) {
			return yield(row)
		}
		step := steps[depth]
		// OPTIONAL MATCH may have left an anchor or a repeated name
		// unbound. No graph object can match that NULL.
		if row[step.From].Null || !step.NewTarget && row[step.To].Null ||
			step.Edge >= 0 && !step.NewEdge && row[step.Edge].Null {
			return nil
		}
		var endpoint gid
		if step.FromEdge {
			if err := e.charge(); err != nil {
				return err
			}
			edge, err := e.db.EdgeRepo.GetByID(row[step.Edge].GraphID)
			if err != nil {
				return classifyReadError(err)
			}
			a, b := edge.GetFromId(), edge.GetToId()
			if step.Incoming {
				a, b = b, a
			}
			row[step.From], endpoint = nodeBinding(a), b
			// Bind the source first so (a)-[e]->(a) also tests a self-loop.
			if !step.NewTarget && row[step.To].GraphID != b {
				return nil
			}
		}
		from := row[step.From].GraphID
		if ok, err := e.matchesPatternFilter(from, step.Branch); err != nil || !ok {
			return err
		}

		if step.Nesting != nil {
			var bound gid
			if !step.NewTarget {
				bound = row[step.To].GraphID
			}
			return e.nesting(from, bound, step.Nesting, opts.earlyNesting, func(id gid, distance int) error {
				if step.NewTarget {
					row[step.To] = writeBinding(id)
				}
				if !matchesWhere(depth) {
					return nil
				}
				filter := query.PatternFilter{Type: step.TargetType, Properties: step.Properties}
				if ok, err := e.matchesPatternFilter(id, filter); err != nil || !ok {
					return err
				}
				if plan.BindDepth && depth == len(steps)-1 {
					row[len(row)-1] = value{Cell: Cell{Type: query.TYPE_INTEGER, Int64: int64(distance)}}
				}
				return expand(depth + 1)
			})
		}

		visit := func(raw uint64, target graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			if slices.Contains(chosenEdges[step.PathStart:depth], raw) {
				return nil
			}
			if step.Edge >= 0 {
				if !step.NewEdge && row[step.Edge].GraphID.Marshall() != raw {
					return nil
				}
				if step.NewEdge {
					id, err := graphid.Unmarshall(raw)
					if err != nil {
						return fmt.Errorf("%w: invalid outgoing edge %d: %v", ErrData, raw, err)
					}
					row[step.Edge] = value{Cell: Cell{Type: query.TYPE_EDGE, GraphID: id}}
				}
			}
			if step.NewTarget {
				row[step.To] = nodeBinding(target)
			}
			if !matchesWhere(depth) {
				return nil
			}
			if step.EdgeType != nil || len(step.EdgeProperties) > 0 {
				edge, err := graphid.Unmarshall(raw)
				if err != nil {
					return fmt.Errorf("%w: invalid edge %d: %v", ErrData, raw, err)
				}
				ok, err := e.matchesPatternFilter(edge, query.PatternFilter{Type: step.EdgeType, Properties: step.EdgeProperties})
				if err != nil || !ok {
					return err
				}
			}
			if step.TargetType != nil {
				if ok, err := e.hasEntityType(target, step.TargetType); err != nil || !ok {
					return err
				}
			}
			for _, property := range step.Properties {
				key := propertyCheck{node: target, test: property}
				matches, known := properties[key]
				if !known {
					var err error
					matches, err = e.matchesNodeProperty(target, property)
					if err != nil {
						return err
					}
					properties[key] = matches
				}
				if !matches {
					return nil
				}
			}
			chosenEdges[depth] = raw
			return expand(depth + 1)
		}

		if step.FromEdge {
			return visit(row[step.Edge].GraphID.Marshall(), endpoint)
		}
		if step.NewTarget {
			if expansions[expansionSource{slot: step.From, incoming: step.Incoming}] < 2 {
				return e.adjacentBatched(from, step.Incoming, scope, opts.smallBatch && len(steps) == 1, visit)
			}
			key := adjacency{node: from, incoming: step.Incoming}
			if edges, ok := expanded[key]; ok {
				for _, edge := range edges {
					if err := visit(edge.id, edge.target); err != nil {
						return err
					}
				}
				return nil
			}
			var edges []adjacentEdge
			err := e.adjacent(from, step.Incoming, scope, func(raw uint64, target graphid.GraphID) error {
				edges = append(edges, adjacentEdge{id: raw, target: target})
				return visit(raw, target)
			})
			if err == nil {
				expanded[key] = edges
			}
			return err
		}
		// A bound target turns expansion into an edge join. Group the outgoing
		// edges once per source on this snapshot, retaining parallel edges.
		key := adjacency{node: from, incoming: step.Incoming}
		byTarget, ok := joined[key]
		if !ok {
			byTarget = make(map[graphid.GraphID][]uint64)
			err := e.adjacent(from, step.Incoming, scope, func(raw uint64, target graphid.GraphID) error {
				byTarget[target] = append(byTarget[target], raw)
				return nil
			})
			if err != nil {
				return err
			}
			joined[key] = byTarget
		}
		target := row[step.To].GraphID
		for _, raw := range byTarget[target] {
			if err := visit(raw, target); err != nil {
				return err
			}
		}
		return nil
	}
	if !matchesWhere(-1) {
		return nil
	}
	return expand(0)
}

func (e *execution) matchesNodeProperty(node graphid.GraphID, property query.NodeProperty) (bool, error) {
	attribute, err := e.readAttribute(node, property.Name, false)
	return !attribute.Null && attribute.Type == property.Value.Type && compareSortCells(attribute.Cell, scalarCell(property.Value)) == 0, err
}

func (e *execution) matchesPatternFilter(id graphid.GraphID, filter query.PatternFilter) (bool, error) {
	if filter.Type != nil {
		if ok, err := e.hasEntityType(id, filter.Type); err != nil || !ok {
			return false, err
		}
	}
	return e.matchesProperties(id, filter.Properties)
}

func (e *execution) matchesProperties(id graphid.GraphID, tests []query.NodeProperty) (bool, error) {
	for _, property := range tests {
		ok, err := e.matchesNodeProperty(id, property)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
