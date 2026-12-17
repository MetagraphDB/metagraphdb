package query

import (
	"maps"
	"regexp"
	"strconv"
	"strings"

	"metagraph-db/lib/db/graphid"
)

type PredicateOp uint8

const (
	PRED_AND PredicateOp = iota + 1
	PRED_OR
	PRED_NOT
	PRED_TRUE
	PRED_FALSE
	PRED_IS_NULL
	PRED_EQUAL
	PRED_NOT_EQUAL
	PRED_LESS
	PRED_LESS_EQUAL
	PRED_GREATER
	PRED_GREATER_EQUAL
	PRED_EXISTS
	PRED_INT_RANGE
	PRED_IS_MISSING
	PRED_IN
	PRED_BETWEEN
	PRED_LIKE
	PRED_REGEX
	PRED_CONTAINS
	PRED_STARTS_WITH
	PRED_ENDS_WITH
	PRED_BOOL
	PRED_CONTAINS_PATTERN
	PRED_COLLECTION_SET
	PRED_IS_TYPE
)

type Predicate struct {
	EntityType  *Constraint
	SetOp       string
	SetDepth    int
	Op          PredicateOp
	Terms       []*Predicate
	Left, Right *Expr
	Values      []*Expr
	Matcher     *regexp.Regexp
	Pattern     *FixedPattern
	Stream      *Expr
	StreamSlot  int
	Condition   *Predicate
}

func (p *Predicate) describe(logical bool) string {
	switch p.Op {
	case PRED_CONTAINS_PATTERN:
		return p.describeFragmentPattern(logical)
	case PRED_COLLECTION_SET:
		return p.describeCollectionSet(logical)
	case PRED_EXISTS:
		name := "Exists"
		if !logical {
			name = "SemiJoin"
		}
		var source string
		if p.Pattern != nil {
			source = p.Pattern.describe(logical)
		} else {
			source = p.Stream.describe(logical)
		}
		if p.Condition != nil {
			source = "Filter(" + p.Condition.describe(logical) + ") <- " + source
		}
		return name + "(" + source + ")"
	case PRED_INT_RANGE:
		if !logical {
			return "IntRange(" + p.Terms[0].Left.describe(false) + ", " + p.Terms[0].Right.describe(false) + ", " + p.Terms[1].Right.describe(false) + ")"
		}
		return "And(" + p.Terms[0].describe(true) + ", " + p.Terms[1].describe(true) + ")"
	case PRED_AND, PRED_OR, PRED_NOT:
		if !logical && p.Op == PRED_NOT && p.Terms[0].Op == PRED_EXISTS {
			subplan := p.Terms[0].describe(false)
			return "AntiSemiJoin" + strings.TrimPrefix(subplan, "SemiJoin")
		}
		var parts []string
		for _, term := range p.Terms {
			parts = append(parts, term.describe(logical))
		}
		name := map[PredicateOp]string{PRED_AND: "And", PRED_OR: "Or", PRED_NOT: "Not"}[p.Op]
		return name + "(" + strings.Join(parts, ", ") + ")"
	case PRED_TRUE:
		return "True"
	case PRED_FALSE:
		return "False"
	case PRED_BOOL:
		return p.Left.describe(logical)
	case PRED_IS_MISSING:
		return "IsMissing(" + p.Left.describe(logical) + ")"
	case PRED_IN:
		if p.Right != nil {
			return p.Left.describe(logical) + " IN " + p.Right.describe(logical)
		}
		items := make([]string, len(p.Values))
		for i, item := range p.Values {
			items[i] = item.describe(logical)
		}
		return p.Left.describe(logical) + " IN (" + strings.Join(items, ", ") + ")"
	case PRED_BETWEEN:
		return p.Left.describe(logical) + " BETWEEN " + p.Values[0].describe(logical) + " AND " + p.Values[1].describe(logical)
	case PRED_IS_TYPE:
		return "IsType(" + p.Left.describe(logical) + ", " + p.EntityType.Name + ")"
	case PRED_IS_NULL:
		return "IsNull(" + p.Left.describe(logical) + ")"
	default:
		op := map[PredicateOp]string{
			PRED_EQUAL: "=", PRED_NOT_EQUAL: "<>", PRED_LESS: "<", PRED_LESS_EQUAL: "<=",
			PRED_GREATER: ">", PRED_GREATER_EQUAL: ">=",
			PRED_LIKE: "LIKE", PRED_REGEX: "REGEX", PRED_CONTAINS: "CONTAINS",
			PRED_STARTS_WITH: "STARTS WITH", PRED_ENDS_WITH: "ENDS WITH",
		}[p.Op]
		return p.Left.describe(logical) + " " + op + " " + p.Right.describe(logical)
	}
}

