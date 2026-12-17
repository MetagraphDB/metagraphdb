package query

import "strings"

// Argument accessors keep the slices owned by the plan.
func (e *Expr) ArgCount() int   { return len(e.args) }
func (e *Expr) Arg(i int) *Expr { return e.args[i] }
func (e *Expr) Condition(i int) *Predicate {
	if i >= len(e.conditions) {
		return nil
	}
	return e.conditions[i]
}

func (p *compiler) expression(depth int, allowIDLiteral bool) (*Expr, error) {
	return p.binary(depth, 1, allowIDLiteral, false)
}

func (p *compiler) filterValue(depth int) (*Expr, error) {
	return p.valueExpression(depth)
}

func (p *compiler) valueExpression(depth int) (*Expr, error) {
	start := p.current
	e, err := p.binary(depth, 1, false, true)
	if err != nil {
		return nil, err
	}
	if !e.typ.IsScalar() && e.typ != TYPE_ATTRIBUTE_VALUE {
		return nil, problem(start, "ожидается скалярное значение")
	}
	return e, nil
}

func arithmeticToken(kind tokenKind) (name string, precedence int) {
	switch kind {
	case tokenPlus:
		return "+", 1
	case tokenDash:
		return "-", 1
	case tokenStar:
		return "*", 2
	case tokenSlash:
		return "/", 2
	case tokenPercent:
		return "%", 2
	}
	return "", 0
}

// Consume higher-precedence operators on the right and fold ties to the left.
// Count the growing left spine too, since plans are traversed recursively.
func (p *compiler) binary(depth, minPriority int, allowID, stringsAllowed bool) (*Expr, error) {
	start := p.current
	if depth > p.limits.ExpressionMaxDepth {
		return nil, writeLimit(start, "глубина выражения превышает предел запроса")
	}
	var left *Expr
	var err error
	next := p.lexer
	switch {
	case start.kind == tokenDash && next.next().kind != tokenInteger:
		p.advance()
		left, err = p.binary(depth+1, 3, false, false)
		if err == nil {
			left, err = numberOperation(start, "NEGATE", left)
		}
	case start.kind == tokenInteger || start.kind == tokenDash || stringsAllowed && start.kind == tokenString:
		left, err = p.literalValue(depth)
	case p.word("CASE") && strings.EqualFold(next.next().text, "WHEN"):
		left, err = p.caseExpression(depth)
	default:
		left, err = p.primary(depth, allowID)
	}
	if err != nil {
		return nil, err
	}
	for {
		op := p.current
		name, priority := arithmeticToken(op.kind)
		if priority < minPriority {
			return left, nil
		}
		p.advance()
		depth++
		right, err := p.binary(depth, priority+1, false, true)
		if err != nil {
			return nil, err
		}
		left, err = numberOperation(op, name, left, right)
		if err != nil {
			return nil, err
		}
	}
}

func numberOperation(tok token, name string, args ...*Expr) (*Expr, error) {
	typ := TYPE_NULL
	for _, arg := range args {
		switch arg.typ {
		case TYPE_NULL:
			continue
		case TYPE_ATTRIBUTE_VALUE:
			if typ == TYPE_NULL {
				typ = TYPE_ATTRIBUTE_VALUE
			}
			continue
		case TYPE_INTEGER, TYPE_FLOAT, TYPE_DECIMAL:
			if name == "%" && arg.typ != TYPE_INTEGER {
				return nil, problem(tok, "остаток требует Int64")
			}
			if typ != TYPE_NULL && typ != TYPE_ATTRIBUTE_VALUE && typ != arg.typ {
				return nil, problem(tok, "для разных числовых типов требуется явное преобразование")
			}
			typ = arg.typ
		default:
			return nil, problem(tok, "ожидается числовой аргумент")
		}
	}
	return &Expr{kind: OP_COMPUTE, typ: typ, name: name, args: args, pos: tok.pos}, nil
}

func knownComputation(name string) bool {
	switch strings.ToUpper(name) {
	case "COALESCE", "NULLIF", "ABS", "ROUND", "LOWER", "UPPER", "LENGTH", "YEAR", "MONTH", "DAY", "HOUR", "MINUTE", "SECOND":
		return true
	}
	return false
}

