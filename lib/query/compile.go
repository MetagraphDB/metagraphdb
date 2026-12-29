package query

import (
	"strings"
	"unicode/utf8"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
)

const graphIDField = "_id"

// Compile проверяет текст и связывает параметры без доступа к базе.
func Compile(text string, params map[string]uint64) (*Plan, error) {
	return CompileWithTextIDs(text, params, nil)
}

// CompileWithTextIDs принимает также именованные GraphID в текстовом формате.
func CompileWithTextIDs(text string, params map[string]uint64, textIDs map[string]string) (*Plan, error) {
	return CompileRequest(text, Inputs{NumericIDs: params, TextIDs: textIDs})
}

func CompileRequest(text string, inputs Inputs) (*Plan, error) {
	limits := inputs.Limits.Effective()
	if len(text) > limits.TextMaxBytes {
		return nil, &CompileError{Offset: limits.TextMaxBytes, Message: "размер текста превышает предел запроса", Limit: true}
	}
	for pos := 0; pos < len(text); {
		r, size := utf8.DecodeRuneInString(text[pos:])
		if r == utf8.RuneError && size == 1 {
			return nil, &CompileError{Offset: pos, Message: "текст запроса должен быть в UTF-8"}
		}
		pos += size
	}
	p := compiler{lexer: lexer{text: text}, params: inputs.NumericIDs, textIDs: inputs.TextIDs, inputs: inputs, limits: limits}
	p.advance()
	plan, err := p.compile()
	if err == nil {
		plan.catalogVersion = inputs.CatalogVersion
		plan.catalogResolved = inputs.CatalogVersion != 0 || inputs.EntityTypes != nil
		plan.viewDepth = p.viewDepth
	}
	return plan, err
}

type compiler struct {
	outer             *outerScope
	viewDepth         int
	hasCountMatch     bool
	compiledFunctions map[string]*compiledFunction
	defining          map[string]bool
	nesting           int
	having            *havingContext
	lexer             lexer
	current           token
	params            map[string]uint64
	textIDs           map[string]string
	binding           string
	bindingType       ValueType
	fragmentName      string
	fragmentType      ValueType
	depthName         string
	matchTarget       string
	matchPath         string
	fixedBindings     map[string]patternBinding
	inputs            Inputs
	limits            config.QueryLimits
	write             *writeCompiler
	lazy              bool
	nullable          bool
}

func (p *compiler) compile() (*Plan, error) {
	plan := &Plan{explain: p.word("EXPLAIN")}
	if plan.explain {
		p.advance()
		if p.word("ANALYZE") {
			p.advance()
			plan.explain = false
			plan.profile = true
		}
	} else if p.word("PROFILE") {
		p.advance()
		plan.profile = true
	}
	if plan.profile && !p.word("FROM") && !p.word("MATCH") {
		return nil, problem(p.current, "PROFILE и EXPLAIN ANALYZE поддерживают только чтение FROM или MATCH")
	}
	if p.word("WRITE") {
		return p.compileWrite(plan)
	}
	if _, err := p.readPlan(plan); err != nil {
		return nil, err
	}
	if p.current.kind == tokenSemicolon {
		p.advance()
	}
	if p.current.kind != tokenEOF {
		return nil, problem(p.current, "ожидается конец запроса")
	}
	return plan, nil
}

