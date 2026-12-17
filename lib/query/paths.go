package query

import (
	"fmt"
	"strings"
)

// Additional options are absent for the original fast outbound WALK and ACYCLIC plans.
type PathOptions struct {
	Start                          PatternFilter
	EdgeType, NodeType             *Constraint
	Mode                           string
	Incoming, Both                 bool
	EdgeProperties, NodeProperties []NodeProperty
	Each                           *Predicate
	Weight                         string
}

func (p *compiler) pathMatch() (Match, error) {
	var opt PathOptions
	match := Match{Path: &opt}
	lookahead := p.lexer
	if lookahead.next().kind == tokenEqual {
		start := p.current
		name, err := p.identifier()
		if err != nil {
			return Match{}, err
		}
		if name == p.binding {
			return Match{}, problem(start, "имя пути совпадает с именем исходной вершины")
		}
		p.matchPath = name
		p.advance()
	}
	mode := p.current
	switch {
	case p.word("WALK"):
		if p.matchPath != "" {
			return Match{}, problem(mode, "WALK возвращает только достижимые узлы")
		}
		match.Reachability = true
		opt.Mode = "WALK"
		p.advance()
	case p.word("ACYCLIC"), p.word("TRAIL"), p.word("CYCLE"):
		match.Acyclic = p.word("ACYCLIC")
		opt.Mode = strings.ToUpper(p.current.text)
		p.advance()
	case p.word("SHORTEST"), p.word("ALL"):
		all := p.word("ALL")
		if all {
			p.advance()
		}
		if err := p.requireWord("SHORTEST"); err != nil {
			return Match{}, err
		}
		opt.Mode = "SHORTEST"
		if all {
			opt.Mode = "ALL SHORTEST"
		}
		if p.word("PATH") || p.word("PATHS") {
			p.advance()
		}
	default:
		return Match{}, problem(mode, "неизвестный режим поиска путей")
	}
	start := p.current
	source, filter, err := p.matchNode()
	opt.Start = filter
	if err != nil {
		return Match{}, err
	}
	if p.binding == "" {
		// In a subsequent MATCH the outer compiler resolves the anchor by
		// name. EACH WHERE is compiled against the same three local slots.
		p.binding, p.bindingType = source, TYPE_NODE
	}
	if source != p.binding {
		return Match{}, problem(start, "шаблон должен начинаться с узла из FROM")
	}
	var edgeFilter PatternFilter
	edge, incoming, err := p.fixedEdge(&edgeFilter, &opt.Both)
	opt.EdgeType, opt.EdgeProperties = edgeFilter.Type, edgeFilter.Properties
	if err != nil {
		return Match{}, err
	}
	opt.Incoming = incoming
	if match.Reachability {
		match.MaxDepth, err = p.walkDepth()
	} else if p.current.kind != tokenBraceOpen && (opt.Mode == "CYCLE" || opt.shortest()) {
		match.MinDepth, match.MaxDepth = 1, p.limits.MatchMaxDepth
	} else {
		match.MinDepth, match.MaxDepth, err = p.pathDepth()
	}
	if err != nil {
		return Match{}, err
	}
	if err := p.require(tokenOpen, "ожидается ( перед целевой вершиной"); err != nil {
		return Match{}, err
	}
	start = p.current
	target, err := p.identifier()
	if err != nil {
		return Match{}, err
	}
	if target == p.matchPath || target == p.binding && opt.Mode != "CYCLE" {
		return Match{}, problem(start, "имя целевого узла уже занято")
	}
	if edge.text != "" && (edge.text == p.binding || edge.text == target || edge.text == p.matchPath) {
		return Match{}, problem(edge, "имя ребра уже занято")
	}
	if opt.NodeType, opt.NodeProperties, err = p.patternFilter(TYPE_NODE); err != nil {
		return Match{}, err
	}
	if err := p.require(tokenClose, "ожидается ) после целевой вершины"); err != nil {
		return Match{}, err
	}
	p.matchTarget = target
	if p.word("EACH") {
		p.advance()
		if !p.word("WHERE") {
			return Match{}, problem(p.current, "после EACH ожидается WHERE")
		}
		// A traversal step exposes the origin, the reached node and the current
		// edge. The partial path never escapes into expressions or subqueries.
		step := *p
		step.matchPath = ""
		step.fixedBindings = make(map[string]patternBinding)
		if edge.text != "" {
			step.fixedBindings[edge.text] = patternBinding{typ: TYPE_EDGE, slot: 2}
		}
		opt.Each, err = step.where(0)
		if err != nil {
			return Match{}, err
		}
		p.lexer, p.current = step.lexer, step.current
	}
	if p.word("WEIGHT") {
		if !opt.shortest() {
			return Match{}, problem(p.current, "WEIGHT BY доступно для SHORTEST")
		}
		p.advance()
		if err := p.requireWord("BY"); err != nil {
			return Match{}, err
		}
		first := p.current
		if first.kind != tokenWord && first.kind != tokenString {
			return Match{}, problem(first, "ожидается имя атрибута веса")
		}
		p.advance()
		if p.current.kind == tokenDot {
			if first.kind != tokenWord || edge.text != first.text {
				return Match{}, problem(first, "ожидается имя ребра обхода")
			}
			p.advance()
			first = p.current
			if first.kind != tokenWord && first.kind != tokenString {
				return Match{}, problem(first, "ожидается имя атрибута веса")
			}
			p.advance()
		}
		if first.text == "" || first.text == graphIDField {
			return Match{}, problem(first, "требуется пользовательский атрибут веса")
		}
		opt.Weight = first.text
	}
	if (match.Reachability || match.Acyclic) && !opt.Incoming && !opt.Both &&
		opt.Start.Type == nil && len(opt.Start.Properties) == 0 && !opt.filtersStep() {
		match.Path = nil
	}
	return match, nil
}

