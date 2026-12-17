package queryexec

import (
	"errors"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

var errSetDecided = errors.New("collection test has a result")

// A fragment may be much larger than the set being sought. Keep only
// distinct RHS keys, then stream members of the LHS until the outcome is
// known. Repeated visits in a hierarchy do not increase the match count.
func (e *execution) testCollectionSet(p *query.Predicate, row bindings) (truth, error) {
	memberIDs := p.Left.Type() == query.TYPE_FRAGMENT || p.Left.Type() == query.TYPE_MEMBERS ||
		p.Right.Type() == query.TYPE_FRAGMENT || p.Right.Type() == query.TYPE_MEMBERS
	key := func(c Cell) string {
		if memberIDs {
			switch c.Type {
			case query.TYPE_NODE, query.TYPE_EDGE, query.TYPE_MEMBER, query.TYPE_ENTITY:
				c.Type = query.TYPE_GRAPH_ID
			}
		}
		return rowIdentity([]Cell{c})
	}
	matched := make(map[string]bool)
	limit, used := e.db.Config.Query.Effective().SortMaxBytes, 0
	var rightNull bool
	null, err := e.visitSet(p.Right, row, 0, func(c Cell) error {
		if c.Null {
			rightNull = true
			return nil
		}
		k := key(c)
		if _, found := matched[k]; !found {
			n := len(k) + 64
			if n > limit-used {
				return &BudgetError{Reason: "sort_memory_bytes", Operator: "collection_set", Limit: limit, Used: used, Requested: n, Work: e.work}
			}
			used += n
			matched[k] = false
		}
		return nil
	})
	if err != nil || null {
		return unknown, err
	}

	hits := 0
	var leftNull, extra bool
	null, err = e.visitSet(p.Left, row, p.SetDepth, func(c Cell) error {
		if c.Null {
			leftNull = true
			return nil
		}
		k := key(c)
		if seen, present := matched[k]; !present {
			extra = true
			if !rightNull && (p.SetOp == "SUBSET OF" || p.SetOp == "CONTAINS EXACTLY") {
				return errSetDecided
			}
		} else if !seen {
			matched[k] = true
			hits++
			switch p.SetOp {
			case "CONTAINS ANY", "INTERSECTS", "CONTAINS NONE":
				return errSetDecided
			case "CONTAINS ALL":
				if hits == len(matched) && !rightNull {
					return errSetDecided
				}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errSetDecided) || null {
		return unknown, err
	}

	leftEmpty := hits == 0 && !extra && !leftNull
	rightEmpty := len(matched) == 0 && !rightNull
	missing := hits < len(matched)
	switch p.SetOp {
	case "CONTAINS ANY", "INTERSECTS", "CONTAINS NONE":
		if hits == 0 && !leftEmpty && !rightEmpty && (leftNull || rightNull) {
			return unknown, nil
		}
		return truthOf((hits > 0) != (p.SetOp == "CONTAINS NONE")), nil
	case "SUBSET OF":
		return subsetTruth(extra, leftNull, rightNull, rightEmpty), nil
	case "CONTAINS ALL":
		return subsetTruth(missing, rightNull, leftNull, leftEmpty), nil
	case "CONTAINS EXACTLY":
		a := subsetTruth(extra, leftNull, rightNull, rightEmpty)
		b := subsetTruth(missing, rightNull, leftNull, leftEmpty)
		if a == no || b == no {
			return no, nil
		}
		if a == unknown || b == unknown {
			return unknown, nil
		}
		return yes, nil
	}
	return unknown, ErrData
}

// Every A element must occur in B. A NULL never proves membership,
// but it can leave a negative comparison undecided.
func subsetTruth(unmatched, aNull, bNull, bEmpty bool) truth {
	if unmatched && !bNull || aNull && bEmpty {
		return no
	}
	if aNull || unmatched {
		return unknown
	}
	return yes
}

func (e *execution) visitSet(expr *query.Expr, row bindings, depth int, visit func(Cell) error) (bool, error) {
	if expr.Type() == query.TYPE_MEMBERS {
		expr = expr.Input()
	}
	if expr.Type() == query.TYPE_FRAGMENT {
		f, err := e.scalar(expr, row)
		if err != nil || f.Null {
			return f.Null, err
		}
		return false, e.combinedFragmentMembers(f.GraphID, depth, func(id graphid.GraphID) error {
			return visit(Cell{Type: query.TYPE_GRAPH_ID, GraphID: id})
		})
	}
	cells, null, err := e.listCells(expr, row)
	if err != nil || null {
		return null, err
	}
	for _, c := range cells {
		if err := e.charge(); err != nil {
			return false, err
		}
		if err := visit(c); err != nil {
			return false, err
		}
	}
	return false, nil
}

// x IN MEMBERS(f) is a point membership lookup. A missing fragment
// yields unknown. For NULL or an incompatible dynamic value, an empty
// fragment is the only case in which IN is definitely false.
func (e *execution) inMembers(fragment *query.Expr, row bindings, left Cell) (truth, error) {
	root, err := e.scalar(fragment, row)
	if err != nil || root.Null {
		return unknown, err
	}
	found := no
	// WRITE reads the current batch and cannot use a snapshot membership check.
	if !e.readOnly || left.Null || left.Type != query.TYPE_GRAPH_ID {
		err = e.directMembers(root.GraphID, func(id graphid.GraphID) error {
			if left.Null || left.Type != query.TYPE_GRAPH_ID {
				found = unknown
			} else if id == left.GraphID {
				found = yes
			} else {
				return nil
			}
			return errSetDecided
		})
		if errors.Is(err, errSetDecided) {
			return found, nil
		}
		return found, err
	}
	err = e.seekMemberID(root.GraphID, left.GraphID, func(graphid.GraphID) error {
		found = yes
		return nil
	})
	return found, err
}
