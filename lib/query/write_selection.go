package query

import (
	"strings"

	"metagraph-db/lib/db/graphid"
)

// A selection binds only its mutation target outside MATCH. This keeps the
// value of an assignment independent of which parallel edge matched first.
type WriteSelection struct {
	Seed         *EntityRef
	Source, Kind graphid.EntityType
	Pattern      *FixedPattern
	Filter       *Predicate
	Target       int
	Delete       bool
}

func (s *WriteSelection) describe(logical bool) string {
	scan := map[graphid.EntityType]string{graphid.ENTITY_TYPE_NODE: "ScanNodes", graphid.ENTITY_TYPE_EDGE: "ScanEdges", graphid.ENTITY_TYPE_FRAGMENT: "ScanFragments"}
	parts := []string{scan[s.Source]}
	if s.Seed != nil {
		parts[0] = "BoundEntity"
	}
	if s.Pattern != nil {
		parts = append(parts, s.Pattern.describe(logical))
	}
	if s.Filter != nil {
		parts = append(parts, "Filter")
	}
	parts = append(parts, "DistinctTargets")
	return strings.Join(parts, " -> ")
}

func (p *WritePlan) StepLimit() int { return p.stepLimit }
func (p *WritePlan) RowLimit() int  { return p.rowLimit }

// A nested MATCH can use a prior alias as its anchor. Ordinary selections
// retain their independent scan scope.
// The predicate and pattern use the same slot numbering as a read query.
// A nil mutation selects fragment members instead of changing the targets.
func (p *compiler) selectWriteTargets(mutation *WriteStep) (*WriteSelection, token, error) {
	inner := p.branch()
	sel := &WriteSelection{Source: graphid.ENTITY_TYPE_NODE}
	var filter PatternFilter
	var err error
	object := inner.writeObjectStart()
	if object {
		name, kind, f, parseErr := inner.patternObject()
		if parseErr != nil {
			return nil, token{}, parseErr
		}
		inner.binding, filter = name.text, f
		if kind == TYPE_EDGE {
			sel.Source = graphid.ENTITY_TYPE_EDGE
		}
	} else {
		switch {
		case inner.word("NODE"):
		case inner.word("EDGE"):
			sel.Source = graphid.ENTITY_TYPE_EDGE
		case inner.word("FRAGMENT"):
			sel.Source = graphid.ENTITY_TYPE_FRAGMENT
		default:
			return nil, token{}, problem(inner.current, "ожидается (узел), NODE, EDGE или FRAGMENT")
		}
		inner.advance()
		if err = inner.requireWord("AS"); err == nil {
			inner.binding, err = inner.identifier()
		}
	}
	if err != nil {
		return nil, token{}, err
	}
	inner.bindingType = entityValueType(sel.Source)
	inner.fixedBindings = map[string]patternBinding{inner.binding: {typ: inner.bindingType, step: -1}}
	if (sel.Source == graphid.ENTITY_TYPE_NODE || object) && (inner.startsStep() || filter.Type != nil || len(filter.Properties) != 0) {
		sel.Pattern, _, err = inner.fixedPatternFrom(inner.fixedBindings[inner.binding], 1, filter)
		if err != nil {
			return nil, token{}, err
		}
	}
	if sel.Pattern != nil && sel.Pattern.hasNesting() {
		if seed, ok := p.write.bindings[inner.binding]; ok {
			if seed.Kind != sel.Source {
				return nil, token{}, problem(p.current, "неверный вид начальной сущности WRITE")
			}
			sel.Seed = &seed
		}
	}
	sel.Filter, err = inner.where(0)
	if err != nil {
		return nil, token{}, err
	}
	switch {
	case mutation == nil:
		err = inner.requireWord("RETURN")
	case inner.word("ADD"), inner.word("REMOVE"):
		add := inner.word("ADD")
		mutation.Offset = inner.current.pos
		inner.advance()
		if err = inner.ifExists(mutation, add); err != nil {
			return nil, token{}, err
		}
		if add {
			err = inner.typeMutationHeader(mutation, WRITE_ADD_TYPE, "TO")
		} else {
			err = inner.typeMutationHeader(mutation, WRITE_REMOVE_TYPE, "FROM")
		}
	case inner.word("DELETE"):
		sel.Delete = true
		inner.advance()
	default:
		err = inner.requireWord("UPDATE")
	}
	if err != nil {
		return nil, token{}, err
	}
	name := inner.current
	if _, err := inner.identifier(); err != nil {
		return nil, token{}, err
	}
	ref, ok := inner.fixedBindings[name.text]
	if !ok {
		return nil, token{}, problem(name, "цель должна быть связана в MATCH")
	}
	sel.Target = ref.slot
	switch ref.typ {
	case TYPE_NODE:
		sel.Kind = graphid.ENTITY_TYPE_NODE
	case TYPE_EDGE:
		sel.Kind = graphid.ENTITY_TYPE_EDGE
	case TYPE_FRAGMENT:
		sel.Kind = graphid.ENTITY_TYPE_FRAGMENT
	default:
		return nil, token{}, problem(name, "неподдерживаемая цель записи")
	}
	p.current, p.lexer = inner.current, inner.lexer
	return sel, name, nil
}

