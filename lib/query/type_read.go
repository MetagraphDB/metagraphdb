package query

import (
	"slices"
	"strings"
)

// PrepareEntityTypes shares a deterministic order for every TYPES() call,
// including those in stored views. Call after populating EntityTypes.
func (in *Inputs) PrepareEntityTypes() {
	in.sortedEntityTypes = make([]*Constraint, 0, len(in.EntityTypes))
	for _, typ := range in.EntityTypes {
		in.sortedEntityTypes = append(in.sortedEntityTypes, typ)
	}
	slices.SortFunc(in.sortedEntityTypes, func(a, b *Constraint) int {
		return strings.Compare(a.Name, b.Name)
	})
}

func entityTypeOperand(typ ValueType) bool {
	switch typ {
	case TYPE_NODE, TYPE_EDGE, TYPE_MEMBER, TYPE_ENTITY, TYPE_NULL:
		return true
	}
	return false
}

// A typed source is a regular entity scan with an implicit predicate on
// slot zero. ID seeks keep that predicate in the residual filter, and MATCH
// only visits entities which passed it.
func (p *compiler) readTypeSource(plan *Plan) (*Expr, error) {
	p.advance() // TYPE
	p.advance() // (
	typ, err := p.entityType(0)
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenClose, "ожидается ) после имени типа"); err != nil {
		return nil, err
	}
	kind := entityValueType(typ.Kind)
	op := OP_SCAN_NODES
	if kind == TYPE_EDGE {
		op = OP_SCAN_EDGES
	}
	plan.beforeMatch = &Predicate{Op: PRED_IS_TYPE, Left: &Expr{kind: OP_BINDING, typ: kind}, EntityType: typ}
	return &Expr{kind: op, typ: kind}, nil
}

func (p *compiler) typesFunction(depth int, name token) (*Expr, error) {
	if p.inputs.EntityTypes == nil {
		return nil, &CompileError{Offset: name.pos, Message: "TYPES требует каталог типов", catalog: true}
	}
	arg, err := p.nestedExpression(depth, false)
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenClose, "TYPES принимает один аргумент"); err != nil {
		return nil, err
	}
	if !entityTypeOperand(arg.typ) {
		return nil, problem(name, "TYPES требует узел или ребро")
	}
	if p.inputs.sortedEntityTypes == nil {
		p.inputs.PrepareEntityTypes()
	}
	return &Expr{kind: OP_TYPES, typ: TYPE_LIST, input: arg, entityTypes: p.inputs.sortedEntityTypes}, nil
}
