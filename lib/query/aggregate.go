package query

import "strings"

func (p *Plan) ScopedCounts() bool        { return p.scopedCounts }
func (p *Plan) Aggregate() bool           { return p.aggregate }
func (p *Plan) DistinctRows() bool        { return p.distinct && !p.match.Distinct && !p.uniqueIDProjection() }
func (p *Plan) GroupBy() []*Expr          { return append([]*Expr(nil), p.groupBy...) }
func (p *Plan) Having() *Predicate        { return p.having }
func (p *Plan) ExtraAggregates() []Column { return append([]Column(nil), p.extraAggregates...) }
func (e *Expr) Distinct() bool            { return e.distinct }
func (e *Expr) CountMatch() *Predicate    { return e.countMatch }

func (e *Expr) Aggregate() bool {
	switch e.kind {
	case OP_COUNT, OP_SUM, OP_MAX, OP_MIN, OP_AVG, OP_COLLECT:
		return true
	}
	return false
}

func (p *compiler) isAggregate() bool {
	if !(p.word("COUNT") || p.word("SUM") || p.word("MAX") || p.word("MIN") || p.word("AVG") || p.word("COLLECT")) {
		return false
	}
	look := p.lexer
	return look.next().kind == tokenOpen
}

func (p *compiler) aggregateExpr(depth int) (*Expr, error) {
	start := p.current
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(start, "глубина выражения превышает предел запроса")
	}
	kind := map[string]Op{"COUNT": OP_COUNT, "SUM": OP_SUM, "MIN": OP_MIN, "MAX": OP_MAX, "AVG": OP_AVG, "COLLECT": OP_COLLECT}[strings.ToUpper(start.text)]
	p.advance()
	p.advance() // (
	e := &Expr{kind: kind, pos: start.pos, typ: TYPE_INTEGER}
	if kind == OP_COUNT && p.current.kind == tokenStar {
		p.advance()
		return e, p.require(tokenClose, "ожидается ) после COUNT(*")
	}
	if p.word("DISTINCT") {
		e.distinct = true
		p.advance()
	}
	var arg *Expr
	var err error
	if p.current.kind == tokenInteger || p.current.kind == tokenString || p.current.kind == tokenDash {
		arg, err = p.valueExpression(depth + 1)
	} else {
		arg, err = p.expression(depth+1, false)
	}
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenClose, "ожидается ) после аргумента агрегата"); err != nil {
		return nil, err
	}
	e.input = arg
	if arg.typ == TYPE_MEMBERS || arg.typ == TYPE_ENTITIES || arg.typ == TYPE_OCCURRENCES {
		return nil, problem(start, "агрегат требует значение, а не источник строк")
	}
	switch kind {
	case OP_COUNT:
	case OP_COLLECT:
		e.typ = TYPE_LIST
	case OP_MIN, OP_MAX:
		if !arg.typ.IsScalar() && arg.typ != TYPE_ATTRIBUTE_VALUE {
			return nil, problem(start, "MIN и MAX требуют скалярное значение")
		}
		e.typ = arg.typ
	case OP_SUM, OP_AVG:
		switch arg.typ {
		case TYPE_ATTRIBUTE_VALUE, TYPE_DECIMAL, TYPE_FLOAT, TYPE_INTEGER, TYPE_NULL:
			e.typ = arg.typ
			if kind == OP_AVG && arg.typ == TYPE_INTEGER {
				e.typ = TYPE_FLOAT
			}
		default:
			return nil, problem(start, "SUM и AVG требуют число")
		}
	}
	return e, nil
}

func (p *compiler) readProjection(plan *Plan) error {
	// In 0.10 DISTINCT(n._id) already deduplicated rows. Resolve
	// DISTINCT(xs) as a function only when xs is a collection.
	var distinctCall *Plan
	if p.word("DISTINCT") {
		if p.distinctCall() {
			distinctCall = plan
		}
		plan.distinct = true
		p.advance()
	}
	start := p.current
	cols, err := p.projections(distinctCall)
	if err != nil {
		return err
	}
	plan.columns = cols
	plan.scopedCounts = plan.fragmentScope != nil && p.hasCountMatch
	for _, col := range cols {
		if col.Expr.Aggregate() {
			plan.aggregate = true
			break
		}
	}
	if plan.hasMatch && plan.match.Reachability && !plan.distinct && !plan.aggregate {
		return problem(start, "WALK требует RETURN DISTINCT или агрегат")
	}
	// Preserve the cheap deduplication by target when the projected row
	// is uniquely determined by it and includes the target itself.
	if plan.distinct && !plan.aggregate && !p.word("GROUP") && plan.hasMatch &&
		plan.match.Fixed == nil && !plan.match.Acyclic && !plan.HasStages() {
		if len(cols) == 1 && projectsTarget(cols[0]) {
			plan.match.Distinct = true
		}
		if plan.source.kind == OP_SEEK_NODE && !plan.match.Reachability {
			onlyIDs, hasTarget := true, false
			for _, col := range cols {
				x := col.Expr
				if x.kind == OP_FIELD_ID {
					x = x.input
				}
				if x.kind != OP_BINDING || x.typ != TYPE_NODE {
					onlyIDs = false
				}
				hasTarget = hasTarget || projectsTarget(col)
			}
			plan.match.Distinct = onlyIDs && hasTarget
		}
	}
	return nil
}