func (p *compiler) readBranch(plan *Plan) (*Plan, error) {
	if p.word("MATCH") {
		if err := p.typedMatchSource(plan); err != nil {
			return nil, err
		}
		return p.readBranchTail(plan)
	}
	if err := p.requireWord("FROM"); err != nil {
		return nil, err
	}
	start := p.current
	source, err := p.readSource(plan)
	if err != nil {
		return nil, err
	}
	if source.kind == OP_VIEW {
		p.bindingType = TYPE_PROPERTIES
	} else if p.bindingType = sourceBinding(source.typ); p.bindingType == 0 {
		return nil, problem(start, "ожидается узел, фрагмент либо список участников или вхождений во FROM")
	}
	plan.source = source
	if err := p.requireWord("AS"); err != nil {
		return nil, err
	}
	if p.binding, err = p.identifier(); err != nil {
		return nil, err
	}
	where, err := p.where(0)
	if err != nil {
		return nil, err
	}
	plan.beforeMatch = combinePredicates(PRED_AND, plan.beforeMatch, where)
	if p.word("IN") {
		if plan.fragmentScope, err = p.fragmentScope(); err != nil {
			return nil, err
		}
		if !p.word("MATCH") {
			return nil, problem(p.current, "в области фрагмента ожидается MATCH")
		}
	}
	if p.word("MATCH") {
		p.advance()
		if plan.fragmentScope == nil && (p.word("FRAGMENT") || p.word("MEMBER") || p.word("OCCURRENCE")) {
			if err := p.compileFragmentMatch(plan); err != nil {
				return nil, err
			}
		} else {
			if plan.match, err = p.match(); err != nil {
				return nil, err
			}
			plan.hasMatch = true
		}
	}
	return p.readBranchTail(plan)
}

func (p *compiler) readBranchTail(plan *Plan) (*Plan, error) {
	var err error
	if f := plan.match.Fixed; f != nil {
		if plan.fragmentScope != nil && (f.hasNesting() || p.bindingType != TYPE_NODE) {
			return nil, problem(p.current, "вложенность недоступна в области фрагмента")
		}
		if err = p.nestingDepth(f); err != nil {
			return nil, err
		}
	}
	if plan.hasMatch || plan.fragmentRows != nil {
		if plan.afterMatch, err = p.where(0); err != nil {
			return nil, err
		}
	}
	if plan.fragmentScope != nil {
		if err := p.require(tokenBraceClose, "ожидается } после MATCH"); err != nil {
			return nil, err
		}
		outside, err := p.where(0)
		if err != nil {
			return nil, err
		}
		plan.afterMatch = combinePredicates(PRED_AND, plan.afterMatch, outside)
	}
	if plan.match.Fixed != nil && plan.afterMatch != nil {
		plan.afterMatch = p.pushNodeDifferences(plan.match.Fixed, plan.afterMatch)
	}
	if err := p.stages(plan); err != nil {
		return nil, err
	}
	if err := p.requireWord("RETURN"); err != nil {
		return nil, err
	}
	if err := p.readProjection(plan); err != nil {
		return nil, err
	}
	if err := p.readOrderAndPage(plan); err != nil {
		return nil, err
	}
	plan.planSourceSeek()
	return plan, nil
}

func (p *compiler) readSource(plan *Plan) (*Expr, error) {
	if p.word("TYPE") && p.followedBy(tokenOpen) {
		return p.readTypeSource(plan)
	}
	if p.word("VIEW") {
		return p.readView()
	}
	if p.word("METAGRAPH") {
		p.advance()
		return &Expr{kind: OP_SCAN_METAGRAPH, typ: TYPE_ENTITIES}, nil
	}
	if p.current.kind == tokenWord {
		if fn, ok := fragmentFunctions[strings.ToUpper(p.current.text)]; ok && fn.stream {
			name := p.current
			p.advance()
			return p.fragmentFunction(0, name, fn)
		}
	}
	if p.word("NODE") || p.word("EDGE") || p.word("FRAGMENT") {
		lookahead := p.lexer
		next := lookahead.next()
		if next.kind == tokenWord && strings.EqualFold(next.text, "AS") {
			kind, typ := OP_SCAN_NODES, TYPE_NODE
			if p.word("EDGE") {
				kind, typ = OP_SCAN_EDGES, TYPE_EDGE
			} else if p.word("FRAGMENT") {
				kind, typ = OP_SCAN_FRAGMENTS, TYPE_FRAGMENT
			}
			p.advance()
			return &Expr{kind: kind, typ: typ}, nil
		}
	}
	return p.expression(0, false)
}