func combinePredicates(op PredicateOp, left, right *Predicate) *Predicate {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	return &Predicate{Op: op, Terms: []*Predicate{left, right}}
}

func (p *compiler) where(depth int) (*Predicate, error) {
	if !p.word("WHERE") {
		return nil, nil
	}
	p.advance()
	return p.predicateOr(depth)
}

func (p *compiler) predicateOr(depth int) (*Predicate, error) {
	return p.predicateList(depth, "OR", PRED_OR, p.predicateAnd)
}

func (p *compiler) predicateAnd(depth int) (*Predicate, error) {
	return p.predicateList(depth, "AND", PRED_AND, p.predicateAtom)
}

func (p *compiler) predicateList(depth int, keyword string, op PredicateOp, next func(int) (*Predicate, error)) (*Predicate, error) {
	first, err := next(depth)
	if err != nil || !p.word(keyword) {
		return first, err
	}
	result := &Predicate{Op: op, Terms: []*Predicate{first}}
	for p.word(keyword) {
		p.advance()
		term, err := next(depth)
		if err != nil {
			return nil, err
		}
		result.Terms = append(result.Terms, term)
	}
	if op == PRED_AND && len(result.Terms) == 2 && isIntegerRange(result.Terms[0], result.Terms[1]) {
		result.Op = PRED_INT_RANGE
	}
	return result, nil
}

func isIntegerRange(low, high *Predicate) bool {
	if low.Op != PRED_GREATER_EQUAL || high.Op != PRED_LESS_EQUAL {
		return false
	}
	a, b := low.Left, high.Left
	return a.kind == OP_ATTRIBUTE && b.kind == OP_ATTRIBUTE && a.name == b.name &&
		a.input.kind == OP_BINDING && b.input.kind == OP_BINDING && a.input.bindingIndex == b.input.bindingIndex &&
		low.Right.kind == OP_SCALAR_VALUE && high.Right.kind == OP_SCALAR_VALUE &&
		low.Right.typ == TYPE_INTEGER && high.Right.typ == TYPE_INTEGER
}

func (p *compiler) predicateAtom(depth int) (*Predicate, error) {
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(p.current, "глубина условия превышает предел запроса")
	}
	switch {
	case p.word("NOT"):
		p.advance()
		term, err := p.predicateAtom(depth + 1)
		if err != nil {
			return nil, err
		}
		return &Predicate{Op: PRED_NOT, Terms: []*Predicate{term}}, nil
	case p.word("EXISTS"):
		if p.defining != nil {
			return nil, problem(p.current, "EXISTS недоступен внутри скалярной функции")
		}
		return p.existsPredicate(depth + 1)
	case p.word("HAS_PROPERTY") && p.followedBy(tokenOpen):
		return p.hasProperty(depth + 1)
	case p.current.kind == tokenOpen && !p.scalarParentheses():
		p.advance()
		pred, err := p.predicateOr(depth + 1)
		if err != nil {
			return nil, err
		}
		return pred, p.require(tokenClose, "ожидается ) после условия")
	default:
		return p.comparison(depth)
	}
}

func (p *compiler) comparison(depth int) (*Predicate, error) {
	start := p.current
	left, err := p.binary(depth, 1, false, true)
	if err != nil {
		return nil, err
	}
	if !left.typ.IsScalar() && left.typ != TYPE_ATTRIBUTE_VALUE && !p.setLeftAllowed(left) && !(p.word("IS") && entityTypeOperand(left.typ)) {
		return nil, problem(start, "ожидается скалярное значение")
	}
	if p.word("IS") {
		p.advance()
		negated := p.word("NOT")
		if negated {
			p.advance()
		}
		if p.word("TYPE") {
			if !entityTypeOperand(left.typ) {
				return nil, problem(start, "IS TYPE требует узел или ребро")
			}
			p.advance()
			kind := left.typ
			if kind != TYPE_NODE && kind != TYPE_EDGE {
				kind = 0 // Heterogeneous entity streams can contain either kind.
			}
			typ, err := p.entityType(kind)
			if err != nil {
				return nil, err
			}
			return negateIf(&Predicate{Op: PRED_IS_TYPE, Left: left, EntityType: typ}, negated), nil
		}
		op := PRED_IS_NULL
		if p.word("MISSING") {
			if left.kind != OP_ATTRIBUTE {
				return nil, problem(p.current, "IS MISSING требует пользовательское свойство")
			}
			p.advance()
			op = PRED_IS_MISSING
		} else if err := p.requireWord("NULL"); err != nil {
			return nil, err
		}
		return negateIf(&Predicate{Op: op, Left: left}, negated), nil
	}
	token := p.current
	var op PredicateOp
	switch token.kind {
	case tokenEqual:
		op = PRED_EQUAL
	case tokenNotEqual:
		op = PRED_NOT_EQUAL
	case tokenLess, tokenLeftArrow:
		op = PRED_LESS
	case tokenLessEqual:
		op = PRED_LESS_EQUAL
	case tokenGreater:
		op = PRED_GREATER
	case tokenGreaterEqual:
		op = PRED_GREATER_EQUAL
	default:
		if p.word("NOT") || p.predicateKeyword() {
			return p.keywordComparison(left, depth)
		}
		if left.kind == OP_SCALAR_VALUE && left.typ == TYPE_BOOL {
			if left.scalar.Bool {
				return &Predicate{Op: PRED_TRUE}, nil
			}
			return &Predicate{Op: PRED_FALSE}, nil
		}
		if left.typ == TYPE_BOOL {
			return &Predicate{Op: PRED_BOOL, Left: left}, nil
		}
		return nil, problem(token, "ожидается сравнение или IS NULL")
	}
	if token.kind == tokenLeftArrow {
		// In a comparison, <- is a less-than operator followed by a sign.
		p.current.kind = tokenDash
		p.current.pos++
	} else {
		p.advance()
	}
	right, err := p.filterValue(depth)
	if err != nil {
		return nil, err
	}
	return comparisonPredicate(op, left, right, token)
}

