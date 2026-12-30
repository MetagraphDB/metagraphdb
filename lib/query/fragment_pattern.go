package query

import "fmt"

// FragmentSeed describes the first node of a fragment-local fixed pattern.
// OuterStarts includes branch roots captured from the enclosing row. Targets
// and edge bindings are checked by the scoped expansion itself.
type FragmentSeed struct {
	Slot        int
	Bound       bool
	OuterStarts []int
	Properties  []NodeProperty
	Exists      bool
}

func (p *FixedPattern) FragmentSeed() *FragmentSeed { return p.fragmentSeed }

func (p *compiler) scopedPattern(depth int) (*Predicate, error) {
	fragment, err := p.fragmentScopeAt(depth)
	if err != nil {
		return nil, err
	}
	if err := p.requireWord("MATCH"); err != nil {
		return nil, err
	}
	pred, err := p.compileFragmentPattern(fragment, depth, true)
	if err != nil {
		return nil, err
	}
	return pred, p.require(tokenBraceClose, "ожидается } после EXISTS")
}

func (p *compiler) fragmentPatternPredicate(fragment *Expr, depth int) (*Predicate, error) {
	if fragment.typ != TYPE_FRAGMENT {
		return nil, problem(p.current, "CONTAINS PATTERN требует фрагмент")
	}
	p.advance()
	if err := p.require(tokenBraceOpen, "ожидается { после PATTERN"); err != nil {
		return nil, err
	}
	if p.word("MATCH") {
		p.advance()
	}
	return p.compileFragmentPattern(fragment, depth, false)
}

// Both surface forms are a semijoin over a fragment's nodes. Only the local
// compiler receives extra bindings, just as in EXISTS { MATCH ... }.
func (p *compiler) compileFragmentPattern(fragment *Expr, depth int, exists bool) (*Predicate, error) {
	if p.having != nil || p.defining != nil {
		return nil, problem(p.current, "шаблон фрагмента недоступен в HAVING и в скалярной функции")
	}
	if depth > p.limits.ExpressionMaxDepth {
		return nil, writeLimit(p.current, "глубина условия превышает предел запроса")
	}
	inner := *p
	inner.fixedBindings = p.visibleBindings()
	slots := 0
	for _, binding := range inner.fixedBindings {
		slots = max(slots, binding.slot+1)
	}
	// Depth is a derived field, not a slot. Reserve its name so that the
	// first or a later vertex cannot accidentally shadow it.
	if inner.depthName != "" {
		inner.fixedBindings[inner.depthName] = patternBinding{typ: TYPE_INTEGER}
	}
	if err := inner.require(tokenOpen, "ожидается ( перед начальной вершиной"); err != nil {
		return nil, err
	}
	start := inner.current
	if _, err := inner.identifier(); err != nil {
		return nil, err
	}
	pattern := &FixedPattern{bindings: slots}
	slot, fresh, err := inner.patternSlot(pattern, start, TYPE_NODE)
	if err != nil {
		return nil, err
	}
	seed := &FragmentSeed{Slot: slot, Bound: !fresh, Exists: exists}
	if pattern.Start.Type, seed.Properties, err = inner.patternFilter(TYPE_NODE); err != nil {
		return nil, err
	}
	pattern.Anchor = slot
	if err = inner.require(tokenClose, "ожидается ) после начальной вершины"); err != nil {
		return nil, err
	}
	if inner.current.kind != tokenBraceClose && !inner.word("WHERE") {
		pattern, _, err = inner.fixedPatternFrom(inner.fixedBindings[start.text], pattern.bindings, pattern.Start)
		if err != nil {
			return nil, err
		}
		if pattern.hasNesting() {
			return nil, problem(inner.current, "вложенность недоступна в области фрагмента")
		}
		for _, step := range pattern.steps {
			if step.From < slots && step.From != slot {
				seed.OuterStarts = append(seed.OuterStarts, step.From)
			}
		}
	}
	pattern.fragmentSeed = seed
	condition, err := inner.where(depth)
	if err != nil {
		return nil, err
	}
	if err = inner.require(tokenBraceClose, "ожидается } после шаблона фрагмента"); err != nil {
		return nil, err
	}
	p.current, p.lexer = inner.current, inner.lexer
	p.viewDepth = max(p.viewDepth, inner.viewDepth)
	return &Predicate{Op: PRED_CONTAINS_PATTERN, Left: fragment, Pattern: pattern, Condition: condition}, nil
}

func (p *Predicate) describeFragmentPattern(logical bool) string {
	name := "ContainsPattern"
	if !logical {
		name = "FragmentSemiJoin"
	}
	if depth := p.Left.fragmentDepth; depth != 0 {
		name += "Transitively"
		if depth > 0 {
			name += fmt.Sprintf("[maxDepth=%d]", depth)
		}
	}
	pattern := p.Pattern.describe(logical)
	if len(p.Pattern.fragmentSeed.Properties) > 0 {
		pattern += " <- FilterStartProperty"
	}
	if p.Condition != nil {
		pattern = "Filter(" + p.Condition.describe(logical) + ") <- " + pattern
	}
	return name + "(" + p.Left.describe(logical) + ", " + pattern + ")"
}