func sourceBinding(typ ValueType) ValueType {
	switch typ {
	case TYPE_FRAGMENT, TYPE_NODE, TYPE_EDGE:
		return typ
	case TYPE_MEMBERS:
		return TYPE_MEMBER
	case TYPE_OCCURRENCES:
		return TYPE_OCCURRENCE
	case TYPE_ENTITIES:
		return TYPE_ENTITY
	default:
		return 0
	}
}

func (p *compiler) projections(distinctCall *Plan) ([]Column, error) {
	var cols []Column
	names := make(map[string]bool)
	for {
		start := p.current
		col, err := p.projection(distinctCall)
		distinctCall = nil
		if err != nil {
			return nil, err
		}
		if names[col.Name] {
			return nil, problem(start, "повтор имени выходного столбца")
		}
		names[col.Name] = true
		cols = append(cols, col)
		if p.current.kind != tokenComma {
			return cols, nil
		}
		p.advance()
	}
}

func (e *Expr) scalarProjection() bool {
	if e.kind == OP_TYPES || e.kind == OP_COLLECTION || e.kind == OP_LAMBDA || e.kind == OP_SUBQUERY {
		return true
	}
	if e.kind == OP_FRAGMENT_FUNCTION {
		return true
	}
	if e.kind == OP_PATH_FUNC {
		return true
	}
	switch e.kind {
	case OP_COMPUTE, OP_CAST, OP_SCALAR_VALUE, OP_ID_LITERAL, OP_ROW_FIELD, OP_PARAMETER:
		return true
	}
	return false
}

func (p *compiler) projection(distinctCall *Plan) (Column, error) {
	start := p.current
	var expr *Expr
	var err error
	if p.isAggregate() {
		if p.write != nil {
			return Column{}, problem(start, "агрегаты недоступны при записи")
		}
		expr, err = p.aggregateExpr(0)
	} else {
		expr, err = p.expression(0, false)
	}
	if err != nil {
		return Column{}, err
	}
	if distinctCall != nil && (expr.typ == TYPE_MEMBERS || expr.typ == TYPE_LIST) {
		distinctCall.distinct = false
		expr = &Expr{kind: OP_LAMBDA, typ: TYPE_LIST, name: "DISTINCT", args: []*Expr{expr}, pos: start.pos}
	}
	switch expr.typ {
	case TYPE_PATH, TYPE_ATTRIBUTE_VALUE, TYPE_PROPERTIES, TYPE_LIST:
	case TYPE_NODE, TYPE_EDGE, TYPE_FRAGMENT, TYPE_MEMBER, TYPE_ENTITY, TYPE_OCCURRENCE:
	default:
		if !expr.typ.IsScalar() {
			return Column{}, problem(start, "неподдерживаемый тип выходного столбца")
		}
	}
	if p.write != nil && expr.kind != OP_BINDING && !expr.scalarProjection() {
		if (expr.kind != OP_FIELD_ID && expr.kind != OP_ATTRIBUTE) || expr.input.kind != OP_BINDING {
			return Column{}, problem(start, "в WRITE можно вывести связанную сущность, её _id или атрибут")
		}
	}
	var name string
	switch expr.kind {
	case OP_TYPES:
		name = "types"
	case OP_BINDING, OP_OUTER, OP_MAP_FIELD, OP_FIELD_ID, OP_FIELD_FRAGMENT, OP_FIELD_DEPTH, OP_ATTRIBUTE, OP_ENTITY_FIELD, OP_PROPERTIES:
		name = expr.name
	}
	if p.matchTarget != "" || p.fixedBindings != nil {
		switch {
		case expr.scalarProjection(), expr.Aggregate(), expr.kind == OP_COUNT_MATCH, expr.kind == OP_SIZE:
		case expr.kind == OP_BINDING || expr.kind == OP_OUTER:
			name = expr.name
		case (expr.kind == OP_MAP_FIELD || expr.kind == OP_FIELD_ID || expr.kind == OP_ATTRIBUTE || expr.kind == OP_ENTITY_FIELD || expr.kind == OP_PROPERTIES) && (expr.input.kind == OP_BINDING || expr.input.kind == OP_OUTER):
			name = expr.input.name + "." + name
		default:
			return Column{}, problem(start, "после MATCH можно вывести сущности, их поля и путь из шаблона")
		}
	}
	if p.word("AS") {
		p.advance()
		name, err = p.identifier()
		if err != nil {
			return Column{}, err
		}
	}
	if name == "" && expr.kind != OP_ATTRIBUTE {
		return Column{}, problem(start, "для выражения нужен псевдоним AS")
	}
	return Column{Name: name, Expr: expr}, nil
}

