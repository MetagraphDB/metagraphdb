package queryexec

import (
	"errors"

	"metagraph-db/lib/db/entities"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

// A group covers only unconditional, direct field projections from the same
// owner. Do not evaluate expressions speculatively or preload whole objects.
type attributeGroup struct {
	slot  int
	names map[string]struct{}
}

func (e *execution) groupAttributes(columns []query.Column) *attributeGroup {
	if !e.readOnly || len(columns) < 2 {
		return nil
	}
	var g *attributeGroup
	for _, column := range columns {
		expr := column.Expr
		if expr.Kind() != query.OP_ATTRIBUTE && expr.Kind() != query.OP_FIELD_ID {
			return nil
		}
		ref := expr.Input()
		if ref == nil || ref.Kind() != query.OP_BINDING || ref.Type() != query.TYPE_NODE && ref.Type() != query.TYPE_EDGE {
			return nil
		}
		if expr.Kind() == query.OP_FIELD_ID {
			continue
		}
		if g == nil {
			g = &attributeGroup{slot: ref.BindingIndex(), names: make(map[string]struct{}, len(columns))}
		}
		if ref.BindingIndex() != g.slot {
			return nil
		}
		g.names[expr.Name()] = struct{}{}
	}
	if g == nil || len(g.names) < 2 {
		return nil
	}
	return g
}

// Collect only requested attributes. Keep walking to the tail even after
// all matches, exactly as a single projectCell attribute read does.
func (e *execution) loadAttributeGroup(group *attributeGroup, owner value, available int, tooLarge func(int) error, minRowBytes int) (*memberProjection, error) {
	if e.profile != nil {
		defer e.measure(profileAttribute)()
	}
	if err := e.charge(); err != nil {
		return nil, err
	}
	props := &memberProjection{Properties: Properties{Values: make(map[string]Cell, len(group.names))}}
	visit := func(a *entities.Attribute) (bool, error) {
		if err := e.charge(); err != nil {
			return false, err
		}
		if _, wanted := group.names[a.Name]; !wanted {
			return true, nil
		}
		if _, seen := props.Values[a.Name]; seen {
			return true, nil
		}
		cell, err := attributeCell(a.AttrType, a.Value)
		if err != nil {
			return false, err
		}
		// Bound retained data before proceeding to the next large value.
		// Repeated output columns are accounted for by the result builder.
		size := cell.payloadBytes()
		if size > available-props.bytes {
			return false, tooLarge(minRowBytes + props.bytes + size)
		}
		props.bytes += size
		props.Values[a.Name] = cell
		if e.profile != nil {
			e.profile[profileAttribute].rows++
		}
		return true, nil
	}
	var err error
	if owner.attributeHead != nil {
		err = e.db.VisitAttributesFromHead(owner.GraphID, *owner.attributeHead, visit)
	} else {
		err = e.db.VisitAttributes(owner.GraphID, visit)
	}
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		return props, nil
	}
	return props, classifyReadError(err)
}