func (p *compiler) writeMatch(step WriteStep) error {
	var mutation WriteStep
	selection, name, err := p.selectWriteTargets(&mutation)
	if err != nil {
		return err
	}
	if mutation.EntityType != nil && mutation.EntityType.Kind != selection.Kind {
		return problem(name, "тип объявлен для другого вида сущности")
	}
	if !selection.Delete && selection.Kind == graphid.ENTITY_TYPE_FRAGMENT {
		return problem(name, "фрагменты не имеют атрибутов")
	}
	step.Op = WRITE_MATCH
	step.Selection = selection
	step.OutSlot, err = p.bindWriteSlot(name, selection.Kind)
	if err != nil {
		return err
	}
	if err := p.appendWriteStep(step); err != nil {
		return err
	}
	p.write.matched = true
	target := p.write.bindings[name.text]
	if mutation.EntityType != nil {
		mutation.Target = target
		return p.appendWriteStep(mutation)
	}
	if !selection.Delete {
		return p.writeSet(target, false)
	}
	cascade := p.word("CASCADE")
	if cascade {
		p.advance()
	}
	return p.appendWriteStep(WriteStep{Op: WRITE_DELETE, Target: target, Cascade: cascade, Offset: name.pos})
}

func (p *compiler) ifExists(step *WriteStep, negated bool) error {
	next := p.lexer
	// IF remains a valid entity alias in existing commands.
	word := next.next()
	if !p.word("IF") || word.kind != tokenWord || !(strings.EqualFold(word.text, "EXISTS") || strings.EqualFold(word.text, "NOT")) {
		return nil
	}
	p.advance()
	if negated {
		if err := p.requireWord("NOT"); err != nil {
			return err
		}
	}
	step.Conditional = true
	return p.requireWord("EXISTS")
}

func (p *compiler) writeMove(step WriteStep) error {
	step.Op = WRITE_REMOVE_MEMBERSHIP
	if p.writeObjectStart() {
		return p.writePair(step, true)
	}
	var err error
	step.Target, step.Other, err = p.writeMembership("FROM")
	if err != nil {
		return err
	}
	if err = p.appendWriteStep(step); err != nil {
		return err
	}
	step.Op = WRITE_ADD_MEMBERSHIP
	_, step.Other, err = p.membershipAfterTarget(step.Target, "TO")
	if err != nil {
		return err
	}
	return p.appendWriteStep(step)
}

func (p *compiler) writeEndpoints() (from, to EntityRef, err error) {
	if err = p.requireWord("FROM"); err != nil {
		return
	}
	if from, err = p.writeRefOf(graphid.ENTITY_TYPE_NODE); err != nil {
		return
	}
	if err = p.requireWord("TO"); err != nil {
		return
	}
	to, err = p.writeRefOf(graphid.ENTITY_TYPE_NODE)
	return
}

func (p *compiler) writeRewire(step WriteStep) error {
	step.Op = WRITE_REWIRE
	var err error
	if step.Target, err = p.writeRefOf(graphid.ENTITY_TYPE_EDGE); err != nil {
		return err
	}
	if step.Other, step.End, err = p.writeEndpoints(); err != nil {
		return err
	}
	return p.appendWriteStep(step)
}

func (p *compiler) writeCopy(step WriteStep) error {
	step.Op = WRITE_COPY
	var err error
	if step.Target, err = p.writeReference(); err != nil {
		return err
	}
	if step.Target.Kind == graphid.ENTITY_TYPE_FRAGMENT {
		if err = p.requireWord("FOR"); err != nil {
			return err
		}
		if step.Other, err = p.writeMetaEntity(); err != nil {
			return err
		}
	}
	return p.writeOutput(&step, step.Target.Kind)
}

func (p *compiler) writeMerge(step WriteStep) error {
	var err error
	kind := graphid.ENTITY_TYPE_NODE
	switch {
	case p.word("NODE"):
		step.Op = WRITE_MERGE_NODE
		p.advance()
	case p.word("EDGE"):
		step.Op = WRITE_MERGE_EDGE
		kind = graphid.ENTITY_TYPE_EDGE
		p.advance()
		if step.Target, step.Other, err = p.writeEndpoints(); err != nil {
			return err
		}
	default:
		return problem(p.current, "ожидается NODE или EDGE")
	}
	if err = p.requireWord("KEY"); err != nil {
		return err
	}
	if step.Attribute, err = p.writeAttributeName(); err != nil {
		return err
	}
	if err = p.require(tokenEqual, "ожидается ="); err != nil {
		return err
	}
	start := p.current
	if step.Value, err = p.writeOperand(0); err != nil {
		return err
	}
	if step.Value.Value.Type == TYPE_NULL {
		return problem(start, "ключ MERGE не может быть NULL")
	}
	first := len(p.write.plan.steps)
	if err = p.writeOutput(&step, kind); err != nil {
		return err
	}
	for _, assignment := range p.write.plan.steps[first+1:] {
		if assignment.Attribute == step.Attribute {
			return problem(token{pos: assignment.Offset}, "нельзя менять ключ MERGE в SET")
		}
	}
	return nil
}

func (p *compiler) writeMap(target EntityRef, conditional bool) error {
	start := p.current
	var m *Expr
	var err error
	if start.kind == tokenParameter {
		m, err = p.listParam(start)
	} else {
		m, err = p.collection(0)
	}
	if err != nil {
		return err
	}
	if m.typ != TYPE_PROPERTIES || len(m.keys) == 0 {
		return problem(start, "ожидается непустой словарь свойств")
	}
	for i, name := range m.keys {
		arg := m.args[i]
		if name == graphIDField || (!arg.typ.IsScalar() && arg.typ != TYPE_ATTRIBUTE_VALUE) {
			return problem(start, "в SET допустимы только скалярные пользовательские свойства")
		}
		step := WriteStep{Op: WRITE_SET_ATTRIBUTE, Target: target, Conditional: conditional, Attribute: name, Offset: start.pos, Value: InputOperand{Expression: arg}}
		if err := p.appendWriteStep(step); err != nil {
			return err
		}
	}
	return nil
}
