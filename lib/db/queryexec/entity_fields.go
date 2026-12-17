package queryexec

import (
	"fmt"
	"unicode/utf8"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func (e *execution) readEntityField(id graphid.GraphID, field string) (value, error) {
	result := value{Cell: Cell{Type: query.TYPE_GRAPH_ID, Null: true}}
	if err := e.charge(); err != nil {
		return result, err
	}
	var linked graphid.GraphID
	switch id.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		if field == "_fragment" {
			node, err := e.db.NodeRepo.GetByID(id)
			if err != nil {
				return result, classifyReadError(err)
			}
			linked = node.GetAssignedFragmentId()
		}
	case graphid.ENTITY_TYPE_EDGE:
		if field == "_owner" {
			return result, nil
		}
		edge, err := e.db.EdgeRepo.GetByID(id)
		if err != nil {
			return result, classifyReadError(err)
		}
		switch field {
		case "_from":
			linked = edge.GetFromId()
		case "_to":
			linked = edge.GetToId()
		case "_fragment":
			linked = edge.GetAssignedFragmentId()
		}
	case graphid.ENTITY_TYPE_FRAGMENT:
		if field == "_owner" {
			fragment, err := e.db.FragmentRepo.GetByID(id)
			if err != nil {
				return result, classifyReadError(err)
			}
			linked = fragment.GetAssignedEntityId()
		}
	}
	switch field {
	case "_from", "_to":
		if id.EntityType == graphid.ENTITY_TYPE_EDGE {
			endpoint, err := e.seek(linked, query.TYPE_NODE)
			if err != nil {
				return result, err
			}
			if endpoint.Null {
				return result, fmt.Errorf("%w: missing endpoint for %s", ErrData, id.Text())
			}
		}
	case "_fragment":
		if !linked.Undefined() {
			if linked.EntityType != graphid.ENTITY_TYPE_FRAGMENT {
				return result, fmt.Errorf("%w: invalid fragment for %s", ErrData, id.Text())
			}
			fragment, err := e.requiredFragment(linked)
			if err != nil {
				return result, err
			}
			if fragment.GetAssignedEntityId() != id {
				return result, fmt.Errorf("%w: inconsistent assignment for %s", ErrData, id.Text())
			}
		}
	case "_owner":
		if !linked.Undefined() {
			if err := e.checkFragmentAssignment(linked, id); err != nil {
				return result, err
			}
		}
	}
	if !linked.Undefined() {
		result.GraphID, result.Null = linked, false
	}
	return result, nil
}

func (e *execution) readProperties(id graphid.GraphID) (value, error) {
	result := value{Cell: Cell{Type: query.TYPE_PROPERTIES, Null: true}}
	if id.EntityType != graphid.ENTITY_TYPE_NODE && id.EntityType != graphid.ENTITY_TYPE_EDGE {
		return result, nil
	}
	properties := &Properties{Values: make(map[string]Cell)}
	resultLimit := e.resultLimit()
	err := e.db.VisitAttributes(id, func(attr *entities.Attribute) (bool, error) {
		if err := e.charge(); err != nil {
			return false, err
		}
		if _, duplicate := properties.Values[attr.Name]; duplicate || !utf8.ValidString(attr.Name) {
			return false, ErrData
		}
		cell, err := attributeCell(attr.AttrType, attr.Value)
		if err != nil {
			return false, err
		}
		entryBytes := len(attr.Name) + len(cell.String) + 6
		if entryBytes > resultLimit-properties.bytes {
			return false, &BudgetError{Reason: "response_properties_bytes", Operator: "read_properties", Limit: resultLimit, Used: properties.bytes, Requested: entryBytes, Work: e.work}
		}
		properties.bytes += entryBytes
		properties.Values[attr.Name] = cell
		return true, nil
	})
	if err != nil {
		return result, classifyReadError(err)
	}
	result.Properties, result.Null = properties, false
	return result, nil
}
