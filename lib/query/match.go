package query

import "strconv"

func (p *compiler) fragmentScope() (*Expr, error) {
	return p.fragmentScopeAt(0)
}

func (p *compiler) fragmentScopeAt(depth int) (*Expr, error) {
	p.advance()
	keyword := p.current
	if err := p.requireWord("FRAGMENT"); err != nil {
		return nil, err
	}
	start := p.current
	var fragment *Expr
	var err error
	if start.kind == tokenOpen {
		fragment, err = p.function(depth, keyword)
	} else {
		fragment, err = p.expression(depth, false)
	}
	if err != nil {
		return nil, err
	}
	if fragment.typ != TYPE_FRAGMENT {
		return nil, problem(start, "IN FRAGMENT требует выражение типа фрагмент")
	}
	if p.word("TRANSITIVELY") {
		p.advance()
		fragment.fragmentDepth, err = p.fragmentDepthLimit()
		if err != nil {
			return nil, err
		}
		if fragment.fragmentDepth == 0 {
			fragment.fragmentDepth = -1
		}
	}
	return fragment, p.require(tokenBraceOpen, "ожидается { перед MATCH")
}

func (p *compiler) match() (Match, error) {
	if p.bindingType != TYPE_NODE {
		return Match{}, problem(p.current, "MATCH требует узел во FROM")
	}
	if p.current.kind == tokenWord {
		return p.pathMatch()
	}
	start := p.current
	binding, filter, err := p.matchNode()
	if err != nil {
		return Match{}, err
	}
	if binding != p.binding {
		return Match{}, problem(start, "шаблон должен начинаться с узла из FROM")
	}
	return p.fixedMatch(filter)
}

// A leading typed pattern scans the same nodes as FROM NODE AS n MATCH
// (n:T). Resolve its anchor before declaring any other pattern variables.
func (p *compiler) typedMatchSource(plan *Plan) error {
	start := p.current
	p.advance()
	name, filter, err := p.matchNode()
	if err != nil {
		return err
	}
	if filter.Type == nil {
		return problem(start, "MATCH без FROM требует начальную вершину с типом")
	}
	plan.source = &Expr{kind: OP_SCAN_NODES, typ: TYPE_NODE}
	p.binding, p.bindingType = name, TYPE_NODE
	plan.match, err = p.fixedMatch(filter)
	plan.hasMatch = true
	return err
}

func (p *compiler) matchNode() (string, PatternFilter, error) {
	if err := p.require(tokenOpen, "ожидается ( перед именем узла"); err != nil {
		return "", PatternFilter{}, err
	}
	name, err := p.identifier()
	if err != nil {
		return "", PatternFilter{}, err
	}
	var filter PatternFilter
	if filter.Type, filter.Properties, err = p.patternFilter(TYPE_NODE); err != nil {
		return "", PatternFilter{}, err
	}
	return name, filter, p.require(tokenClose, "ожидается ) после имени узла")
}

func (p *compiler) walkDepth() (int, error) {
	if err := p.require(tokenBraceOpen, "WALK требует диапазон {0,d}"); err != nil {
		return 0, err
	}
	if p.current.kind != tokenInteger || p.current.text != "0" {
		return 0, problem(p.current, "нижняя граница WALK должна быть равна 0")
	}
	p.advance()
	if err := p.require(tokenComma, "ожидается запятая после нижней границы WALK"); err != nil {
		return 0, err
	}
	top, err := p.readDepth()
	if err != nil {
		return 0, err
	}
	return top, p.require(tokenBraceClose, "ожидается } после верхней границы WALK")
}

func (p *compiler) pathDepth() (int, int, error) {
	if p.current.kind != tokenBraceOpen {
		return 1, 1, nil
	}
	p.advance()
	minimum, err := p.readDepth()
	if err != nil {
		return 0, 0, err
	}
	maximum := minimum
	if p.current.kind == tokenComma {
		p.advance()
		upper := p.current
		maximum, err = p.readDepth()
		if err != nil {
			return 0, 0, err
		}
		if maximum < minimum {
			return 0, 0, problem(upper, "верхняя граница пути меньше нижней")
		}
	}
	return minimum, maximum, p.require(tokenBraceClose, "ожидается } после границ пути")
}

func (p *compiler) readDepth() (int, error) {
	depth := p.current
	value, err := strconv.Atoi(depth.text)
	if depth.kind != tokenInteger || err != nil || value > p.limits.MatchMaxDepth || strconv.Itoa(value) != depth.text {
		return 0, problem(depth, "граница должна быть целым числом от 0 до 64")
	}
	p.advance()
	return value, nil
}

func projectsTarget(col Column) bool {
	expr := col.Expr
	if expr.kind == OP_FIELD_ID {
		expr = expr.input
	}
	return expr.kind == OP_BINDING && expr.typ == TYPE_NODE && expr.bindingIndex == 1
}
