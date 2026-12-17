package queryexec

import (
	"fmt"
	"unicode/utf8"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

const memberPropertyBatchSize = 128

type memberPropertyRow struct {
	id, next, previous graphid.GraphID
	properties         memberProjection
}

type memberProjection struct {
	Properties
	// A single named projection stores the value without allocating a map.
	single Cell
}

func (e *execution) readFragmentMemberProperties(fragment *query.Expr, row bindings, columns []query.Column, yield func(value) error) error {
	root, err := e.scalar(fragment, row)
	if err != nil || root.Null {
		return err
	}
	names := make(map[string]string)
	var all bool
	for _, column := range columns {
		switch column.Expr.Kind() {
		case query.OP_PROPERTIES:
			all = true
		case query.OP_ATTRIBUTE:
			name := column.Expr.Name()
			names[name] = name
		}
	}

	var kind graphid.EntityType
	batch := make([]uint64, 0, memberBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		// Keep the member scan's order while bounding the attribute batches.
		storage.SortRecordIDs(batch)
		for start := 0; start < len(batch); start += memberPropertyBatchSize {
			part := batch[start:min(start+memberPropertyBatchSize, len(batch))]
			rows, err := e.loadMemberProperties(kind, part, names, all)
			if err != nil {
				return err
			}
			for i := range rows {
				member := &rows[i]
				if err := yield(value{Cell: Cell{Type: query.TYPE_MEMBER, GraphID: member.id}, memberProperties: &member.properties}); err != nil {
					return err
				}
			}
		}
		batch = batch[:0]
		return nil
	}
	if err := e.db.FragmentRepo.VisitMembers(root.GraphID, func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		if len(batch) == memberBatchSize || (len(batch) != 0 && kind != id.EntityType) {
			if err := flush(); err != nil {
				return err
			}
		}
		kind = id.EntityType
		batch = append(batch, id.Marshall())
		return nil
	}); err != nil {
		return classifyReadError(err)
	}
	return flush()
}

func (e *execution) loadMemberProperties(kind graphid.EntityType, ids []uint64, names map[string]string, all bool) ([]memberPropertyRow, error) {
	heads := make(map[uint64]graphid.GraphID, len(ids))
	keys := append(make([]uint64, 0, len(ids)), ids...)
	if err := e.db.ReadMemberAttributeHeads(e.ctx, kind, keys, heads); err != nil {
		return nil, classifyReadError(err)
	}
	rows := make([]memberPropertyRow, len(ids))
	single := !all && len(names) == 1
	for i, raw := range ids {
		head, ok := heads[raw]
		if !ok {
			return nil, fmt.Errorf("%w: cannot read required member %d", ErrData, raw)
		}
		id, err := graphid.Unmarshall(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid member ID %d", ErrData, raw)
		}
		rows[i].id = id
		rows[i].next = head
		if !single {
			rows[i].properties.Values = make(map[string]Cell, len(names))
		}
	}

	// Read one link from every active chain at a time. The storage iterator
	// orders these reads by physical key while rows retain their original order.
	pending := make(map[uint64]int, len(rows))
	limit, retainedBytes := e.resultLimit(), 0
	for {
		keys = keys[:0]
		clear(pending)
		for i, row := range rows {
			if row.next.Undefined() {
				continue
			}
			key := row.next.Marshall()
			if _, duplicate := pending[key]; duplicate {
				return nil, fmt.Errorf("%w: attribute %d is linked from multiple members", ErrData, key)
			}
			pending[key] = i
			keys = append(keys, key)
		}
		if len(keys) == 0 {
			return rows, nil
		}
		err := e.db.VisitAttributeLinks(e.ctx, keys, func(attr entities.AttributeRecordView) error {
			if err := e.charge(); err != nil {
				return err
			}
			key := attr.ID.Marshall()
			i, ok := pending[key]
			if !ok {
				return fmt.Errorf("%w: unexpected attribute %d", ErrData, key)
			}
			row := &rows[i]
			if attr.Owner != row.id || attr.Previous != row.previous {
				return fmt.Errorf("%w: invalid attribute chain at %s", ErrData, attr.ID.Text())
			}
			row.previous, row.next = attr.ID, attr.Next
			delete(pending, key)
			bytes, err := row.properties.addProperty(attr, names, all, single, limit, e.work)
			if err != nil {
				return err
			}
			if bytes > limit-retainedBytes {
				return &BudgetError{Reason: "response_projection_bytes", Operator: "project", Limit: limit, Used: retainedBytes, Requested: bytes, Work: e.work}
			}
			retainedBytes += bytes
			return nil
		})
		if err != nil {
			return nil, classifyReadError(err)
		}
		for id := range pending {
			return nil, fmt.Errorf("%w: missing attribute %d", ErrData, id)
		}
	}
}

func (p *memberProjection) addProperty(attr entities.AttributeRecordView, names map[string]string, all, single bool, limit, work int) (int, error) {
	var name string
	if !all {
		var wanted bool
		name, wanted = names[string(attr.Name)]
		if !wanted || (single && p.single.Type != 0) {
			return 0, nil
		}
	}
	if _, exists := p.Values[string(attr.Name)]; exists {
		if all {
			return 0, ErrData
		}
		return 0, nil // Named projections use the first matching attribute.
	}
	cell, err := attributeCell(attr.Type, attr.Value())
	if err != nil {
		return 0, err
	}
	bytes := len(cell.String)
	if all {
		if !utf8.Valid(attr.Name) {
			return 0, ErrData
		}
		bytes += len(attr.Name) + 6
		if bytes > limit-p.bytes {
			return 0, &BudgetError{Reason: "response_properties_bytes", Operator: "read_properties", Limit: limit, Used: p.bytes, Requested: bytes, Work: work}
		}
		p.bytes += bytes
		name = string(attr.Name)
	}
	if single {
		p.single = cell
	} else {
		p.Values[name] = cell
	}
	return bytes, nil
}