func (p *compiler) primary(depth int, allowIDLiteral bool) (*Expr, error) {
	expr, err := p.atom(depth, allowIDLiteral)
	if err != nil {
		return nil, err
	}
	for p.current.kind == tokenDot {
		p.advance()
		field := p.current
		if field.kind != tokenString && field.kind != tokenWord {
			return nil, problem(field, "ожидается имя выходного поля")
		}
		p.advance()
		if expr, err = selectField(field, expr); err != nil {
			return nil, err
		}
	}
	return expr, nil
}

func (p *compiler) atom(depth int, allowIDLiteral bool) (*Expr, error) {
	tok := p.current
	if p.defining != nil && (tok.kind == tokenParameter || tok.kind == tokenBraceOpen || tok.kind == tokenBracketOpen || p.word("COUNT")) {
		return nil, problem(tok, "в функции доступны только скалярные выражения и аргументы")
	}
	switch tok.kind {
	case tokenOpen:
		look := p.lexer
		if next := look.next(); next.kind == tokenWord && strings.EqualFold(next.text, "FROM") {
			p.advance()
			return p.readSubquery(depth+1, "SCALAR", tokenClose)
		}
		expr, err := p.nestedExpression(depth, allowIDLiteral)
		if err != nil {
			return nil, err
		}
		return expr, p.require(tokenClose, "ожидается )")
	case tokenBracketOpen, tokenBraceOpen:
		return p.collection(depth)
	case tokenParameter:
		if _, ok := p.inputs.GraphIDLists[tok.text]; ok {
			ids, err := p.graphIDsParam(p.limits.ReadMaxIDs)
			if err != nil {
				return nil, err
			}
			list := &Expr{kind: OP_COLLECTION, typ: TYPE_LIST, name: tok.text, pos: tok.pos}
			for _, id := range ids {
				list.args = append(list.args, &Expr{kind: OP_ID_LITERAL, typ: TYPE_GRAPH_ID, id: id, pos: tok.pos})
			}
			return list, nil
		}
		if _, ok := p.inputs.Lists[tok.text]; ok || p.inputs.Maps[tok.text] != nil {
			return p.listParam(tok)
		}
		if p.inputs.Scalars[tok.text].Type != 0 {
			return p.literalValue(depth)
		}
		p.advance()
		return p.parameter(tok)
	case tokenString:
		if !allowIDLiteral {
			return nil, problem(tok, "строковый GraphID допустим только как аргумент поиска по ID")
		}
		id, err := graphid.Parse(tok.text)
		if err != nil {
			return nil, problem(tok, "ожидается канонический GraphID в строке")
		}
		p.advance()
		return &Expr{kind: OP_ID_LITERAL, typ: TYPE_GRAPH_ID, id: id, pos: tok.pos}, nil
	case tokenWord:
		if p.followedBy(tokenDot) {
			look := p.lexer
			look.next()
			part := look.next()
			if part.kind == tokenWord && look.next().kind == tokenOpen {
				tok.text += "." + part.text
				p.current = token{kind: tokenOpen, pos: part.pos + len(part.text)}
				p.lexer = look
				return p.function(depth, tok)
			}
		}
		if (p.word("COLLECT") || p.word("SCALAR") || p.word("EXISTS")) && p.followedBy(tokenBraceOpen) {
			mode := strings.ToUpper(tok.text)
			p.advance()
			p.advance()
			return p.readSubquery(depth+1, mode, tokenBraceClose)
		}
		if knownLambda(tok.text) && p.followedBy(tokenOpen) {
			if p.defining != nil {
				return nil, problem(tok, "коллекции недоступны внутри скалярной функции")
			}
			return p.lambda(depth)
		}
		if p.having != nil {
			look := p.lexer
			if p.isAggregate() || look.next().kind == tokenDot {
				return p.havingValue(depth)
			}
		}
		if p.word("NULL") || p.word("TRUE") || p.word("FALSE") {
			return p.literalValue(depth)
		}
		if p.word("FRAGMENT") {
			p.advance()
			return p.function(depth, tok)
		}
		if p.word("COUNT") {
			return p.countFragmentRows(depth)
		}
		if reserved(tok.text) {
			return nil, problem(tok, "неподдерживаемая конструкция в выражении")
		}
		p.advance()
		if p.current.kind == tokenOpen {
			return p.function(depth, tok)
		}
		if p.write != nil && tok.text == p.write.rowName {
			return p.writeRowField()
		}
		if e := p.localBinding(tok.text); e != nil {
			return e, nil
		}
		if e := p.outerBinding(tok.text); e != nil {
			return e, nil
		}
		return nil, problem(tok, "неизвестное имя")
	default:
		return nil, problem(tok, "ожидается выражение")
	}
}

