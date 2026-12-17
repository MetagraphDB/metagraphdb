package query

import (
	"slices"
	"strings"
)

// Stage consumes one row at a time. MATCH and CALL append bindings, WITH
// replaces the visible row. Its filter runs before optional null extension.
type Stage struct {
	InputWidth int
	Path       *PathStage
	Pattern    *FixedPattern
	Stream     *Expr
	Project    []Column
	Unwind     *Expr
	Call       *Plan
	Filter     *Predicate
	Optional   bool
	Width      int
	Depth      bool
}
type SetOperation struct {
	Name  string
	Right *Plan
}

func (p *Plan) Stages() []Stage      { return slices.Clone(p.stages) }
func (p *Plan) HasStages() bool      { return len(p.stages) > 0 }
func (p *Plan) Sets() []SetOperation { return slices.Clone(p.sets) }

func (p *compiler) branch() *compiler {
	return &compiler{outer: p.outer, lexer: p.lexer, current: p.current, params: p.params, textIDs: p.textIDs, inputs: p.inputs, limits: p.limits, nesting: p.nesting}
}

func (p *compiler) readPlan(plan *Plan) (*Plan, error) {
	if _, err := p.readBranch(plan); err != nil {
		return nil, err
	}
	for p.word("UNION") || p.word("INTERSECT") || p.word("EXCEPT") {
		op := p.current
		if len(plan.sets) >= p.limits.ExpressionMaxDepth {
			return nil, writeLimit(op, "слишком много операций над выборками")
		}
		p.advance()
		name := strings.ToUpper(op.text)
		if name == "UNION" && p.word("ALL") {
			p.advance()
			name = "UNION ALL"
		}
		q := p.branch()
		right, err := q.readBranch(&Plan{})
		if err != nil {
			return nil, err
		}
		if len(right.columns) != len(plan.columns) {
			return nil, problem(op, "разное число столбцов в выборках")
		}
		for i, c := range right.columns {
			l, r := plan.columns[i].Expr.typ, c.Expr.typ
			if l != r && l != TYPE_ATTRIBUTE_VALUE && r != TYPE_ATTRIBUTE_VALUE && l != TYPE_NULL && r != TYPE_NULL {
				return nil, problem(op, "несовместимые типы столбцов в выборках")
			}
		}
		plan.sets = append(plan.sets, SetOperation{Name: name, Right: right})
		p.viewDepth = max(p.viewDepth, q.viewDepth)
		p.current, p.lexer = q.current, q.lexer
	}
	return plan, nil
}

