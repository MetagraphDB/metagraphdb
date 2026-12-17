package query

import (
	"regexp"
	"strings"
)

func negateIf(term *Predicate, negated bool) *Predicate {
	if !negated {
		return term
	}
	return &Predicate{Op: PRED_NOT, Terms: []*Predicate{term}}
}

func (p *compiler) followedBy(kind tokenKind) bool {
	l := p.lexer
	return l.next().kind == kind
}

// Parentheses can enclose a predicate or the left side of an expression.
// Inspect the token after the pair without compiling the contents twice.
func (p *compiler) scalarParentheses() bool {
	look := *p
	for level := 1; level != 0; {
		look.advance()
		switch look.current.kind {
		case tokenOpen:
			level++
		case tokenClose:
			level--
		case tokenInvalid, tokenEOF:
			return false
		}
	}
	look.advance()
	switch look.current.kind {
	case tokenDot, tokenEqual, tokenNotEqual, tokenLess, tokenLessEqual, tokenGreater, tokenGreaterEqual, tokenLeftArrow,
		tokenPlus, tokenDash, tokenStar, tokenSlash, tokenPercent:
		return true
	}
	return look.word("IS") || look.word("NOT") || look.predicateKeyword()
}

func (p *compiler) predicateKeyword() bool {
	if p.word("IN") {
		// WHERE true IN FRAGMENT (...) starts a scoped MATCH.
		l := p.lexer
		next := l.next()
		return next.kind != tokenWord || !strings.EqualFold(next.text, "FRAGMENT")
	}
	return p.word("BETWEEN") || p.word("LIKE") || p.word("REGEX") ||
		p.word("CONTAINS") || p.word("STARTS") || p.word("ENDS") ||
		p.word("SUBSET") || p.word("INTERSECTS") || p.word("TRANSITIVELY")
}

func (p *compiler) hasProperty(depth int) (*Predicate, error) {
	start := p.current
	p.advance()
	p.advance()
	property, err := p.expression(depth, false)
	if err != nil {
		return nil, err
	}
	if p.current.kind == tokenComma {
		p.advance()
		field := p.current
		if err := p.require(tokenString, "ожидается строковое имя свойства"); err != nil {
			return nil, err
		}
		property, err = selectField(field, property)
		if err != nil {
			return nil, err
		}
	}
	if property.kind != OP_ATTRIBUTE {
		return nil, problem(start, "HAS_PROPERTY требует пользовательское свойство")
	}
	if err := p.require(tokenClose, "ожидается ) после свойства"); err != nil {
		return nil, err
	}
	return negateIf(&Predicate{Op: PRED_IS_MISSING, Left: property}, true), nil
}

func (p *compiler) keywordComparison(left *Expr, depth int) (*Predicate, error) {
	negated := p.word("NOT")
	if negated {
		p.advance()
	}
	var bound int
	if p.word("TRANSITIVELY") {
		if left.typ != TYPE_FRAGMENT {
			return nil, problem(p.current, "TRANSITIVELY требует фрагмент слева")
		}
		p.advance()
		n, err := p.fragmentDepthLimit()
		if err != nil {
			return nil, err
		}
		bound = n
		if n == 0 {
			bound = -1
		}
		if !p.word("CONTAINS") {
			return nil, problem(p.current, "после TRANSITIVELY ожидается CONTAINS")
		}
	}
	op := p.current
	if op.kind != tokenWord {
		return nil, problem(op, "ожидается оператор после NOT")
	}
	p.advance()
	var result *Predicate
	var err error
	switch strings.ToUpper(op.text) {
	case "BETWEEN":
		result, err = p.between(left, depth, op)
	case "IN":
		result, err = p.inPredicate(left, depth, op)
	case "CONTAINS":
		switch {
		case p.word("PATTERN") && p.followedBy(tokenBraceOpen):
			target := *left
			target.fragmentDepth = bound
			result, err = p.fragmentPatternPredicate(&target, depth+1)
		case p.setQuantifier(left):
			name := "CONTAINS " + strings.ToUpper(p.current.text)
			p.advance()
			result, err = p.collectionSet(left, depth, op, name, bound)
		default:
			result, err = p.stringPredicate(left, depth, op)
		}
	case "SUBSET", "INTERSECTS":
		name := strings.ToUpper(op.text)
		if name == "SUBSET" {
			if err = p.requireWord("OF"); err != nil {
				return nil, err
			}
			name += " OF"
		}
		result, err = p.collectionSet(left, depth, op, name, 0)
	case "LIKE", "REGEX", "STARTS", "ENDS":
		result, err = p.stringPredicate(left, depth, op)
	default:
		return nil, problem(op, "ожидается оператор после NOT")
	}
	if err != nil {
		return nil, err
	}
	return negateIf(result, negated), nil
}

func (p *compiler) between(left *Expr, depth int, op token) (*Predicate, error) {
	bounds := [2]*Predicate{}
	for i, test := range []PredicateOp{PRED_GREATER_EQUAL, PRED_LESS_EQUAL} {
		if i == 1 {
			if err := p.requireWord("AND"); err != nil {
				return nil, err
			}
		}
		right, err := p.filterValue(depth)
		if err != nil {
			return nil, err
		}
		bounds[i], err = comparisonPredicate(test, left, right, op)
		if err != nil {
			return nil, err
		}
		left = bounds[i].Left
	}
	if isIntegerRange(bounds[0], bounds[1]) {
		return &Predicate{Op: PRED_INT_RANGE, Terms: bounds[:]}, nil
	}
	return &Predicate{Op: PRED_BETWEEN, Left: left, Values: []*Expr{bounds[0].Right, bounds[1].Right}}, nil
}