func (p *compiler) localBinding(name string) *Expr {
	if name == p.binding {
		return &Expr{kind: OP_BINDING, typ: p.bindingType, name: name}
	}
	if name == p.fragmentName || name == p.depthName {
		binding := &Expr{kind: OP_BINDING, typ: p.fragmentType, name: p.fragmentName, bindingIndex: 1}
		if name == p.depthName {
			return &Expr{kind: OP_FIELD_DEPTH, typ: TYPE_INTEGER, input: binding, name: name}
		}
		return binding
	}
	if name == p.matchTarget {
		return &Expr{kind: OP_BINDING, typ: TYPE_NODE, name: name, bindingIndex: 1}
	}
	if name == p.matchPath {
		return &Expr{kind: OP_BINDING, typ: TYPE_PATH, name: name, bindingIndex: 2}
	}
	if binding, ok := p.fixedBindings[name]; ok {
		return &Expr{kind: OP_BINDING, typ: binding.typ, itemType: binding.itemType, name: name, bindingIndex: binding.slot}
	}
	if p.write != nil {
		if ref, ok := p.write.bindings[name]; ok {
			return &Expr{kind: OP_BINDING, typ: entityValueType(ref.Kind), name: name, bindingIndex: ref.Slot}
		}
	}
	return nil
}