func (o *PathOptions) filtersStep() bool {
	return o.EdgeType != nil || o.NodeType != nil || o.Each != nil || len(o.EdgeProperties)+len(o.NodeProperties) > 0
}

func (o *PathOptions) shortest() bool { return o.Mode == "SHORTEST" || o.Mode == "ALL SHORTEST" }

func (m Match) describePath(logical bool) string {
	o := m.Path
	op := "BoundedDFS"
	switch {
	case logical:
		op = "MatchPaths"
	case o.shortest():
		op = "BoundedDijkstra"
	case m.Reachability:
		op = "BoundedBFS"
	}
	direction := "outgoing"
	if o.Incoming {
		direction = "incoming"
	} else if o.Both {
		direction = "both"
	}
	if o.Weight != "" {
		direction += ",weighted"
	}
	if o.Start.Type != nil || len(o.Start.Properties) > 0 {
		direction += ",filterStart"
	}
	if o.filtersStep() {
		direction += ",filterEach"
	}
	return fmt.Sprintf("%s(%d,%d,%s,%s)", op, m.MinDepth, m.MaxDepth, o.Mode, direction)
}

func (p *compiler) pathFunction(depth int, name token) (*Expr, error) {
	if p.write != nil {
		return nil, problem(name, "функция обхода доступна только в запросе чтения")
	}
	fn := strings.ToUpper(name.text)
	from, to := TYPE_PATH, TYPE_INTEGER
	switch fn {
	case "DEGREE", "IN_DEGREE", "OUT_DEGREE":
		from = TYPE_NODE
	case "NODES", "EDGES":
		to = TYPE_LIST
	}
	arg, err := p.nestedExpression(depth, false)
	if err != nil {
		return nil, err
	}
	if err := p.require(tokenClose, "функция принимает один аргумент"); err != nil {
		return nil, err
	}
	if arg.typ != from {
		return nil, problem(name, "неподходящий тип аргумента функции")
	}
	return &Expr{kind: OP_PATH_FUNC, typ: to, name: fn, input: arg}, nil
}

// PathStage translates a traversal's local bindings to outer pipeline slots.
type PathStage struct {
	Match                Match
	From                 int
	BindTarget, BindPath bool
}

func (p *compiler) pathStage(bind func(string, ValueType) error) (*PathStage, error) {
	start := p.current
	branch := p.branch()
	m, err := branch.pathMatch()
	if err != nil {
		return nil, err
	}
	anchor, ok := p.fixedBindings[branch.binding]
	if !ok || anchor.typ != TYPE_NODE {
		return nil, problem(start, "обход требует связанную вершину")
	}
	stage := &PathStage{Match: m, From: anchor.slot, BindTarget: branch.matchTarget != branch.binding, BindPath: branch.matchPath != ""}
	if stage.BindTarget {
		if err = bind(branch.matchTarget, TYPE_NODE); err != nil {
			return nil, err
		}
	}
	if stage.BindPath {
		if err = bind(branch.matchPath, TYPE_PATH); err != nil {
			return nil, err
		}
	}
	p.current, p.lexer = branch.current, branch.lexer
	return stage, nil
}