func (p *compiler) inPredicate(left *Expr, depth int, op token) (*Predicate, error) {
	pred := &Predicate{Op: PRED_IN, Left: left}
	add := func(item *Expr) error {
		if !item.typ.IsScalar() && item.typ != TYPE_ATTRIBUTE_VALUE {
			return problem(op, "IN требует список скалярных значений")
		}
		eq, err := comparisonPredicate(PRED_EQUAL, pred.Left, item, op)
		if err != nil {
			return err
		}
		pred.Left = eq.Left
		pred.Values = append(pred.Values, eq.Right)
		return nil
	}
	if p.current.kind == tokenParameter {
		if _, ok := p.inputs.GraphIDLists[p.current.text]; ok {
			if left.typ != TYPE_GRAPH_ID && left.typ != TYPE_ATTRIBUTE_VALUE && left.typ != TYPE_NULL {
				return nil, problem(op, "ожидается GraphID для сравнения со списком GraphID")
			}
			ids, err := p.graphIDsParam(p.limits.ReadMaxIDs)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				pred.Values = append(pred.Values, &Expr{kind: OP_ID_LITERAL, typ: TYPE_GRAPH_ID, id: id})
			}
			return pred, nil
		}
	}
	if p.current.kind != tokenOpen {
		values, err := p.expression(depth, false)
		if err != nil {
			return nil, err
		}
		if values.typ == TYPE_MEMBERS {
			pred.Left, err = graphIDComparisonValue(left, op)
			if err != nil {
				return nil, err
			}
			switch pred.Left.typ {
			case TYPE_GRAPH_ID, TYPE_NULL, TYPE_ATTRIBUTE_VALUE:
			default:
				return nil, problem(op, "IN MEMBERS требует GraphID")
			}
		} else if values.typ != TYPE_LIST && values.typ != TYPE_ATTRIBUTE_VALUE && values.typ != TYPE_NULL {
			return nil, problem(op, "IN требует список значений")
		}
		// Literal lists have the same coercions and lazy evaluation as
		// parenthesized IN values. No list is allocated per input row.
		if values.kind == OP_COLLECTION && values.name == "" {
			for _, item := range values.args {
				if err := add(item); err != nil {
					return nil, err
				}
			}
		} else {
			pred.Right = values
		}
		return pred, nil
	}
	p.advance()
	if p.word("FROM") {
		var err error
		pred.Right, err = p.readSubquery(depth+1, "COLLECT", tokenClose)
		if err != nil {
			return nil, err
		}
		// Check the projected type, not the projection expression itself.
		// A constant returned by a query already has its own type.
		elem := pred.Right.Subquery().columns[0].Expr.typ
		if !elem.IsScalar() && elem != TYPE_ATTRIBUTE_VALUE {
			return nil, problem(op, "подзапрос IN должен возвращать скалярные значения")
		}
		eq, err := comparisonPredicate(PRED_EQUAL, left, &Expr{typ: elem}, op)
		if err != nil {
			return nil, err
		}
		pred.Left = eq.Left
		return pred, nil
	}
	for {
		item, err := p.filterValue(depth + 1)
		if err != nil {
			return nil, err
		}
		if err := add(item); err != nil {
			return nil, err
		}
		if p.current.kind != tokenComma {
			break
		}
		p.advance()
	}
	return pred, p.require(tokenClose, "ожидается ) после списка IN")
}

func (p *compiler) stringPredicate(left *Expr, depth int, op token) (*Predicate, error) {
	kind := map[string]PredicateOp{"LIKE": PRED_LIKE, "REGEX": PRED_REGEX, "CONTAINS": PRED_CONTAINS, "STARTS": PRED_STARTS_WITH, "ENDS": PRED_ENDS_WITH}[strings.ToUpper(op.text)]
	if kind == PRED_STARTS_WITH || kind == PRED_ENDS_WITH {
		if err := p.requireWord("WITH"); err != nil {
			return nil, err
		}
	}
	at := p.current
	right, err := p.filterValue(depth)
	if err != nil {
		return nil, err
	}
	for _, expr := range []*Expr{left, right} {
		if expr.typ != TYPE_STRING && expr.typ != TYPE_ATTRIBUTE_VALUE && expr.typ != TYPE_NULL {
			return nil, problem(op, "оператор поиска требует строки")
		}
	}
	pred := &Predicate{Op: kind, Left: left, Right: right}
	if kind == PRED_LIKE || kind == PRED_REGEX {
		if right.kind != OP_SCALAR_VALUE {
			return nil, problem(at, "шаблон поиска должен быть литералом или параметром")
		}
		if right.typ != TYPE_NULL {
			pattern := right.scalar.String
			if kind == PRED_LIKE {
				pattern, err = likeRegexp(pattern, at)
				if err != nil {
					return nil, err
				}
			}
			pred.Matcher, err = regexp.Compile(pattern)
			if err != nil {
				return nil, problem(at, "некорректный шаблон поиска")
			}
		}
	}
	return pred, nil
}

// LIKE matches the entire string. Wildcards include line breaks and count
// Unicode code points. All other regexp syntax is literal.
func likeRegexp(pattern string, at token) (string, error) {
	var b strings.Builder
	b.WriteString("(?s)^")
	escaped := false
	for _, r := range pattern {
		switch {
		case escaped:
			b.WriteString(regexp.QuoteMeta(string(r)))
			escaped = false
		case r == '\\':
			escaped = true
		case r == '%':
			b.WriteString(".*")
		case r == '_':
			b.WriteByte('.')
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	if escaped {
		return "", problem(at, "незавершённое экранирование в LIKE")
	}
	b.WriteByte('$')
	return b.String(), nil
}
