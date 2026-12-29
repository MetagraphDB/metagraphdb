package query

// AttributeScan describes a single-property filter that can produce owner IDs
// directly from the attribute store.
type AttributeScan struct {
	Name         string
	Op           PredicateOp
	Value, Upper InputValue
	OwnerFilter  *Predicate
}

func (p *Plan) AttributeScan() (AttributeScan, bool) {
	if p.aggregate || len(p.columns) != 1 || !isBindingID(p.columns[0].Expr, 0) {
		return AttributeScan{}, false
	}
	return p.attributeFilter()
}

// IndexEquality allows arbitrary projections and aggregates because the
// index yields owners, not values, and the executor rechecks the predicate.
func (p *Plan) IndexEquality() (AttributeScan, bool) {
	f, ok := p.attributeFilter()
	return f, ok && f.Op == PRED_EQUAL
}

func (p *Plan) attributeFilter() (AttributeScan, bool) {
	if p.HasStages() || p.sourceSeek != nil || p.source == nil || (p.source.kind != OP_SCAN_NODES && p.source.kind != OP_SCAN_EDGES) ||
		p.hasMatch || p.fragmentRows != nil || p.fragmentScope != nil || p.beforeMatch == nil {
		return AttributeScan{}, false
	}
	filter := p.beforeMatch
	var ownerFilter *Predicate
	if filter.Op == PRED_AND {
		var property, second *Predicate
		for _, term := range filter.Terms {
			if isOwnerIDBound(term) {
				ownerFilter = combinePredicates(PRED_AND, ownerFilter, term)
			} else if property == nil {
				property = term
			} else if second == nil {
				second = term
			} else {
				return AttributeScan{}, false
			}
		}
		if property == nil {
			return AttributeScan{}, false
		}
		filter = property
		// A continuation adds an ID predicate to the two comparisons of a
		// range, so the parser may leave all three in one conjunction.
		if second != nil {
			if isIntegerRange(second, property) {
				property, second = second, property
			}
			if !isIntegerRange(property, second) {
				return AttributeScan{}, false
			}
			filter = &Predicate{Op: PRED_INT_RANGE, Terms: []*Predicate{property, second}}
		}
	}
	switch filter.Op {
	case PRED_INT_RANGE:
		low, high := filter.Terms[0], filter.Terms[1]
		return AttributeScan{Name: low.Left.name, Op: filter.Op, Value: low.Right.scalar, Upper: high.Right.scalar, OwnerFilter: ownerFilter}, true
	case PRED_EQUAL, PRED_NOT_EQUAL, PRED_LESS, PRED_LESS_EQUAL, PRED_GREATER, PRED_GREATER_EQUAL:
		left, right := filter.Left, filter.Right
		if left.kind == OP_ATTRIBUTE && left.input.kind == OP_BINDING && left.input.bindingIndex == 0 &&
			(right.kind == OP_SCALAR_VALUE && right.typ != TYPE_NULL || fixedGraphID(right)) {
			v := right.scalar
			if fixedGraphID(right) {
				v = InputValue{Type: TYPE_GRAPH_ID, GraphID: right.id}
			}
			return AttributeScan{Name: left.name, Op: filter.Op, Value: v, OwnerFilter: ownerFilter}, true
		}
	}
	return AttributeScan{}, false
}

func isOwnerIDBound(term *Predicate) bool {
	switch term.Op {
	case PRED_LESS, PRED_LESS_EQUAL, PRED_GREATER, PRED_GREATER_EQUAL:
		return (isBindingID(term.Left, 0) && fixedGraphID(term.Right)) ||
			(isBindingID(term.Right, 0) && fixedGraphID(term.Left))
	default:
		return false
	}
}