func (p *compiler) function(depth int, name token) (*Expr, error) {
	if fn, ok := p.inputs.Functions[strings.ToUpper(name.text)]; ok {
		return p.userCall(depth, name, fn)
	}
	if p.defining != nil && !knownComputation(name.text) && constructors[strings.ToLower(name.text)] == 0 && !strings.EqualFold(name.text, "nullable") {
		return nil, problem(name, "ожидается скалярная функция")
	}
	if fn, ok := fragmentFunctions[strings.ToUpper(name.text)]; ok && !fn.stream {
		return p.fragmentFunction(depth, name, fn)
	}
	switch strings.ToUpper(name.text) {
	case "TYPES":
		return p.typesFunction(depth, name)
	case "DEGREE", "IN_DEGREE", "OUT_DEGREE", "COST", "NODES", "EDGES":
		return p.pathFunction(depth, name)
	}
	if knownComputation(name.text) {
		return p.computation(depth, name)
	}
	if target, ok := constructors[strings.ToLower(name.text)]; ok || strings.EqualFold(name.text, "nullable") {
		return p.constructor(depth, name, target)
	}
	var kind Op
	var from, to ValueType
	switch strings.ToUpper(name.text) {
	case "ENTITIES":
		if err := p.require(tokenOpen, "ожидается ("); err != nil {
			return nil, err
		}
		param := p.current
		ids, err := p.graphIDsParam(p.limits.ReadMaxIDs)
		if err != nil {
			return nil, err
		}
		if err := p.require(tokenClose, "ожидается ) после списка GraphID"); err != nil {
			return nil, err
		}
		return &Expr{kind: OP_SEEK_ENTITIES, typ: TYPE_ENTITIES, name: param.text, ids: ids}, nil
	case "FRAGMENT", "FRAGMENT_BY_ID":
		kind, from, to = OP_SEEK, TYPE_GRAPH_ID, TYPE_FRAGMENT
	case "NODE":
		kind, from, to = OP_SEEK_NODE, TYPE_GRAPH_ID, TYPE_NODE
	case "EDGE":
		kind, from, to = OP_SEEK_EDGE, TYPE_GRAPH_ID, TYPE_EDGE
	case "MEMBERS":
		kind, from, to = OP_MEMBERS, TYPE_FRAGMENT, TYPE_MEMBERS
	case "FRAGMENT_OCCURRENCES":
		kind, from, to = OP_OCCURRENCES, TYPE_FRAGMENT, TYPE_OCCURRENCES
	case "SIZE":
		kind, from, to = OP_SIZE, TYPE_MEMBERS, TYPE_INTEGER
	default:
		return nil, &CompileError{Offset: name.pos, Message: "неизвестная функция", catalog: true}
	}
	arg, err := p.nestedExpression(depth, from == TYPE_GRAPH_ID)
	if err != nil {
		return nil, err
	}
	if err := p.require(tokenClose, "функция принимает ровно один аргумент"); err != nil {
		return nil, err
	}
	if arg.typ != from && !(kind == OP_SIZE && arg.typ == TYPE_OCCURRENCES) {
		return nil, problem(name, "неподходящий тип аргумента функции")
	}
	switch kind {
	case OP_SEEK:
		err = requireIDType(name, arg, graphid.ENTITY_TYPE_FRAGMENT, TYPE_FRAGMENT, "ожидается GraphID фрагмента")
	case OP_SEEK_NODE:
		err = requireIDType(name, arg, graphid.ENTITY_TYPE_NODE, TYPE_NODE, "ожидается GraphID узла")
	case OP_SEEK_EDGE:
		err = requireIDType(name, arg, graphid.ENTITY_TYPE_EDGE, TYPE_EDGE, "ожидается GraphID ребра")
	}
	if err != nil {
		return nil, err
	}
	return &Expr{kind: kind, typ: to, input: arg}, nil
}

func (p *compiler) nestedExpression(depth int, allowIDLiteral bool) (*Expr, error) {
	if depth >= p.limits.ExpressionMaxDepth && p.current.kind == tokenOpen {
		return nil, &CompileError{Offset: p.current.pos, Message: "глубина выражения превышает предел запроса", Limit: true}
	}
	if err := p.require(tokenOpen, "ожидается ("); err != nil {
		return nil, err
	}
	return p.expression(depth+1, allowIDLiteral)
}

