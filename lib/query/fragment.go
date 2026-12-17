package query

import "strings"

// MemberSeek identifies a direct membership filter with a fixed member ID.
func (p *Plan) MemberSeek() *Expr {
	if p.fragmentRows == nil || p.fragmentRows.kind != OP_MEMBERS {
		return nil
	}
	if other := bindingIDEquality(p.afterMatch, 1); fixedGraphID(other) {
		return other
	}
	return nil
}

// MemberIntersection identifies an equality-only semijoin over two fragment indexes.
func (p *Plan) MemberIntersection() *Expr {
	if p.fragmentRows == nil || p.fragmentRows.kind != OP_MEMBERS || p.hasLimit {
		return nil
	}
	exists := p.afterMatch
	if exists == nil || exists.Op != PRED_EXISTS || exists.Pattern != nil || exists.StreamSlot != 2 || exists.Stream.kind != OP_MEMBERS {
		return nil
	}
	right := exists.Stream.input
	if right.kind != OP_SEEK || !fixedGraphID(right.input) {
		return nil
	}
	if other := bindingIDEquality(exists.Condition, exists.StreamSlot); isBindingID(other, 1) {
		return right
	}
	return nil
}

// BatchMemberProperties matches an unfiltered projection of a fragment's members.
func (p *Plan) BatchMemberProperties() bool {
	if p.HasStages() {
		return false
	}
	if p.aggregate || p.fragmentRows == nil || p.fragmentRows.kind != OP_MEMBERS || p.afterMatch != nil || p.hasLimit || p.HasOrder() || p.offset > 0 {
		return false
	}
	var properties bool
	for _, column := range p.columns {
		expr := column.Expr
		if expr.input == nil || expr.input.kind != OP_BINDING || expr.input.bindingIndex != 1 {
			return false
		}
		switch expr.kind {
		case OP_ATTRIBUTE, OP_PROPERTIES:
			properties = true
		case OP_FIELD_ID:
		default:
			return false
		}
	}
	return properties
}

func bindingIDEquality(predicate *Predicate, slot int) *Expr {
	if predicate == nil || predicate.Op != PRED_EQUAL {
		return nil
	}
	if isBindingID(predicate.Left, slot) {
		return predicate.Right
	}
	if isBindingID(predicate.Right, slot) {
		return predicate.Left
	}
	return nil
}

func isBindingID(expr *Expr, slot int) bool {
	return expr != nil && expr.kind == OP_FIELD_ID && expr.input.kind == OP_BINDING && expr.input.bindingIndex == slot
}

func fixedGraphID(expr *Expr) bool {
	return expr != nil && expr.typ == TYPE_GRAPH_ID && (expr.kind == OP_PARAMETER || expr.kind == OP_ID_LITERAL)
}

func (p *compiler) compileFragmentMatch(plan *Plan) error {
	op, name, err := p.fragmentPattern(0)
	if err != nil {
		return err
	}
	p.fragmentType = fragmentBindingType(op.kind)
	p.fragmentName = name
	plan.fragmentRows = op
	if !p.depthClause() {
		return nil
	}
	p.advance()
	if op.kind != OP_OCCURRENCES && op.kind != OP_CONTAINING_DIRECT && op.kind != OP_CONTAINING_TRANSITIVE {
		return problem(p.current, "глубина доступна для вхождений и обратного поиска")
	}
	if err := p.words("DEPTH", "AS"); err != nil {
		return err
	}
	p.depthName, err = p.newFragmentBinding()
	return err
}

func fragmentBindingType(op Op) ValueType {
	switch op {
	case OP_NODE_MEMBERS:
		return TYPE_NODE
	case OP_EDGE_MEMBERS:
		return TYPE_EDGE
	case OP_MEMBERS:
		return TYPE_MEMBER
	case OP_OCCURRENCES:
		return TYPE_OCCURRENCE
	default:
		return TYPE_FRAGMENT
	}
}

