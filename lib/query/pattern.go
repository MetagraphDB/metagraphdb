package query

import (
	"fmt"
	"slices"
)

type NodeProperty struct {
	Name  string
	Value InputValue
}

// PatternFilter combines a named type and optional inline property tests.
type PatternFilter struct {
	Type       *Constraint
	Properties []NodeProperty
}

type PatternStep struct {
	Branch                     PatternFilter
	EdgeType, TargetType       *Constraint
	From, Edge, To             int
	PathStart                  int
	NewEdge, NewTarget         bool
	Incoming                   bool
	Properties, EdgeProperties []NodeProperty
}

type FixedPattern struct {
	Anchor       int
	Start        PatternFilter
	fragmentSeed *FragmentSeed
	steps        []PatternStep
	differences  []IDDifference
	bindings     int
}

type IDDifference struct {
	Left, Right int
	After       int
}

func (p *FixedPattern) Steps() []PatternStep        { return slices.Clone(p.steps) }
func (p *FixedPattern) Differences() []IDDifference { return slices.Clone(p.differences) }
func (p *FixedPattern) BindingCount() int           { return p.bindings }

func (p *FixedPattern) describe(logical bool) string {
	op := "JoinBindings"
	if logical {
		op = "MatchPattern"
	}
	direction := "outgoing"
	for _, step := range p.steps {
		if step.Incoming {
			direction = "directed"
			break
		}
	}
	result := fmt.Sprintf("%s(%d %s steps)", op, len(p.steps), direction)
	var filters []string
	if len(p.Start.Properties) != 0 {
		filters = append(filters, "FilterStartProperty")
	}
	if p.Start.Type != nil {
		filters = append(filters, "FilterStartType("+p.Start.Type.Name+")")
	}
	for _, step := range p.steps {
		if step.Branch.Type != nil || step.TargetType != nil {
			filters = append(filters, "FilterNodeType")
			break
		}
	}
	for _, step := range p.steps {
		if step.EdgeType != nil {
			filters = append(filters, "FilterEdgeType")
			break
		}
	}
	for _, step := range p.steps {
		if len(step.Properties)+len(step.Branch.Properties) != 0 {
			filters = append(filters, "FilterNodeProperty")
			break
		}
	}
	for _, step := range p.steps {
		if len(step.EdgeProperties) != 0 {
			filters = append(filters, "FilterEdgeProperty")
			break
		}
	}
	if len(p.differences) != 0 {
		filters = append(filters, "FilterDistinctNodes")
	}
	for _, filter := range filters {
		if logical {
			result = filter + " <- " + result
		} else {
			result += " with " + filter + " on binding"
		}
	}
	return result
}

type patternBinding struct {
	itemType   ValueType
	typ        ValueType
	slot, step int
}

func (p *compiler) fixedMatch(filter PatternFilter) (Match, error) {
	p.fixedBindings = map[string]patternBinding{p.binding: {typ: TYPE_NODE, step: -1}}
	fixed, target, err := p.fixedPatternFrom(0, 1, filter)
	if err != nil {
		return Match{}, err
	}
	if len(fixed.steps) != 1 || filter.Type != nil || len(filter.Properties) != 0 {
		return Match{Fixed: fixed}, nil
	}
	step := fixed.steps[0]
	if step.NewTarget && !step.Incoming && step.Edge < 0 && step.EdgeType == nil && step.TargetType == nil && len(step.Properties)+len(step.EdgeProperties) == 0 {
		p.matchTarget = target.text
		p.fixedBindings = nil
		return Match{MaxDepth: 1}, nil
	}
	return Match{Fixed: fixed}, nil
}

// fixedPatternFrom adds local slots after all already visible bindings.
func (p *compiler) fixedPatternFrom(from, slots int, start PatternFilter) (*FixedPattern, token, error) {
	fixed := &FixedPattern{bindings: slots, Anchor: from, Start: start}
	if !p.startsStep() && (start.Type != nil || len(start.Properties) > 0) {
		return fixed, token{}, nil
	}
	var branch PatternFilter
	pathStart := 0
	for {
		if len(fixed.steps) == p.limits.MatchMaxDepth {
			return nil, token{}, problem(p.current, "слишком много переходов в MATCH")
		}
		step, target, err := p.fixedStep(fixed, from, pathStart)
		if err != nil {
			return nil, token{}, err
		}
		step.Branch = branch
		branch = PatternFilter{}
		fixed.steps = append(fixed.steps, step)
		switch p.current.kind {
		case tokenArrow, tokenDash, tokenIncomingArrow, tokenLeftArrow:
			from = step.To
		case tokenComma:
			p.advance()
			start := p.current
			name, filter, err := p.matchNode()
			if err != nil {
				return nil, token{}, err
			}
			binding, ok := p.fixedBindings[name]
			if !ok || binding.typ != TYPE_NODE {
				return nil, token{}, problem(start, "следующая ветвь должна начинаться со связанной вершины")
			}
			branch = filter
			from, pathStart = binding.slot, len(fixed.steps)
		default:
			return fixed, target, nil
		}
	}
}

