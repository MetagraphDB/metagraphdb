package query

import (
	"reflect"
	"slices"

	"metagraph-db/lib/db/graphid"
)

// OrderedEntityScan recognizes reads that preserve the primary entity order.
// The executor selects this plan only on an entity_id-keyed database.
func (p *Plan) OrderedEntityScan() (graphid.EntityType, *Expr, bool) {
	if p.HasStages() {
		return 0, nil, false
	}
	if p.aggregate || p.DistinctRows() || len(p.order) != 1 || !isBindingID(p.order[0].Expr, 0) ||
		p.hasMatch || p.fragmentRows != nil {
		return 0, nil, false
	}
	// Keep property searches on the attribute store. An ordered primary scan
	// would read attributes for every candidate owner, including misses.
	if p.hasLimit {
		if _, ok := p.AttributeScan(); ok {
			return 0, nil, false
		}
	}
	var kind graphid.EntityType
	switch p.Source().kind {
	case OP_SCAN_NODES:
		kind = graphid.ENTITY_TYPE_NODE
	case OP_SCAN_EDGES:
		kind = graphid.ENTITY_TYPE_EDGE
	default:
		return 0, nil, false
	}
	return kind, entityBound(p.BeforeMatch(), p.order[0].Descending), true
}

func entityBound(filter *Predicate, reverse bool) *Expr {
	if filter == nil {
		return nil
	}
	after, before := PRED_GREATER, PRED_LESS
	if reverse {
		after, before = before, after
	}
	switch filter.Op {
	case after:
		if isBindingID(filter.Left, 0) && fixedGraphID(filter.Right) {
			return filter.Right
		}
	case before:
		if isBindingID(filter.Right, 0) && fixedGraphID(filter.Left) {
			return filter.Left
		}
	case PRED_AND:
		var bound *Expr
		for _, term := range filter.Terms {
			other := entityBound(term, reverse)
			if other != nil && (bound == nil || graphid.Less(bound.id, other.id) != reverse) {
				bound = other
			}
		}
		return bound
	}
	return nil
}

func (p *compiler) readOrderAndPage(plan *Plan) error {
	if err := p.readGrouping(plan); err != nil {
		return err
	}
	if p.word("ORDER") {
		p.advance()
		if err := p.requireWord("BY"); err != nil {
			return err
		}
		for {
			key, err := p.readSortKey(plan)
			if err != nil {
				return err
			}
			plan.order = append(plan.order, key)
			if p.current.kind != tokenComma {
				break
			}
			p.advance()
		}
	}
	for p.word("LIMIT") || p.word("OFFSET") {
		var err error
		if p.word("LIMIT") && !plan.hasLimit {
			plan.limit, err = p.readRowCount("LIMIT")
			plan.hasLimit = true
		} else if p.word("OFFSET") && !plan.hasOffset {
			plan.offset, err = p.readRowCount("OFFSET")
			plan.hasOffset = true
		} else {
			return problem(p.current, "повтор LIMIT или OFFSET")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *compiler) readSortKey(plan *Plan) (SortKey, error) {
	start := p.current
	expr, err := p.sortExpression(plan.columns)
	if err != nil {
		return SortKey{}, err
	}
	if !expr.typ.IsScalar() && expr.typ != TYPE_ATTRIBUTE_VALUE {
		return SortKey{}, problem(start, "ORDER BY требует скалярное значение")
	}
	if plan.distinct || plan.aggregate {
		projected := false
		for _, column := range plan.columns {
			if sameExpression(expr, column.Expr) {
				expr = column.Expr
				projected = true
				break
			}
		}
		if !projected {
			return SortKey{}, problem(start, "ORDER BY после DISTINCT или агрегации требует выходной столбец")
		}
	} else if expr.Aggregate() {
		return SortKey{}, problem(start, "ORDER BY требует агрегат в RETURN")
	}
	key := SortKey{Expr: expr, Descending: p.word("DESC")}
	if key.Descending || p.word("ASC") {
		p.advance()
	}
	return key, nil
}

func (p *compiler) sortExpression(columns []Column) (*Expr, error) {
	lookahead := p.lexer
	next := lookahead.next()
	if p.current.kind == tokenWord && next.kind != tokenDot && next.kind != tokenOpen {
		for _, column := range columns {
			if column.Name == p.current.text {
				p.advance()
				return column.Expr, nil
			}
		}
	}
	if p.isAggregate() {
		return p.aggregateExpr(0)
	}
	return p.filterValue(0)
}

func sameExpression(a, b *Expr) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.kind != b.kind || a.typ != b.typ || (a.function == nil) != (b.function == nil) || len(a.args) != len(b.args) {
		return false
	}
	for i := range a.args {
		if !sameExpression(a.args[i], b.args[i]) {
			return false
		}
	}
	return reflect.DeepEqual(a.withInput, b.withInput) && a.fragmentDepth == b.fragmentDepth && slices.Equal(a.keys, b.keys) &&
		slices.EqualFunc(a.conditions, b.conditions, samePredicate) && a.distinct == b.distinct && samePredicate(a.countMatch, b.countMatch) &&
		a.bindingIndex == b.bindingIndex && a.name == b.name && a.scalar == b.scalar && a.nullable == b.nullable &&
		a.id == b.id && sameExpression(a.input, b.input)
}

// Compare the structure of CASE conditions and count filters independently
// of source locations. A repeated expression in GROUP BY has different offsets.
func samePredicate(a, b *Predicate) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && a.Op == b.Op && a.EntityType == b.EntityType && a.SetOp == b.SetOp && a.SetDepth == b.SetDepth && a.StreamSlot == b.StreamSlot &&
		sameExpression(a.Left, b.Left) && sameExpression(a.Right, b.Right) &&
		sameExpression(a.Stream, b.Stream) && samePredicate(a.Condition, b.Condition) &&
		slices.EqualFunc(a.Terms, b.Terms, samePredicate) && slices.EqualFunc(a.Values, b.Values, sameExpression) &&
		reflect.DeepEqual(a.Pattern, b.Pattern)
}