func (p *compiler) fragmentPattern(depth int) (*Expr, string, error) {
	start := p.current
	isMember, isOccurrence, isFragment := p.word("MEMBER"), p.word("OCCURRENCE"), p.word("FRAGMENT")
	if !isMember && !isOccurrence && !isFragment {
		return nil, "", problem(start, "ожидается фрагментный шаблон")
	}
	p.advance()
	memberKind := OP_MEMBERS
	if isMember && (p.word("NODE") || p.word("EDGE")) {
		// A binding named node or edge is still legal in 0.4 queries.
		peek := p.lexer
		if !strings.EqualFold(peek.next().text, "IN") {
			memberKind = OP_NODE_MEMBERS
			if p.word("EDGE") {
				memberKind = OP_EDGE_MEMBERS
			}
			p.advance()
		}
	}
	name, err := p.newFragmentBinding()
	if err != nil {
		return nil, "", err
	}

	var kind Op
	var typ ValueType
	switch {
	case isMember:
		kind, typ = memberKind, TYPE_MEMBERS
		err = p.words("IN", "FRAGMENT")
	case isOccurrence:
		kind, typ = OP_OCCURRENCES, TYPE_OCCURRENCES
		err = p.words("IN", "HIERARCHY", "OF")
	case p.word("CONTAINING"):
		kind, typ = OP_CONTAINING_DIRECT, TYPE_FRAGMENT
		p.advance()
	default:
		kind, typ = OP_NESTED_FRAGMENTS, TYPE_FRAGMENT
		err = p.words("NESTED", "IN")
	}
	if err != nil {
		return nil, "", err
	}
	input, err := p.expression(depth, false)
	if err != nil {
		return nil, "", err
	}
	if kind == OP_CONTAINING_DIRECT {
		if input.typ != TYPE_NODE && input.typ != TYPE_EDGE || input.kind != OP_BINDING && input.kind != OP_OUTER {
			return nil, "", problem(start, "CONTAINING требует связанный узел или ребро")
		}
		switch {
		case p.word("DIRECTLY"):
		case p.word("TRANSITIVELY"):
			kind = OP_CONTAINING_TRANSITIVE
		default:
			return nil, "", problem(p.current, "ожидается DIRECTLY или TRANSITIVELY")
		}
		p.advance()
	} else if input.typ != TYPE_FRAGMENT {
		return nil, "", problem(start, "ожидается фрагмент")
	}
	expr := &Expr{kind: kind, typ: typ, input: input}
	if kind == OP_OCCURRENCES || kind == OP_NESTED_FRAGMENTS || kind == OP_CONTAINING_TRANSITIVE {
		expr.fragmentDepth, err = p.fragmentDepthLimit()
	}
	return expr, name, err
}

func (p *compiler) countFragmentRows(depth int) (*Expr, error) {
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(p.current, "глубина выражения превышает предел запроса")
	}
	// COUNT and EXISTS have identical binding and visibility rules.
	sub, err := p.existsPredicate(depth + 1)
	if err != nil {
		return nil, err
	}
	if sub.Condition == nil && sub.Stream != nil && (sub.Stream.kind == OP_MEMBERS || sub.Stream.kind == OP_OCCURRENCES) {
		return &Expr{kind: OP_SIZE, typ: TYPE_INTEGER, input: sub.Stream}, nil
	}
	p.hasCountMatch = true
	return &Expr{kind: OP_COUNT_MATCH, typ: TYPE_INTEGER, countMatch: sub}, nil
}

func (p *compiler) words(words ...string) error {
	for _, word := range words {
		if err := p.requireWord(word); err != nil {
			return err
		}
	}
	return nil
}

func (p *compiler) newFragmentBinding() (string, error) {
	start := p.current
	name, err := p.identifier()
	if err != nil {
		return "", err
	}
	if _, exists := p.fixedBindings[name]; exists || name == p.binding || name == p.fragmentName || name == p.depthName || name == p.matchTarget || name == p.matchPath {
		return "", problem(start, "имя уже связано")
	}
	return name, nil
}

