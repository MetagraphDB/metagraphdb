package queryexec

import (
	"bytes"
	"cmp"
	"unicode/utf8"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func (e *execution) scanAttributes(source *query.Expr, filter query.AttributeScan, yield func(bindings) error) error {
	if e.profile != nil {
		defer e.measure(profileSource)()
		yield = e.countOutput(profileSource, yield)
	}
	kind := graphid.ENTITY_TYPE_NODE
	if source.Kind() == query.OP_SCAN_EDGES {
		kind = graphid.ENTITY_TYPE_EDGE
	}
	row := bindings{{Cell: Cell{Type: source.Type()}}}
	text := []byte(filter.Value.String)
	rhs := scalarCell(filter.Value)
	return classifyReadError(e.db.ScanQueryAttributes(kind, filter.Name, e.charge, func(attr entities.QueryAttribute) error {
		var pass bool
		switch attr.Type {
		case entities.AttributeTypeInt:
			if filter.Value.Type == query.TYPE_INTEGER {
				if filter.Op == query.PRED_INT_RANGE {
					pass = attr.Int64 >= filter.Value.Int64 && attr.Int64 <= filter.Upper.Int64
				} else {
					pass = compareOrder(filter.Op, cmp.Compare(attr.Int64, filter.Value.Int64)) == yes
				}
			}
		case entities.AttributeTypeString:
			if !utf8.Valid(attr.Text) {
				return ErrData
			}
			if filter.Value.Type == query.TYPE_STRING {
				pass = compareOrder(filter.Op, bytes.Compare(attr.Text, text)) == yes
			}
		default:
			cell, err := attributeCell(attr.Type, attr.Extra)
			if err != nil {
				return err
			}
			if !cell.Null && cell.Type == rhs.Type {
				pass = compareOrder(filter.Op, compareSortCells(cell, rhs)) == yes
			}
		}
		if !pass {
			return nil
		}
		row[0].GraphID = attr.Owner
		if filter.OwnerFilter != nil {
			pass, err := e.accepts(filter.OwnerFilter, row, nil)
			if err != nil || !pass {
				return err
			}
		}
		return yield(row)
	}))
}

// Match on the snapshot's readiness marker. A security projection can hide
// both objects and fields, so never substitute the physical index there.
func (e *execution) indexedRows(plan *query.Plan, yield func(bindings) error) (bool, error) {
	if !e.readOnly || e.view != nil {
		return false, nil
	}
	filter, ok := plan.IndexEquality()
	if !ok {
		return false, nil
	}
	ix, err := e.loadIndexes()
	if err != nil {
		return true, err
	}
	p := indexedProperty{graphid.ENTITY_TYPE_NODE, filter.Name}
	if plan.Source().Kind() == query.OP_SCAN_EDGES {
		p.Kind = graphid.ENTITY_TYPE_EDGE
	}
	rhs := scalarCell(filter.Value)
	if !ix.has(p) || rhs.Null {
		return false, nil
	}
	if e.profile != nil {
		defer e.measure(profileSource)()
		yield = e.countOutput(profileSource, yield)
	}
	return true, e.indexCandidates(p, rhs, func(id gid) error {
		row := bindings{writeBinding(id)}
		if pass, err := e.accepts(plan.BeforeMatch(), row, nil); err != nil || !pass {
			return err
		}
		return yield(row)
	})
}
