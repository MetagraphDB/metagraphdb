package query

import "strings"

func knownLambda(name string) bool {
	switch strings.ToUpper(name) {
	case "ANY", "ALL", "NONE", "SINGLE", "FILTER", "MAP", "REDUCE", "FLATTEN", "DISTINCT", "LIST_DISTINCT":
		return true
	}
	return false
}

// Keep UNWIND and expression-local bindings consistent. NULL elements
// don't change the static type of the other entries.
func (p *compiler) listItemType(list *Expr) ValueType {
	if item := inferItemType(list, false); item != TYPE_NULL && item != 0 {
		return item
	}
	return TYPE_ATTRIBUTE_VALUE
}

// With flatten, infer the leaf type to retain field access on values
// such as FLATTEN([SUBGRAPH(f), SUBGRAPH(g)]).
func inferItemType(list *Expr, flatten bool) ValueType {
	if list.typ == TYPE_MEMBERS {
		return TYPE_GRAPH_ID
	}
	if list.typ != TYPE_LIST {
		if flatten {
			return list.typ
		}
		return TYPE_ATTRIBUTE_VALUE
	}
	element := func(item *Expr) ValueType {
		if flatten {
			return inferItemType(item, true)
		}
		return item.typ
	}
	switch list.kind {
	case OP_BINDING, OP_OUTER:
		if list.itemType != 0 && !(flatten && list.itemType == TYPE_LIST) {
			return list.itemType
		}
	case OP_FRAGMENT_FUNCTION:
		return list.fragmentItemType()
	case OP_TYPES:
		return TYPE_STRING
	case OP_PATH_FUNC:
		return TYPE_GRAPH_ID
	case OP_SUBQUERY:
		col := list.withInput.columns[0].Expr
		if list.name == "COLLECT" {
			return element(col)
		}
		return inferItemType(col, flatten)
	case OP_COLLECT:
		return element(list.input)
	case OP_COLLECTION:
		var typ ValueType
		for _, arg := range list.args {
			item := element(arg)
			if item == TYPE_NULL || item == 0 {
				continue
			}
			if typ != 0 && item != typ {
				return TYPE_ATTRIBUTE_VALUE
			}
			typ = item
		}
		return typ
	case OP_LAMBDA:
		switch list.name {
		case "MAP":
			return element(list.args[1])
		case "FLATTEN", "DISTINCT", "FILTER":
			return inferItemType(list.args[0], flatten || list.name == "FLATTEN")
		}
	}
	return TYPE_ATTRIBUTE_VALUE
}

// The input list (args[0]) and initial value (args[2] for REDUCE)
// use the enclosing scope. Only the body can read the new bindings.
func (p *compiler) lambda(depth int) (*Expr, error) {
	start := p.current
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(start, "глубина выражения превышает предел запроса")
	}
	op := strings.ToUpper(start.text)
	if op == "LIST_DISTINCT" {
		op = "DISTINCT"
	}
	x := &Expr{kind: OP_LAMBDA, name: op, pos: start.pos, typ: TYPE_LIST}
	p.advance()
	if err := p.require(tokenOpen, "ожидается ( после имени функции"); err != nil {
		return nil, err
	}
	var initial *Expr
	var accName string
	var err error
	if op == "REDUCE" {
		if accName, err = p.identifier(); err != nil {
			return nil, err
		}
		if err = p.require(tokenEqual, "ожидается = после имени аккумулятора"); err != nil {
			return nil, err
		}
		if initial, err = p.valueExpression(depth + 1); err != nil {
			return nil, err
		}
		if err = p.require(tokenComma, "ожидается запятая после начального значения"); err != nil {
			return nil, err
		}
	}
	var itemName string
	if op != "FLATTEN" && op != "DISTINCT" {
		if itemName, err = p.identifier(); err != nil {
			return nil, err
		}
		if err = p.requireWord("IN"); err != nil {
			return nil, err
		}
	}
	input, err := p.expression(depth+1, false)
	if err != nil {
		return nil, err
	}
	switch input.typ {
	case TYPE_LIST, TYPE_MEMBERS, TYPE_ATTRIBUTE_VALUE, TYPE_NULL:
	default:
		return nil, problem(start, op+" требует список")
	}
	x.args = []*Expr{input}
	if itemName == "" {
		return x, p.require(tokenClose, "ожидается ) после списка")
	}

	previous, lazy, having := p.fixedBindings, p.lazy, p.having
	defer func() { p.fixedBindings, p.lazy, p.having = previous, lazy, having }()
	// Local slots are private to this invocation, even inside a nested
	// MATCH or a projection with hidden HAVING aggregate columns.
	p.fixedBindings = p.visibleBindings()
	p.lazy, p.having = true, nil
	for _, b := range p.fixedBindings {
		x.bindingIndex = max(x.bindingIndex, b.slot+1)
	}
	bind := func(name string, typ ValueType) error {
		if _, found := p.fixedBindings[name]; found || name == p.depthName || p.write != nil && name == p.write.rowName {
			return problem(start, "имя переменной уже занято: "+name)
		}
		p.fixedBindings[name] = patternBinding{typ: typ, slot: x.bindingIndex + len(x.keys), step: -1}
		x.keys = append(x.keys, name)
		return nil
	}
	if err := bind(itemName, p.listItemType(input)); err != nil {
		return nil, err
	}
	switch op {
	case "REDUCE", "MAP":
		if initial != nil {
			typ := initial.typ
			if typ == TYPE_NULL {
				typ = TYPE_ATTRIBUTE_VALUE
			}
			if err := bind(accName, typ); err != nil {
				return nil, err
			}
		}
		if err := p.require(tokenPipe, "ожидается | перед выражением"); err != nil {
			return nil, err
		}
		body, err := p.binary(depth+1, 1, false, true)
		if err != nil {
			return nil, err
		}
		switch body.typ {
		case TYPE_MEMBERS, TYPE_ENTITIES, TYPE_OCCURRENCES:
			return nil, problem(start, "поток нельзя поместить в коллекцию")
		}
		x.args = append(x.args, body)
		if initial != nil {
			if !body.typ.IsScalar() && body.typ != TYPE_ATTRIBUTE_VALUE {
				return nil, problem(start, "REDUCE требует скалярное выражение")
			}
			if initial.typ != TYPE_NULL && initial.typ != TYPE_ATTRIBUTE_VALUE && body.typ != TYPE_NULL && body.typ != TYPE_ATTRIBUTE_VALUE && initial.typ != body.typ {
				return nil, problem(start, "REDUCE требует один тип аккумулятора")
			}
			x.args = append(x.args, initial)
			x.typ = initial.typ
			if x.typ == TYPE_NULL {
				x.typ = body.typ
			}
		}
	default:
		if err := p.requireWord("WHERE"); err != nil {
			return nil, err
		}
		test, err := p.predicateOr(depth + 1)
		if err != nil {
			return nil, err
		}
		x.conditions = []*Predicate{test}
		if op != "FILTER" {
			x.typ = TYPE_BOOL
		}
	}
	return x, p.require(tokenClose, "ожидается ) после выражения")
}

func (x *Expr) describeLambda(logical bool) string {
	var args []string
	for _, arg := range x.args {
		args = append(args, arg.describe(logical))
	}
	for _, test := range x.conditions {
		args = append(args, test.describe(logical))
	}
	return x.name + "(" + strings.Join(args, ", ") + ")"
}