// Depth zero means no explicit bound. A transitive scope uses -1 for
// unlimited depth, since zero on a scope already means direct membership.
func (e *Expr) FragmentDepth() int { return e.fragmentDepth }

func (p *compiler) fragmentDepthLimit() (int, error) {
	if !p.word("MAX") {
		return 0, nil
	}
	p.advance()
	if err := p.requireWord("DEPTH"); err != nil {
		return 0, err
	}
	start := p.current
	n, err := p.readDepth()
	if err == nil && n == 0 {
		return 0, problem(start, "глубина фрагмента начинается с 1")
	}
	return n, err
}

type fragmentFunction struct {
	stream bool
	arity  int
	result ValueType
}

// Stream functions are valid only as FROM sources. In particular, their
// element type must never let them masquerade as a scalar edge or fragment.
var fragmentFunctions = map[string]fragmentFunction{
	"TYPEOF":                      {false, 1, TYPE_STRING},
	"FRAGMENT_CYCLE":              {false, 1, TYPE_LIST},
	"FRAGMENT_CHAIN":              {false, 1, TYPE_LIST},
	"SUBGRAPH":                    {false, 1, TYPE_LIST},
	"HAS_FRAGMENT_CYCLE":          {false, 1, TYPE_BOOL},
	"IS_SUBSET":                   {false, 2, TYPE_BOOL},
	"SAME_MEMBERS":                {false, 2, TYPE_BOOL},
	"OVERLAPS":                    {false, 2, TYPE_BOOL},
	"MEMBER_UNION":                {true, 2, TYPE_MEMBERS},
	"MEMBER_INTERSECTION":         {true, 2, TYPE_MEMBERS},
	"MEMBER_DIFFERENCE":           {true, 2, TYPE_MEMBERS},
	"MEMBER_SYMMETRIC_DIFFERENCE": {true, 2, TYPE_MEMBERS},
	"COMMON_ANCESTORS":            {true, 2, TYPE_FRAGMENT},
	"BOUNDARY_EDGES":              {true, 1, TYPE_EDGE},
	"INCOMING_EDGES":              {true, 1, TYPE_EDGE},
	"OUTGOING_EDGES":              {true, 1, TYPE_EDGE},
}

func (p *compiler) fragmentFunction(depth int, name token, fn fragmentFunction) (*Expr, error) {
	if p.write != nil {
		return nil, problem(name, "функция доступна только при чтении")
	}
	expr := &Expr{kind: OP_FRAGMENT_FUNCTION, typ: fn.result, name: strings.ToUpper(name.text)}
	if fn.stream {
		expr.kind = OP_FRAGMENT_STREAM
	}
	arg, err := p.nestedExpression(depth, false)
	if err != nil {
		return nil, err
	}
	expr.args = []*Expr{arg}
	if fn.arity == 2 {
		if err := p.require(tokenComma, "ожидается второй фрагмент"); err != nil {
			return nil, err
		}
		second, err := p.expression(depth+1, false)
		if err != nil {
			return nil, err
		}
		expr.args = append(expr.args, second)
	}
	if err := p.require(tokenClose, "ожидается )"); err != nil {
		return nil, err
	}
	switch expr.name {
	case "TYPEOF":
		switch arg.typ {
		case TYPE_MEMBER, TYPE_NODE, TYPE_EDGE, TYPE_FRAGMENT, TYPE_ENTITY, TYPE_OCCURRENCE:
		default:
			return nil, problem(name, "TYPEOF требует сущность")
		}
	case "FRAGMENT_CHAIN":
		if arg.typ != TYPE_OCCURRENCE {
			return nil, problem(name, "FRAGMENT_CHAIN требует вхождение")
		}
	default:
		for _, a := range expr.args {
			if a.typ != TYPE_FRAGMENT {
				return nil, problem(name, "ожидается фрагмент")
			}
		}
	}
	return expr, nil
}

func (e *Expr) fragmentItemType() ValueType {
	if e.name == "SUBGRAPH" {
		return TYPE_MEMBER
	}
	return TYPE_GRAPH_ID
}
