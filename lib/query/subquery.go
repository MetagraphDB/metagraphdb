package query

// A child has its own row slots, including after WITH. Mark every intervening
// subplan when a reference crosses several levels so none can cache the row.
type outerScope struct {
	parent *compiler
	used   bool
}

func (p *compiler) outerBinding(name string) *Expr {
	level := 1
	for s := p.outer; s != nil; s = s.parent.outer {
		if x := s.parent.localBinding(name); x != nil {
			for frame := p.outer; ; frame = frame.parent.outer {
				frame.used = true
				if frame == s {
					break
				}
			}
			return &Expr{kind: OP_OUTER, typ: x.typ, itemType: x.itemType, input: x, name: name, bindingIndex: level}
		}
		level++
	}
	return nil
}

func (p *Plan) Correlated() bool { return p.correlated }
func (e *Expr) Subquery() *Plan  { return e.withInput }

func (p *compiler) subplan(depth int, end tokenKind) (*Plan, error) {
	if p.defining != nil {
		return nil, problem(p.current, "подзапрос недоступен внутри скалярной функции")
	}
	if p.nesting+depth > p.limits.ExpressionMaxDepth {
		return nil, writeLimit(p.current, "слишком много вложенных запросов")
	}
	q := p.branch()
	q.outer = &outerScope{parent: p}
	q.nesting += depth
	plan, err := q.readPlan(&Plan{})
	if err != nil {
		return nil, err
	}
	if q.current.kind != end {
		return nil, problem(q.current, "ожидается конец подзапроса")
	}
	plan.correlated = q.outer.used
	p.viewDepth = max(p.viewDepth, q.viewDepth)
	p.lexer = q.lexer
	p.advance()
	return plan, nil
}

// Parenthesized and braced forms share the same SELECT cardinality checks.
// LIMIT applies to each set branch, so never push a cap through a set operation.
func (p *compiler) readSubquery(depth int, mode string, end tokenKind) (*Expr, error) {
	start := p.current
	plan, err := p.subplan(depth, end)
	if err != nil {
		return nil, err
	}
	if mode != "EXISTS" && len(plan.columns) != 1 {
		return nil, problem(start, "подзапрос должен вернуть один столбец")
	}
	var capRows int64
	typ := TYPE_LIST
	switch mode {
	case "EXISTS":
		typ, capRows = TYPE_BOOL, 1
	case "SCALAR":
		typ, capRows = plan.columns[0].Expr.typ, 2
	}
	if capRows > 0 && len(plan.sets) == 0 && (!plan.hasLimit || plan.limit > capRows) {
		plan.hasLimit, plan.limit = true, capRows
	}
	return &Expr{kind: OP_SUBQUERY, name: mode, typ: typ, pos: start.pos, withInput: plan}, nil
}

// DISTINCT(expr) is the list function. Whitespace separates the projection
// modifier from a parenthesized expression, as in RETURN DISTINCT (n._id).
func (p *compiler) distinctCall() bool {
	look := p.lexer
	next := look.next()
	return next.kind == tokenOpen && next.pos == p.current.pos+len(p.current.text)
}
