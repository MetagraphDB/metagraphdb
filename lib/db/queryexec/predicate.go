package queryexec

import (
	"errors"
	"strings"

	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

// Dynamic fields can hold values that would be rejected as literals by
// the compiler. Never compare a container through its empty String field.
func scalarOperands(op string, values ...Cell) error {
	for _, v := range values {
		if !v.Null && !v.Type.IsScalar() {
			return calculationError(op, "ожидается скалярное значение")
		}
	}
	return nil
}

type truth uint8

const (
	unknown truth = iota
	no
	yes
)

var errExistsMatch = errors.New("subquery has a match")

func (e *execution) accepts(predicate *query.Predicate, row bindings, scope *repo.FragmentMembership) (bool, error) {
	if predicate == nil {
		return true, nil
	}
	if e.profile != nil {
		defer e.measure(profileFilter)()
	}
	value, err := e.testPredicate(predicate, row, scope)
	if e.profile != nil && value == yes {
		e.profile[profileFilter].rows++
	}
	return value == yes, err
}

func (e *execution) testPredicate(p *query.Predicate, row bindings, scope *repo.FragmentMembership) (truth, error) {
	if err := e.charge(); err != nil {
		return unknown, err
	}
	switch p.Op {
	case query.PRED_TRUE:
		return yes, nil
	case query.PRED_FALSE:
		return no, nil
	case query.PRED_INT_RANGE:
		low, high := p.Terms[0], p.Terms[1]
		v, err := e.scalar(low.Left, row)
		if err == nil {
			err = scalarOperands("BETWEEN", v.Cell)
		}
		if err != nil || v.Null || v.Type != query.TYPE_INTEGER {
			return unknown, err
		}
		return truthOf(v.Int64 >= low.Right.Scalar().Int64 && v.Int64 <= high.Right.Scalar().Int64), nil
	case query.PRED_AND, query.PRED_OR:
		decisive, fallback := no, yes
		if p.Op == query.PRED_OR {
			decisive, fallback = yes, no
		}
		for _, term := range p.Terms {
			result, err := e.testPredicate(term, row, scope)
			if err != nil || result == decisive {
				return result, err
			}
			if result == unknown {
				fallback = unknown
			}
		}
		return fallback, nil
	case query.PRED_NOT:
		result, err := e.testPredicate(p.Terms[0], row, scope)
		switch result {
		case yes:
			return no, err
		case no:
			return yes, err
		default:
			return unknown, err
		}
	case query.PRED_CONTAINS_PATTERN:
		return e.hasFragmentPattern(p, row)
	case query.PRED_COLLECTION_SET:
		return e.testCollectionSet(p, row)
	case query.PRED_EXISTS:
		return e.hasMatch(p, row, scope)
	}

	left, err := e.scalar(p.Left, row)
	if err != nil {
		return unknown, err
	}
	switch p.Op {
	case query.PRED_IS_TYPE:
		if missing, err := e.missingTypeOperand(left); missing || err != nil {
			return unknown, err
		}
		ok, err := e.hasEntityType(left.GraphID, p.EntityType)
		return truthOf(ok), err
	case query.PRED_IS_NULL:
		return truthOf(left.Null), nil
	case query.PRED_IS_MISSING:
		// Missing attributes retain TYPE_ATTRIBUTE_VALUE. Explicit NULL
		// stored in the chain has its own TYPE_NULL.
		return truthOf(left.Null && left.Type == query.TYPE_ATTRIBUTE_VALUE), nil
	case query.PRED_BOOL:
		if left.Null || left.Type != query.TYPE_BOOL {
			return unknown, nil
		}
		return truthOf(left.Bool), nil
	case query.PRED_IN:
		return e.inValues(p, row, left.Cell)
	case query.PRED_BETWEEN:
		result := yes
		for i, op := range []query.PredicateOp{query.PRED_GREATER_EQUAL, query.PRED_LESS_EQUAL} {
			bound, err := e.scalar(p.Values[i], row)
			if err != nil {
				return unknown, err
			}
			if err := scalarOperands("BETWEEN", left.Cell, bound.Cell); err != nil {
				return unknown, err
			}
			if left.Null || bound.Null || left.Type != bound.Type {
				result = unknown
			} else if compareOrder(op, compareSortCells(left.Cell, bound.Cell)) == no {
				return no, nil
			}
		}
		return result, nil
	}
	right, err := e.scalar(p.Right, row)
	if err != nil {
		return unknown, err
	}
	if err := scalarOperands("сравнение", left.Cell, right.Cell); err != nil {
		return unknown, err
	}
	if left.Null || right.Null || left.Type != right.Type {
		return unknown, nil
	}
	switch p.Op {
	case query.PRED_LIKE, query.PRED_REGEX, query.PRED_STARTS_WITH, query.PRED_ENDS_WITH, query.PRED_CONTAINS:
		if left.Type != query.TYPE_STRING {
			return unknown, nil
		}
		if err := e.chargeWork(1 + (len(left.String)+len(right.String))/1024); err != nil {
			return unknown, err
		}
		switch p.Op {
		case query.PRED_LIKE, query.PRED_REGEX:
			return truthOf(p.Matcher.MatchString(left.String)), nil
		case query.PRED_STARTS_WITH:
			return truthOf(strings.HasPrefix(left.String, right.String)), nil
		case query.PRED_ENDS_WITH:
			return truthOf(strings.HasSuffix(left.String, right.String)), nil
		default:
			return truthOf(strings.Contains(left.String, right.String)), nil
		}
	}
	return compareOrder(p.Op, compareSortCells(left.Cell, right.Cell)), nil
}

// A successful comparison wins over unknown. If no item matches,
// NOT IN must propagate any unknown comparison rather than return true.
func (e *execution) inValues(p *query.Predicate, row bindings, left Cell) (truth, error) {
	if err := scalarOperands("IN", left); err != nil {
		return unknown, err
	}
	var items []Cell
	size := len(p.Values)
	if p.Right != nil {
		if p.Right.Kind() == query.OP_MEMBERS {
			return e.inMembers(p.Right.Input(), row, left)
		}
		list, null, err := e.listCells(p.Right, row)
		if err != nil || null {
			return unknown, err
		}
		items = list
		size = len(items)
	}
	result := no
	for i := 0; i < size; i++ {
		if err := e.charge(); err != nil {
			return unknown, err
		}
		var item Cell
		if p.Right != nil {
			item = items[i]
		} else {
			v, err := e.scalar(p.Values[i], row)
			if err != nil {
				return unknown, err
			}
			item = v.Cell
		}
		if err := scalarOperands("IN", item); err != nil {
			return unknown, err
		}
		if left.Null || item.Null || left.Type != item.Type {
			result = unknown
		} else if compareSortCells(left, item) == 0 {
			return yes, nil
		}
	}
	return result, nil
}

func compareOrder(op query.PredicateOp, order int) truth {
	switch op {
	case query.PRED_EQUAL:
		return truthOf(order == 0)
	case query.PRED_NOT_EQUAL:
		return truthOf(order != 0)
	case query.PRED_LESS:
		return truthOf(order < 0)
	case query.PRED_LESS_EQUAL:
		return truthOf(order <= 0)
	case query.PRED_GREATER:
		return truthOf(order > 0)
	case query.PRED_GREATER_EQUAL:
		return truthOf(order >= 0)
	}
	return unknown
}

func (e *execution) hasMatch(p *query.Predicate, outer bindings, scope *repo.FragmentMembership) (truth, error) {
	if e.readOnly {
		if result, err, used := e.probeMemberID(p, outer); used {
			return result, err
		}
	}
	first := func(row bindings) error {
		pass, err := e.accepts(p.Condition, row, scope)
		if err == nil && pass {
			return errExistsMatch
		}
		return err
	}
	var err error
	if p.Pattern != nil {
		err = e.fixedMatchesBatched(outer, scope, p.Pattern, matchOptions{earlyNesting: true}, first)
	} else {
		row := make(bindings, p.StreamSlot+1)
		copy(row, outer)
		err = e.stream(p.Stream, outer, func(found value) error {
			row[p.StreamSlot] = found
			return first(row)
		})
	}
	switch err {
	case errExistsMatch:
		return yes, nil
	case nil:
		return no, nil
	default:
		return unknown, err
	}
}

func truthOf(result bool) truth {
	if result {
		return yes
	}
	return no
}