func (p *compiler) readGrouping(plan *Plan) error {
	if p.word("GROUP") {
		plan.aggregate = true
		p.advance()
		if err := p.requireWord("BY"); err != nil {
			return err
		}
		for {
			start := p.current
			key, err := p.sortExpression(plan.columns)
			if err != nil {
				return err
			}
			if key.Aggregate() {
				return problem(start, "агрегат в GROUP BY недопустим")
			}
			plan.groupBy = append(plan.groupBy, key)
			if p.current.kind != tokenComma {
				break
			}
			p.advance()
		}
	}
	if plan.aggregate {
		for _, col := range plan.columns {
			if col.Expr.Aggregate() {
				continue
			}
			found := false
			for _, key := range plan.groupBy {
				if sameExpression(col.Expr, key) {
					found = true
					break
				}
			}
			if !found {
				location := p.current
				if len(plan.groupBy) == 0 {
					for _, other := range plan.columns {
						if other.Expr.Aggregate() {
							location.pos = other.Expr.pos
							break
						}
					}
				}
				return problem(location, "столбец "+col.Name+" должен входить в GROUP BY")
			}
		}
	}
	if !p.word("HAVING") {
		return nil
	}
	if !plan.aggregate {
		return problem(p.current, "HAVING требует GROUP BY или агрегат")
	}
	p.advance()
	// HAVING sees the output names. Explicit aggregate calls are compiled
	// in the original scope and can add invisible accumulators.
	h := compiler{outer: p.outer, nesting: p.nesting, lexer: p.lexer, current: p.current, params: p.params, textIDs: p.textIDs, inputs: p.inputs, limits: p.limits,
		fixedBindings: map[string]patternBinding{}, having: &havingContext{outer: p, plan: plan}}
	for i, col := range plan.columns {
		h.fixedBindings[col.Name] = patternBinding{typ: col.Expr.typ, slot: i}
		h.bindCollectedType(col)
	}
	var err error
	plan.having, err = h.predicateOr(0)
	p.viewDepth = max(p.viewDepth, h.viewDepth)
	p.current, p.lexer = h.current, h.lexer
	return err
}

type havingContext struct {
	outer *compiler
	plan  *Plan
}

func (p *compiler) havingValue(depth int) (*Expr, error) {
	outer := *p.having.outer
	outer.current, outer.lexer = p.current, p.lexer
	plan := p.having.plan
	var agg *Expr
	var err error
	if outer.isAggregate() {
		agg, err = outer.aggregateExpr(depth)
	} else {
		agg, err = outer.primary(depth, false)
		if err == nil {
			matched := false
			for _, key := range plan.groupBy {
				if sameExpression(key, agg) {
					matched = true
					break
				}
			}
			if !matched {
				return nil, problem(p.current, "поле HAVING должно входить в GROUP BY")
			}
		}
	}
	if err != nil {
		return nil, err
	}
	p.viewDepth = max(p.viewDepth, outer.viewDepth)
	p.current, p.lexer = outer.current, outer.lexer
	slot := 0
	for _, columns := range [][]Column{plan.columns, plan.extraAggregates} {
		for _, column := range columns {
			if sameExpression(agg, column.Expr) {
				return &Expr{kind: OP_BINDING, typ: agg.typ, bindingIndex: slot}, nil
			}
			slot++
		}
	}
	plan.extraAggregates = append(plan.extraAggregates, Column{Expr: agg})
	return &Expr{kind: OP_BINDING, typ: agg.typ, bindingIndex: slot}, nil
}

// One physical primary record produces one ID. No expansion or nullable
// bindings may intervene. Keep logical DISTINCT for validation and EXPLAIN.
func (p *Plan) uniqueIDProjection() bool {
	if p.hasMatch || p.fragmentRows != nil || p.HasStages() || p.WithInput() != nil || p.aggregate || len(p.columns) != 1 || !isBindingID(p.columns[0].Expr, 0) || p.source == nil {
		return false
	}
	return p.source.kind == OP_SCAN_NODES || p.source.kind == OP_SCAN_EDGES
}
