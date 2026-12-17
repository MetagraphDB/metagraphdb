package query

import (
	"strings"
	"unicode/utf8"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
)

// Constraint checks a local field or a predicate on a filtered entity set.
// A constraint is compiled without request parameters or user-defined calls.
type Constraint struct {
	Explicit bool
	TypeID   uint64
	Name     string
	Kind     graphid.EntityType
	Filter   *Predicate
	Check    *Predicate
	Property string
	Unique   bool
	NotNull  bool
	Type     ValueType
}

func constraintSource(text string, limits config.QueryLimits, object string) (*compiler, *Constraint, error) {
	limits = limits.Effective()
	if len(text) > limits.TextMaxBytes {
		return nil, nil, writeLimit(token{pos: limits.TextMaxBytes}, "размер текста превышает предел запроса")
	}
	if !utf8.ValidString(text) {
		return nil, nil, problem(token{}, "текст ограничения должен быть в UTF-8")
	}
	p := compiler{lexer: lexer{text: text}, limits: limits}
	p.advance()
	if err := p.words("CREATE", object); err != nil {
		return nil, nil, err
	}
	name, err := p.catalogName(object)
	if err != nil {
		return nil, nil, err
	}
	c := &Constraint{Name: strings.ToUpper(name)}
	if err = p.requireWord("ON"); err != nil {
		return nil, nil, err
	}
	switch {
	case p.word("NODE"):
		c.Kind = graphid.ENTITY_TYPE_NODE
	case p.word("EDGE"):
		c.Kind = graphid.ENTITY_TYPE_EDGE
	default:
		return nil, nil, problem(p.current, "ожидается NODE или EDGE")
	}
	p.advance()
	if object == "TYPE" && p.word("EXPLICIT") {
		p.advance()
		c.Explicit = true
		return &p, c, nil
	}
	if err = p.requireWord("AS"); err != nil {
		return nil, nil, err
	}
	if p.binding, err = p.identifier(); err != nil {
		return nil, nil, err
	}
	p.bindingType = entityValueType(c.Kind)
	start := p.current
	if c.Filter, err = p.where(0); err != nil {
		return nil, nil, err
	}
	if !localConstraint(c.Filter) {
		return nil, nil, problem(start, "WHERE ограничения может читать только свойства текущего объекта")
	}
	return &p, c, nil
}

func (p *compiler) propertyType() (ValueType, error) {
	if p.current.kind != tokenWord {
		return 0, problem(p.current, "ожидается имя типа")
	}
	typ := constructors[strings.ToLower(p.current.text)]
	if typ == 0 {
		return 0, problem(p.current, "неизвестный тип свойства")
	}
	p.advance()
	return typ, nil
}

func (p *compiler) constraintEnd() error {
	if p.current.kind == tokenSemicolon {
		p.advance()
	}
	if p.current.kind != tokenEOF {
		return problem(p.current, "ожидается конец определения")
	}
	return nil
}

// ParseEntityType expands a named schema to its field checks. Unspecified
// properties remain legal and all applicable definitions must hold together.
func ParseEntityType(text string, limits config.QueryLimits) ([]*Constraint, error) {
	p, scope, err := constraintSource(text, limits, "TYPE")
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenOpen, "ожидается ( перед списком полей"); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var rules []*Constraint
	for {
		rule := *scope
		start := p.current
		if len(rules) >= p.limits.ReadMaxIDs {
			return nil, writeLimit(start, "слишком много полей в описании типа")
		}
		if rule.Property, err = p.writeAttributeName(); err != nil {
			return nil, err
		}
		if seen[rule.Property] {
			return nil, problem(start, "повтор имени поля")
		}
		seen[rule.Property] = true
		if rule.Type, err = p.propertyType(); err != nil {
			return nil, err
		}
		if p.word("NOT") {
			if err = p.words("NOT", "NULL"); err != nil {
				return nil, err
			}
			rule.NotNull = true
		}
		rules = append(rules, &rule)
		if p.current.kind != tokenComma {
			break
		}
		p.advance()
	}
	if err = p.require(tokenClose, "ожидается ) после описания полей"); err != nil {
		return nil, err
	}
	if err = p.constraintEnd(); err != nil {
		return nil, err
	}
	return rules, nil
}

func ParseConstraint(text string, limits config.QueryLimits) (*Constraint, error) {
	p, c, err := constraintSource(text, limits, "CONSTRAINT")
	if err != nil {
		return nil, err
	}
	if err = p.requireWord("REQUIRE"); err != nil {
		return nil, err
	}
	look := p.lexer
	if p.word("CHECK") && look.next().kind == tokenOpen {
		p.advance()
		p.advance()
		start := p.current
		if c.Check, err = p.predicateOr(0); err != nil {
			return nil, err
		}
		if !localConstraint(c.Check) {
			return nil, problem(start, "CHECK может читать только свойства текущего объекта")
		}
		if err = p.require(tokenClose, "ожидается ) после CHECK"); err != nil {
			return nil, err
		}
	} else {
		start := p.current
		property, err := p.expression(0, false)
		if err != nil {
			return nil, err
		}
		if property.kind != OP_ATTRIBUTE || property.input.kind != OP_BINDING {
			return nil, problem(start, "ожидается свойство текущего объекта")
		}
		c.Property = property.name
		if p.word("IS") {
			p.advance()
		}
		switch {
		case p.word("NOT"):
			if err = p.words("NOT", "NULL"); err != nil {
				return nil, err
			}
			c.NotNull = true
		case p.word("UNIQUE"):
			c.Unique = true
			p.advance()
		case p.word("TYPE"):
			p.advance()
			if c.Type, err = p.propertyType(); err != nil {
				return nil, err
			}
		default:
			return nil, problem(p.current, "ожидается NOT NULL, UNIQUE или TYPE")
		}
	}
	if err = p.constraintEnd(); err != nil {
		return nil, err
	}
	return c, nil
}

// The executor may validate just the altered records because no expression can
// observe another entity, its adjacency, membership or a cursor's bindings.
func localConstraint(p *Predicate) bool {
	if p == nil {
		return true
	}
	if p.Op == PRED_EXISTS || p.Op == PRED_CONTAINS_PATTERN || !localConstraintExpr(p.Left) || !localConstraintExpr(p.Right) {
		return false
	}
	for _, v := range p.Values {
		if !localConstraintExpr(v) {
			return false
		}
	}
	for _, term := range p.Terms {
		if !localConstraint(term) {
			return false
		}
	}
	return true
}

func localConstraintExpr(x *Expr) bool {
	if x == nil {
		return true
	}
	switch x.kind {
	case OP_SCALAR_VALUE, OP_ID_LITERAL, OP_BINDING, OP_FIELD_ID, OP_ATTRIBUTE, OP_CAST, OP_COMPUTE, OP_COLLECTION:
	default:
		return false
	}
	for _, arg := range x.args {
		if !localConstraintExpr(arg) {
			return false
		}
	}
	for _, cond := range x.conditions {
		if !localConstraint(cond) {
			return false
		}
	}
	return localConstraintExpr(x.input)
}