func comparisonPredicate(op PredicateOp, left, right *Expr, token token) (*Predicate, error) {
	var err error
	if left.typ == TYPE_GRAPH_ID {
		right, err = graphIDComparisonValue(right, token)
	} else if right.typ == TYPE_GRAPH_ID {
		left, err = graphIDComparisonValue(left, token)
	}
	if err != nil {
		return nil, err
	}
	if left.typ != right.typ && left.typ != TYPE_NULL && right.typ != TYPE_NULL &&
		left.typ != TYPE_ATTRIBUTE_VALUE && right.typ != TYPE_ATTRIBUTE_VALUE {
		return nil, problem(token, "несовместимые типы сравнения")
	}
	return &Predicate{Op: op, Left: left, Right: right}, nil
}

func graphIDComparisonValue(expr *Expr, token token) (*Expr, error) {
	if expr.typ != TYPE_STRING || expr.kind != OP_SCALAR_VALUE || expr.name != "" {
		return expr, nil
	}
	id, err := graphid.Parse(expr.scalar.String)
	if err != nil {
		return nil, problem(token, "ожидается канонический GraphID")
	}
	return &Expr{kind: OP_ID_LITERAL, typ: TYPE_GRAPH_ID, id: id}, nil
}

func (p *compiler) literalValue(depth int) (*Expr, error) {
	tok := p.current
	var input InputValue
	switch {
	case tok.kind == tokenString:
		p.advance()
		input = InputValue{Type: TYPE_STRING, String: tok.text}
	case tok.kind == tokenInteger || tok.kind == tokenDash:
		p.advance()
		raw := tok.text
		if tok.kind == tokenDash {
			raw = "-" + p.current.text
			if err := p.require(tokenInteger, "ожидается целое число"); err != nil {
				return nil, err
			}
		}
		number, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, problem(tok, "число вне диапазона Int64")
		}
		input = InputValue{Type: TYPE_INTEGER, Int64: number}
	case tok.kind == tokenParameter && p.inputs.Scalars[tok.text].Type != 0:
		p.advance()
		input = p.inputs.Scalars[tok.text]
		_, hasPacked := p.params[tok.text]
		_, hasText := p.textIDs[tok.text]
		if hasPacked || hasText {
			return nil, problem(tok, "параметр задан в двух форматах")
		}
		if !validInput(input) {
			return nil, problem(tok, "ожидается скалярный параметр")
		}
	case p.word("TRUE") || p.word("FALSE"):
		input = InputValue{Type: TYPE_BOOL, Bool: p.word("TRUE")}
		p.advance()
	case p.word("NULL"):
		p.advance()
		input.Type = TYPE_NULL
	default:
		return nil, problem(tok, "ожидается скалярное значение")
	}
	expr := &Expr{kind: OP_SCALAR_VALUE, typ: input.Type, scalar: input}
	if tok.kind == tokenParameter {
		expr.name = tok.text
	}
	return expr, nil
}

func (p *compiler) readRowCount(clause string) (int64, error) {
	p.advance()
	tok := p.current
	message := clause + " требует неотрицательное целое число или параметр Int64"
	if tok.kind != tokenInteger && tok.kind != tokenParameter && tok.kind != tokenDash {
		return 0, problem(tok, message)
	}
	value, err := p.filterValue(0)
	if err != nil {
		return 0, err
	}
	if value.kind != OP_SCALAR_VALUE || value.typ != TYPE_INTEGER || value.scalar.Int64 < 0 {
		return 0, problem(tok, message)
	}
	return value.scalar.Int64, nil
}