func (p *compiler) fixedStep(fixed *FixedPattern, from, pathStart int) (PatternStep, token, error) {
	step := PatternStep{From: from, Edge: -1, PathStart: pathStart}
	var edgeFilter PatternFilter
	edge, incoming, err := p.fixedEdge(&edgeFilter, nil)
	step.EdgeType, step.EdgeProperties = edgeFilter.Type, edgeFilter.Properties
	step.Incoming = incoming
	if err != nil {
		return PatternStep{}, token{}, err
	}
	if edge.text != "" {
		step.Edge, step.NewEdge, err = p.patternSlot(fixed, edge, TYPE_EDGE)
		if err != nil {
			return PatternStep{}, token{}, err
		}
	}
	if err := p.require(tokenOpen, "ожидается ( перед вершиной"); err != nil {
		return PatternStep{}, token{}, err
	}
	target := p.current
	if _, err := p.identifier(); err != nil {
		return PatternStep{}, token{}, err
	}
	step.To, step.NewTarget, err = p.patternSlot(fixed, target, TYPE_NODE)
	if err != nil {
		return PatternStep{}, token{}, err
	}
	if step.TargetType, step.Properties, err = p.patternFilter(TYPE_NODE); err != nil {
		return PatternStep{}, token{}, err
	}
	return step, target, p.require(tokenClose, "ожидается ) после вершины")
}

func (p *compiler) startsStep() bool {
	switch p.current.kind {
	case tokenArrow, tokenDash, tokenIncomingArrow, tokenLeftArrow:
		return true
	}
	return false
}

func (p *compiler) patternFilter(kind ValueType) (typ *Constraint, properties []NodeProperty, err error) {
	if p.current.kind == tokenColon {
		p.advance()
		if typ, err = p.entityType(kind); err != nil {
			return nil, nil, err
		}
	}
	if p.current.kind == tokenBraceOpen {
		properties, err = p.patternProperties()
	}
	return typ, properties, err
}

func (p *compiler) fixedEdge(filter *PatternFilter, both *bool) (token, bool, error) {
	incoming := p.current.kind == tokenIncomingArrow || p.current.kind == tokenLeftArrow
	if p.current.kind == tokenArrow || p.current.kind == tokenIncomingArrow {
		p.advance()
		return token{}, incoming, nil
	}
	start, end := tokenDash, tokenRightArrow
	if incoming {
		start, end = tokenLeftArrow, tokenDash
	}
	if err := p.require(start, "ожидается направленное ребро"); err != nil {
		return token{}, incoming, err
	}
	if both != nil && !incoming && p.current.kind == tokenDash {
		p.advance()
		*both = true
		return token{}, false, nil
	}
	if err := p.require(tokenBracketOpen, "ожидается [ перед именем ребра"); err != nil {
		return token{}, incoming, err
	}
	var edge token
	if p.current.kind != tokenBracketClose && p.current.kind != tokenBraceOpen && p.current.kind != tokenColon {
		edge = p.current
		if _, err := p.identifier(); err != nil {
			return token{}, incoming, err
		}
	}
	var err error
	if filter.Type, filter.Properties, err = p.patternFilter(TYPE_EDGE); err != nil {
		return token{}, incoming, err
	}
	if err := p.require(tokenBracketClose, "ожидается ] после ребра"); err != nil {
		return token{}, incoming, err
	}
	if both != nil && !incoming && p.current.kind == tokenDash {
		*both = true
		end = tokenDash
	}
	return edge, incoming, p.require(end, "ожидается окончание направленного ребра")
}

func (p *compiler) patternSlot(fixed *FixedPattern, name token, typ ValueType) (int, bool, error) {
	if binding, ok := p.fixedBindings[name.text]; ok {
		if binding.typ != typ {
			return 0, false, problem(name, "имя уже связано с сущностью другого типа")
		}
		return binding.slot, false, nil
	}
	slot := fixed.bindings
	fixed.bindings++
	p.fixedBindings[name.text] = patternBinding{typ: typ, slot: slot, step: len(fixed.steps)}
	return slot, true, nil
}

func (p *compiler) patternProperties() ([]NodeProperty, error) {
	p.advance()
	var props []NodeProperty
	names := make(map[string]bool)
	for {
		start := p.current
		prop, err := p.nodeProperty()
		if err != nil {
			return nil, err
		}
		if names[prop.Name] {
			return nil, problem(start, "повтор имени свойства в шаблоне")
		}
		names[prop.Name] = true
		props = append(props, prop)
		if p.current.kind != tokenComma {
			break
		}
		p.advance()
	}
	return props, p.require(tokenBraceClose, "ожидается } после свойств")
}

func (p *compiler) nodeProperty() (NodeProperty, error) {
	name, err := p.identifier()
	if err != nil {
		return NodeProperty{}, err
	}
	if name == graphIDField {
		return NodeProperty{}, problem(p.current, "фильтр свойства требует пользовательский атрибут")
	}
	if err := p.require(tokenColon, "ожидается : после имени свойства"); err != nil {
		return NodeProperty{}, err
	}
	start := p.current
	expr, err := p.filterValue(0)
	if err != nil {
		return NodeProperty{}, err
	}
	v := expr.scalar
	switch expr.kind {
	case OP_ID_LITERAL, OP_PARAMETER:
		v = InputValue{Type: TYPE_GRAPH_ID, GraphID: expr.id}
	case OP_SCALAR_VALUE:
	default:
		return NodeProperty{}, problem(start, "ожидается постоянное значение свойства")
	}
	return NodeProperty{Name: name, Value: v}, nil
}
