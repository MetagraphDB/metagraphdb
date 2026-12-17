package query

import "metagraph-db/lib/db/graphid"

func (p *Plan) planSourceSeek() {
	var operation Op
	var entity graphid.EntityType
	switch p.source.kind {
	case OP_SCAN_FRAGMENTS:
		operation, entity = OP_SEEK, graphid.ENTITY_TYPE_FRAGMENT
	case OP_SCAN_NODES:
		operation, entity = OP_SEEK_NODE, graphid.ENTITY_TYPE_NODE
	case OP_SCAN_EDGES:
		operation, entity = OP_SEEK_EDGE, graphid.ENTITY_TYPE_EDGE
	default:
		return
	}
	id, residual := sourceEquality(p.beforeMatch, entity)
	if id != nil {
		p.sourceSeek = &Expr{kind: operation, typ: p.source.typ, input: id}
		p.seekFilter = residual
	}
}

func sourceEquality(filter *Predicate, entity graphid.EntityType) (*Expr, *Predicate) {
	if filter == nil {
		return nil, nil
	}
	switch filter.Op {
	case PRED_EQUAL:
		if id := bindingIDEquality(filter, 0); fixedGraphID(id) && id.id.EntityType == entity {
			return id, nil
		}
	case PRED_AND:
		for i, term := range filter.Terms {
			if id, rest := sourceEquality(term, entity); id != nil {
				terms := append([]*Predicate(nil), filter.Terms[:i]...)
				if rest != nil {
					terms = append(terms, rest)
				}
				terms = append(terms, filter.Terms[i+1:]...)
				if len(terms) == 1 {
					return id, terms[0]
				}
				return id, &Predicate{Op: PRED_AND, Terms: terms}
			}
		}
	}
	return nil, filter
}
