package query

import "metagraph-db/lib/db/graphid"

func (p *compiler) writeObjectStart() bool {
	return p.current.kind == tokenOpen || p.current.kind == tokenBracketOpen
}

func (p *compiler) writeObject() (EntityRef, error) {
	kind, close := graphid.ENTITY_TYPE_NODE, tokenClose
	if p.current.kind == tokenBracketOpen {
		kind, close = graphid.ENTITY_TYPE_EDGE, tokenBracketClose
	} else if p.current.kind != tokenOpen {
		return EntityRef{}, problem(p.current, "ожидается (узел) или [ребро]")
	}
	p.advance()
	name := p.current
	if _, err := p.identifier(); err != nil {
		return EntityRef{}, err
	}
	ref, ok := p.write.bindings[name.text]
	if !ok || ref.Kind != kind {
		return EntityRef{}, problem(name, "ожидается связанное имя нужного вида")
	}
	return ref, p.require(close, "ожидается закрывающая скобка после имени")
}

func (p *compiler) writePair(step WriteStep, move bool) error {
	left, err := p.writeObject()
	if err != nil {
		return err
	}
	if !p.nestingArrow() {
		return problem(p.current, "ожидается >> или <<")
	}
	up := p.current.kind == tokenUp
	p.advance()
	if p.current.kind == tokenBraceOpen {
		return problem(p.current, "изменение включения требует прямого перехода без диапазона")
	}
	right, err := p.writeObject()
	if err != nil {
		return err
	}
	if up {
		left, right = right, left
	}
	step.ByOwner, step.Other, step.Target = true, left, right
	if move {
		if err := p.requireWord("TO"); err != nil {
			return err
		}
		dest, err := p.writeObject()
		if err != nil {
			return err
		}
		if err := p.appendWriteStep(step); err != nil {
			return err
		}
		step.Op, step.Other, step.End = WRITE_ADD_MEMBERSHIP, dest, left
	}
	return p.appendWriteStep(step)
}