func (p *compiler) computation(depth int, tok token) (*Expr, error) {
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(tok, "глубина выражения превышает предел запроса")
	}
	name := strings.ToUpper(tok.text)
	p.advance() // (
	previous := p.lazy
	defer func() { p.lazy = previous }()
	if name == "COALESCE" || name == "NULLIF" {
		p.lazy = true
	}
	e := &Expr{kind: OP_COMPUTE, name: name, pos: tok.pos}
	for {
		var arg *Expr
		var err error
		if name == "LENGTH" {
			arg, err = p.binary(depth+1, 1, false, true)
		} else {
			arg, err = p.valueExpression(depth + 1)
		}
		if err != nil {
			return nil, err
		}
		e.args = append(e.args, arg)
		if p.current.kind != tokenComma {
			break
		}
		p.advance()
	}
	if err := p.require(tokenClose, "ожидается ) после аргументов функции"); err != nil {
		return nil, err
	}
	first := e.args[0].typ
	switch name {
	case "COALESCE":
		return conditionalType(tok, e)
	case "NULLIF":
		if len(e.args) != 2 {
			return nil, problem(tok, "NULLIF требует два аргумента")
		}
		if _, err := conditionalType(tok, e); err != nil {
			return nil, err
		}
		e.typ = first
		return e, nil
	case "ROUND":
		if len(e.args) == 2 {
			switch e.args[1].typ {
			case TYPE_NULL, TYPE_INTEGER, TYPE_ATTRIBUTE_VALUE:
			default:
				return nil, problem(tok, "точность ROUND должна иметь тип Int64")
			}
			result, err := numberOperation(tok, name, e.args[0])
			if err != nil {
				return nil, err
			}
			result.args = e.args
			return result, nil
		}
	}
	if len(e.args) != 1 {
		return nil, problem(tok, "функция требует один аргумент")
	}
	switch name {
	case "ABS", "ROUND":
		return numberOperation(tok, name, e.args...)
	case "LOWER", "UPPER", "LENGTH":
		e.typ = TYPE_STRING
		if name == "LENGTH" {
			if first == TYPE_MEMBERS {
				return &Expr{kind: OP_SIZE, typ: TYPE_INTEGER, input: e.args[0]}, nil
			}
			e.typ = TYPE_INTEGER
		}
		if first != TYPE_NULL && first != TYPE_ATTRIBUTE_VALUE && first != TYPE_STRING &&
			!(name == "LENGTH" && (first == TYPE_BYTES || first == TYPE_PATH || first == TYPE_LIST)) {
			return nil, problem(tok, "неподходящий тип аргумента строковой функции")
		}
	default:
		e.typ = TYPE_INTEGER
		if first != TYPE_NULL && first != TYPE_ATTRIBUTE_VALUE && first != TYPE_DATETIME &&
			!(first == TYPE_DATE && (name == "YEAR" || name == "MONTH" || name == "DAY")) {
			return nil, problem(tok, "ожидается дата или момент времени")
		}
	}
	return e, nil
}

func (p *compiler) caseExpression(depth int) (*Expr, error) {
	start := p.current
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(start, "глубина выражения превышает предел запроса")
	}
	p.advance()
	previous := p.lazy
	defer func() { p.lazy = previous }()
	p.lazy = true
	e := &Expr{kind: OP_COMPUTE, name: "CASE", pos: start.pos}
	for p.word("WHEN") {
		p.advance()
		predicate, err := p.predicateOr(depth + 1)
		if err != nil {
			return nil, err
		}
		if err = p.requireWord("THEN"); err != nil {
			return nil, err
		}
		then, err := p.valueExpression(depth + 1)
		if err != nil {
			return nil, err
		}
		e.conditions = append(e.conditions, predicate)
		e.args = append(e.args, then)
	}
	if p.word("ELSE") {
		p.advance()
		otherwise, err := p.valueExpression(depth + 1)
		if err != nil {
			return nil, err
		}
		e.args = append(e.args, otherwise)
	}
	if err := p.requireWord("END"); err != nil {
		return nil, err
	}
	return conditionalType(start, e)
}

func conditionalType(tok token, e *Expr) (*Expr, error) {
	typ := TYPE_NULL
	dynamic := false
	for _, arg := range e.args {
		if arg.typ == TYPE_NULL {
			continue
		}
		if arg.typ == TYPE_ATTRIBUTE_VALUE {
			dynamic = true
			continue
		}
		if typ != TYPE_NULL && typ != arg.typ {
			return nil, problem(tok, "несовместимые типы ветвей выражения")
		}
		typ = arg.typ
	}
	if dynamic {
		typ = TYPE_ATTRIBUTE_VALUE
	}
	e.typ = typ
	return e, nil
}