func (p *compiler) stageStart() bool {
	return p.word("MATCH") || p.word("OPTIONAL") || p.word("WITH") || p.word("UNWIND") || p.word("CALL")
}
func (p *compiler) stages(plan *Plan) error {
	if !p.stageStart() {
		return nil
	}
	visible := p.visibleBindings()
	width := 1
	for _, v := range visible {
		width = max(width, v.slot+1)
	}
	if p.depthName != "" {
		visible[p.depthName] = patternBinding{typ: TYPE_INTEGER, slot: width}
		width++
		plan.bindDepth = true
	}
	p.fixedBindings = visible
	// All prior names now live in a common slot table, including the first
	// fragment binding, which can be the anchor of a later graph pattern.
	p.binding, p.fragmentName, p.depthName, p.matchTarget, p.matchPath = "", "", "", "", ""
	for count := 0; p.stageStart(); count++ {
		start := p.current
		if count >= p.limits.MatchMaxDepth {
			return writeLimit(start, "слишком много этапов запроса")
		}
		st := Stage{InputWidth: width}
		var err error
		bind := func(name string, typ ValueType) error {
			if _, ok := p.fixedBindings[name]; ok {
				return problem(start, "повтор имени привязки")
			}
			p.fixedBindings[name] = patternBinding{typ: typ, slot: width, step: -1}
			width++
			return nil
		}
		switch {
		case p.word("WITH"):
			p.advance()
			// Materialize only blocking projections. A plain WITH can stream,
			// preserving lazy LIMIT and lightweight entity bindings.
			prefix := *plan
			if err = p.readProjection(&prefix); err != nil {
				return err
			}
			if err = p.readOrderAndPage(&prefix); err != nil {
				return err
			}
			p.fixedBindings = make(map[string]patternBinding)
			width = 0
			for _, col := range prefix.columns {
				if strings.Contains(col.Name, ".") {
					return problem(start, "для поля WITH требуется имя AS")
				}
				if err = bind(col.Name, col.Expr.typ); err != nil {
					return err
				}
				p.bindCollectedType(col)
			}
			if prefix.aggregate || prefix.distinct || prefix.HasOrder() || prefix.hasLimit || prefix.hasOffset {
				prefix.planSourceSeek()
				*plan = Plan{profile: prefix.profile, explain: prefix.explain, source: &Expr{kind: OP_WITH_SOURCE, withInput: &prefix}}
				plan.beforeMatch, err = p.where(0)
				if err != nil {
					return err
				}
				continue
			}
			st.Project = prefix.columns
		case p.word("UNWIND"):
			p.advance()
			st.Unwind, err = p.expression(0, false)
			if err != nil {
				return err
			}
			if st.Unwind.typ != TYPE_LIST {
				return problem(start, "UNWIND требует список")
			}
			if err = p.requireWord("AS"); err != nil {
				return err
			}
			name, err := p.identifier()
			if err != nil {
				return err
			}
			typ := p.listItemType(st.Unwind)
			if err = bind(name, typ); err != nil {
				return err
			}
		case p.word("CALL"):
			p.advance()
			if err = p.require(tokenBraceOpen, "ожидается { после CALL"); err != nil {
				return err
			}
			st.Call, err = p.subplan(1, tokenBraceClose)
			if err != nil {
				return err
			}
			for _, col := range st.Call.columns {
				if strings.Contains(col.Name, ".") {
					return problem(start, "для поля подзапроса требуется имя AS")
				}
				if err = bind(col.Name, col.Expr.typ); err != nil {
					return err
				}
				p.bindCollectedType(col)
			}
		default:
			if p.word("OPTIONAL") {
				p.advance()
				st.Optional = true
			}
			if err = p.requireWord("MATCH"); err != nil {
				return err
			}
			if p.word("MEMBER") || p.word("OCCURRENCE") || p.word("FRAGMENT") {
				var name string
				st.Stream, name, err = p.fragmentPattern(0)
				if err != nil {
					return err
				}
				if err = bind(name, fragmentBindingType(st.Stream.kind)); err != nil {
					return err
				}
				if p.depthClause() {
					switch st.Stream.kind {
					case OP_OCCURRENCES, OP_CONTAINING_DIRECT, OP_CONTAINING_TRANSITIVE:
					default:
						return problem(start, "глубина недоступна")
					}
					if err = p.words("WITH", "DEPTH", "AS"); err != nil {
						return err
					}
					name, err = p.identifier()
					if err != nil {
						return err
					}
					if err = bind(name, TYPE_INTEGER); err != nil {
						return err
					}
					st.Depth = true
				}
			} else if p.current.kind == tokenWord {
				st.Path, err = p.pathStage(bind)
				if err != nil {
					return err
				}
			} else {
				name, filter, err := p.matchNode()
				if err != nil {
					return err
				}
				from, ok := p.fixedBindings[name]
				if !ok || from.typ != TYPE_NODE {
					return problem(start, "ожидается связанная вершина")
				}
				st.Pattern, _, err = p.fixedPatternFrom(from.slot, width, filter)
				if err != nil {
					return err
				}
				width = st.Pattern.BindingCount()
			}
		}
		st.Width = width
		st.Filter, err = p.where(0)
		if err != nil {
			return err
		}
		plan.stages = append(plan.stages, st)
	}
	return nil
}
func (p *compiler) depthClause() bool {
	next := p.lexer
	return p.word("WITH") && strings.EqualFold(next.next().text, "DEPTH")
}
func (p *Plan) BindDepth() bool { return p.bindDepth }
func (s Stage) describe(logical bool) string {
	var op string
	switch {
	case s.Path != nil:
		op = s.Path.Match.describe(logical)
	case s.Pattern != nil:
		op = s.Pattern.describe(logical)
	case s.Stream != nil:
		op = s.Stream.describe(logical)
	case s.Call != nil:
		op = "Call(" + s.Call.describe(logical, false) + ")"
	case s.Unwind != nil:
		op = "Unwind"
	default:
		op = "With"
	}
	if s.Filter != nil {
		op = "Filter(" + s.Filter.describe(logical) + ") <- " + op
	}
	if s.Optional {
		op = "Optional(" + op + ")"
	}
	return op
}

func (e *Expr) ViewPlan() *Plan { return e.withInput }
func (p *Plan) WithInput() *Plan {
	if p.source == nil || p.source.kind != OP_WITH_SOURCE {
		return nil
	}
	return p.source.withInput
}

func (p *compiler) bindCollectedType(col Column) {
	binding := p.fixedBindings[col.Name]
	switch {
	case col.Expr.kind == OP_COLLECT:
		binding.itemType = col.Expr.input.typ
	case col.Expr.typ == TYPE_LIST:
		binding.itemType = p.listItemType(col.Expr)
	default:
		return
	}
	p.fixedBindings[col.Name] = binding
}