func (p *compiler) existsPredicate(depth int) (*Predicate, error) {
	isExists := p.word("EXISTS")
	p.advance()
	if err := p.require(tokenBraceOpen, "ожидается { после EXISTS"); err != nil {
		return nil, err
	}
	if isExists && p.word("FROM") {
		sub, err := p.readSubquery(depth, "EXISTS", tokenBraceClose)
		if err != nil {
			return nil, err
		}
		return &Predicate{Op: PRED_BOOL, Left: sub}, nil
	}
	// HAVING allocates extra aggregate slots while parsing its expression.
	// Nested MATCH slots would overlap those accumulators.
	if p.having != nil {
		return nil, problem(p.current, "вложенный MATCH недоступен в HAVING")
	}
	if isExists && p.word("IN") {
		return p.scopedPattern(depth)
	}
	if err := p.requireWord("MATCH"); err != nil {
		return nil, err
	}
	inner := *p
	inner.fixedBindings = inner.visibleBindings()
	slots := 0
	for _, binding := range inner.fixedBindings {
		slots = max(slots, binding.slot+1)
	}
	result := &Predicate{Op: PRED_EXISTS}
	if inner.word("MEMBER") || inner.word("OCCURRENCE") || inner.word("FRAGMENT") {
		stream, name, err := inner.fragmentPattern(depth)
		if err != nil {
			return nil, err
		}
		result.Stream, result.StreamSlot = stream, slots
		inner.fixedBindings[name] = patternBinding{typ: fragmentBindingType(stream.kind), slot: slots}
	} else {
		start := inner.current
		name, filter, err := inner.matchNode()
		if err != nil {
			return nil, err
		}
		anchor, ok := inner.fixedBindings[name]
		if !ok || anchor.typ != TYPE_NODE {
			return nil, problem(start, "EXISTS требует связанный стартовый узел")
		}
		result.Pattern, _, err = inner.fixedPatternFrom(anchor.slot, slots, filter)
		if err != nil {
			return nil, err
		}
	}
	var err error
	if result.Condition, err = inner.where(depth); err != nil {
		return nil, err
	}
	if err := inner.require(tokenBraceClose, "ожидается } после EXISTS"); err != nil {
		return nil, err
	}
	p.current, p.lexer = inner.current, inner.lexer
	p.viewDepth = max(p.viewDepth, inner.viewDepth)
	return result, nil
}

func (p *compiler) visibleBindings() map[string]patternBinding {
	bindings := maps.Clone(p.fixedBindings)
	if bindings == nil {
		bindings = make(map[string]patternBinding, 3)
	}
	// Conditions in a computed WRITE expression see all previously bound
	// objects. New MATCH slots must not replace any of their slots.
	if p.write != nil {
		for name, ref := range p.write.bindings {
			bindings[name] = patternBinding{typ: entityValueType(ref.Kind), slot: ref.Slot, step: -1}
		}
	}
	for _, item := range []struct {
		name string
		typ  ValueType
		slot int
	}{
		{p.binding, p.bindingType, 0},
		{p.matchTarget, TYPE_NODE, 1},
		{p.matchPath, TYPE_PATH, 2},
		{p.fragmentName, p.fragmentType, 1},
	} {
		if item.name != "" {
			bindings[item.name] = patternBinding{typ: item.typ, slot: item.slot}
		}
	}
	return bindings
}

// Only a whole conjunction of pure node-ID tests can be moved into expansion.
// General predicates keep their evaluation order and may read the snapshot.
func (p *compiler) pushNodeDifferences(pattern *FixedPattern, where *Predicate) *Predicate {
	terms := []*Predicate{where}
	if where.Op == PRED_AND {
		terms = where.Terms
	}
	if len(terms) > p.limits.MatchMaxDepth {
		return where
	}
	differences := make([]IDDifference, 0, len(terms))
	nodeBinding := func(expr *Expr) (patternBinding, bool) {
		if expr.kind != OP_FIELD_ID || expr.input.kind != OP_BINDING || expr.input.typ != TYPE_NODE {
			return patternBinding{}, false
		}
		binding, ok := p.fixedBindings[expr.input.name]
		return binding, ok
	}
	for _, term := range terms {
		if term.Op != PRED_NOT_EQUAL {
			return where
		}
		left, leftOK := nodeBinding(term.Left)
		right, rightOK := nodeBinding(term.Right)
		if !leftOK || !rightOK {
			return where
		}
		differences = append(differences, IDDifference{Left: left.slot, Right: right.slot, After: max(left.step, right.step)})
	}
	pattern.differences = differences
	return nil
}
