package query

import "strings"

// NestingStep traverses membership directly. There is no relationship slot
// between an owner and a member. Only the terminal entity has a required kind.
type NestingStep struct {
	Up       bool
	Min, Max int
	Target   ValueType
}

func (p *compiler) nestingArrow() bool {
	return p.current.kind == tokenDown || p.current.kind == tokenUp
}

func (p *compiler) patternObject() (token, ValueType, PatternFilter, error) {
	kind, close := TYPE_NODE, tokenClose
	if p.current.kind == tokenBracketOpen {
		kind, close = TYPE_EDGE, tokenBracketClose
	} else if p.current.kind != tokenOpen {
		return token{}, 0, PatternFilter{}, problem(p.current, "ожидается (узел) или [ребро]")
	}
	p.advance()
	name := p.current
	var filter PatternFilter
	if _, err := p.identifier(); err != nil {
		return name, kind, filter, err
	}
	var err error
	filter.Type, filter.Properties, err = p.patternFilter(kind)
	if err == nil {
		err = p.require(close, "ожидается закрывающая скобка после имени сущности")
	}
	return name, kind, filter, err
}

func (p *compiler) nestingStep(fixed *FixedPattern, step PatternStep) (PatternStep, token, error) {
	n := &NestingStep{Up: p.current.kind == tokenUp}
	p.advance()
	var err error
	if n.Min, n.Max, err = p.pathDepth(); err != nil {
		return step, token{}, err
	}
	target, kind, filter, err := p.patternObject()
	if err != nil {
		return step, token{}, err
	}
	step.Nesting, n.Target = n, kind
	step.TargetType, step.Properties = filter.Type, filter.Properties
	step.To, step.NewTarget, err = p.patternSlot(fixed, target, kind)
	return step, target, err
}

// A new leading node can only be obtained from a previously bound edge
// in the very first step. Never introduce an implicit Cartesian product.
func (p *compiler) boundPattern(width int) (*FixedPattern, error) {
	name, kind, filter, err := p.patternObject()
	if err != nil {
		return nil, err
	}
	from, exists := p.fixedBindings[name.text]
	if !exists {
		if kind != TYPE_NODE || !p.startsStep() || p.nestingArrow() {
			return nil, problem(name, "ожидается связанная вершина или ребро")
		}
		from = patternBinding{typ: kind, slot: width}
		p.fixedBindings[name.text] = from
		width++
	} else if from.typ != kind {
		return nil, problem(name, "неверный вид связанной сущности")
	}
	pattern, _, err := p.fixedPatternFrom(from, width, filter)
	if err != nil {
		return nil, err
	}
	if !exists {
		first := &pattern.steps[0]
		if first.Edge < 0 || first.NewEdge {
			return nil, problem(name, "для несвязанной начальной вершины требуется связанное ребро")
		}
		pattern.Anchor, first.FromEdge = first.Edge, true
		first.Branch, pattern.Start = filter, PatternFilter{}
	}
	return pattern, nil
}

func (p *compiler) nestingDepth(f *FixedPattern) error {
	if !p.depthClause() || !f.hasNesting() {
		return nil
	}
	lookahead := p.lexer
	lookahead.next()
	if !strings.EqualFold(lookahead.next().text, "AS") {
		return nil
	}
	last := f.steps[len(f.steps)-1]
	if last.Nesting == nil || last.PathStart != 0 {
		return problem(p.current, "WITH DEPTH требует одну ветвь с последним переходом >> или <<")
	}
	if err := p.words("WITH", "DEPTH", "AS"); err != nil {
		return err
	}
	name := p.current
	if _, err := p.identifier(); err != nil {
		return err
	}
	if _, used := p.fixedBindings[name.text]; used {
		return problem(name, "повтор имени привязки")
	}
	p.fixedBindings[name.text] = patternBinding{typ: TYPE_INTEGER, slot: f.bindings, step: len(f.steps) - 1}
	f.bindings++
	f.BindDepth = true
	return nil
}

func (f *FixedPattern) hasNesting() bool {
	for _, step := range f.steps {
		if step.Nesting != nil {
			return true
		}
	}
	return false
}

// ScansMembers identifies downward MATCH expansions which can consume a full
// membership list. It is a scheduling hint only, never a cardinality promise.
func (p *Plan) ScansMembers() bool {
	if p == nil || p.explain || p.write != nil {
		return false
	}
	for _, op := range p.sets {
		if op.Right.ScansMembers() {
			return true
		}
	}
	if p.WithInput().ScansMembers() {
		return true
	}
	// A small streaming window normally stops before processing a wide layer.
	// Sorting and aggregation still require the whole input.
	short := p.hasLimit && p.limit <= 32 && p.offset <= 32-p.limit && !p.HasOrder() && !p.aggregate
	if !short && p.match.Fixed.scansMembers() {
		return true
	}
	for _, stage := range p.stages {
		if stage.Call.ScansMembers() || (!short && stage.Pattern.scansMembers()) {
			return true
		}
	}
	return false
}

func (p *FixedPattern) scansMembers() bool {
	if p == nil {
		return false
	}
	for _, step := range p.steps {
		if n := step.Nesting; n != nil && !n.Up && n.Max > 0 && (step.NewTarget || n.Max > 1) {
			return true
		}
	}
	return false
}