func selectField(field token, input *Expr) (*Expr, error) {
	var kind Op
	var typ ValueType
	switch {
	case input.typ == TYPE_PROPERTIES:
		kind, typ = OP_MAP_FIELD, TYPE_ATTRIBUTE_VALUE
	case field.text == graphIDField && (input.typ == TYPE_FRAGMENT || input.typ == TYPE_MEMBER || input.typ == TYPE_NODE || input.typ == TYPE_EDGE || input.typ == TYPE_ENTITY):
		kind, typ = OP_FIELD_ID, TYPE_GRAPH_ID
	case field.kind == tokenWord && field.text == "_properties" && (input.typ == TYPE_NODE || input.typ == TYPE_EDGE || input.typ == TYPE_ENTITY || input.typ == TYPE_MEMBER):
		kind, typ = OP_PROPERTIES, TYPE_PROPERTIES
	case field.kind == tokenWord && validEntityField(field.text, input.typ):
		kind, typ = OP_ENTITY_FIELD, TYPE_GRAPH_ID
	case input.typ == TYPE_NODE || input.typ == TYPE_EDGE || input.typ == TYPE_MEMBER:
		kind, typ = OP_ATTRIBUTE, TYPE_ATTRIBUTE_VALUE
	case field.text == "fragment" && input.typ == TYPE_OCCURRENCE:
		kind, typ = OP_FIELD_FRAGMENT, TYPE_FRAGMENT
	case field.text == "depth" && input.typ == TYPE_OCCURRENCE:
		kind, typ = OP_FIELD_DEPTH, TYPE_INTEGER
	default:
		return nil, problem(field, "неизвестное поле для этого значения")
	}
	return &Expr{kind: kind, typ: typ, input: input, name: field.text}, nil
}

func validEntityField(name string, typ ValueType) bool {
	switch name {
	case "_from", "_to":
		return typ == TYPE_EDGE || typ == TYPE_ENTITY
	case "_fragment":
		return typ == TYPE_NODE || typ == TYPE_EDGE || typ == TYPE_ENTITY
	case "_owner":
		return typ == TYPE_FRAGMENT || typ == TYPE_ENTITY
	default:
		return false
	}
}

func (p *compiler) graphIDsParam(limit int) ([]graphid.GraphID, error) {
	param := p.current
	if err := p.require(tokenParameter, "ожидается параметр со списком GraphID"); err != nil {
		return nil, err
	}
	ids, ok := p.inputs.GraphIDLists[param.text]
	if !ok {
		return nil, problem(param, "ожидается список GraphID")
	}
	if len(ids) > limit {
		return nil, writeLimit(param, "слишком много GraphID в списке")
	}
	for _, id := range ids {
		if !validInput(InputValue{Type: TYPE_GRAPH_ID, GraphID: id}) || id.EntityType == graphid.ENTITY_TYPE_ATTRIBUTE {
			return nil, problem(param, "список требует GraphID узлов, рёбер или фрагментов")
		}
	}
	return append([]graphid.GraphID(nil), ids...), nil
}

func reserved(s string) bool {
	switch strings.ToUpper(s) {
	case "EXPLAIN", "FROM", "AS", "MATCH", "ACYCLIC", "TRAIL", "WALK", "FOR", "IN",
		"WHERE", "FRAGMENT", "SET", "RETURN", "DISTINCT", "COUNT", "SUM", "MIN", "MAX",
		"GROUP", "BY", "ORDER", "ASC", "DESC", "SKIP", "LIMIT", "OR", "AND", "NOT",
		"IS", "NULL", "EXISTS", "TRUE", "FALSE", "DIRECT", "TRANSITIVE", "INCLUDE_SELF":
		return true
	default:
		return false
	}
}

func (p *compiler) word(text string) bool {
	return p.current.kind == tokenWord && strings.EqualFold(p.current.text, text)
}

func (p *compiler) requireWord(text string) error {
	if !p.word(text) {
		return problem(p.current, "ожидается "+text)
	}
	p.advance()
	return nil
}

func (p *compiler) require(kind tokenKind, message string) error {
	if p.current.kind != kind {
		return problem(p.current, message)
	}
	p.advance()
	return nil
}

func (p *compiler) identifier() (string, error) {
	tok := p.current
	if tok.kind != tokenWord || reserved(tok.text) {
		return "", problem(tok, "ожидается идентификатор")
	}
	p.advance()
	return tok.text, nil
}

func (p *compiler) advance() { p.current = p.lexer.next() }

func problem(tok token, message string) error {
	if tok.kind == tokenInvalid {
		message = tok.text
	}
	return &CompileError{Offset: tok.pos, Message: message}
}
