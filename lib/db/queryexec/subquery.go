package queryexec

import (
	"unsafe"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

// All nested reads share the caller's snapshot and counters. Only lexical
// bindings cross a query boundary, never a traversal's implicit fragment scope.
func (e *execution) executeSubplan(plan *query.Plan, row bindings) (Result, error) {
	if err := e.charge(); err != nil {
		return Result{}, err
	}
	scope, root := e.countScope, e.countRoot
	e.countScope, e.countRoot = nil, graphid.GraphID{}
	index := len(e.outer)
	e.outer = append(e.outer, row)
	defer func() {
		e.outer[index] = nil
		e.outer = e.outer[:index]
		e.countScope, e.countRoot = scope, root
	}()
	return e.execute(plan)
}

func (e *execution) evalSubquery(expr *query.Expr, row bindings) (value, error) {
	// Never cache mutable WRITE data, or a result dependent on any
	// surrounding binding. A full cache only disables reuse.
	if !e.readOnly || expr.Subquery().Correlated() {
		return e.readSubqueryValue(expr, row)
	}
	if v, ok := e.subqueries[expr]; ok {
		return v, e.charge()
	}
	v, err := e.readSubqueryValue(expr, row)
	if err != nil {
		return value{}, err
	}
	n := int(unsafe.Sizeof(v)) + 64 + retainedPayload(v.Cell)
	if n <= e.db.Config.Query.Effective().SortMaxBytes-e.subqueryBytes {
		if e.subqueries == nil {
			e.subqueries = make(map[*query.Expr]value)
		}
		e.subqueries[expr] = v
		e.subqueryBytes += n
	}
	return v, nil
}

func (e *execution) readSubqueryValue(expr *query.Expr, row bindings) (value, error) {
	result, err := e.executeSubplan(expr.Subquery(), row)
	if err != nil {
		return value{}, err
	}
	out := value{Cell: Cell{Type: expr.Type()}}
	switch expr.Name() {
	case "EXISTS":
		out.Bool = len(result.Rows) != 0
	case "SCALAR":
		switch len(result.Rows) {
		case 0:
			out.Null = true
		case 1:
			return projectedBinding(result.Rows[0][0]), nil
		default:
			return value{}, calculationError("SCALAR", "подзапрос вернул больше одной строки")
		}
	case "COLLECT":
		if err := e.chargeWork(len(result.Rows)); err != nil {
			return value{}, err
		}
		limit := e.db.Config.Query.Effective().SortMaxBytes
		used := 0
		for _, r := range result.Rows {
			n := int(unsafe.Sizeof(Cell{})) + retainedPayload(r[0])
			if n > limit-used {
				return value{}, &BudgetError{Reason: "sort_memory_bytes", Operator: "collect_subquery", Limit: limit, Used: used, Requested: n, Work: e.work}
			}
			used += n
		}
		out.List = make([]Cell, len(result.Rows))
		for i, r := range result.Rows {
			out.List[i] = r[0]
		}
	}
	return out, nil
}

// MEMBERS stays a stream in FROM. A collection expression consumes those
// same direct memberships as GraphIDs without expanding object properties.
func (e *execution) listCells(expr *query.Expr, row bindings) ([]Cell, bool, error) {
	if expr.Type() != query.TYPE_MEMBERS {
		v, err := e.scalar(expr, row)
		if err != nil || v.Null {
			return nil, true, err
		}
		if v.Type != query.TYPE_LIST {
			return nil, false, calculationError("список", "ожидается коллекция")
		}
		return v.List, false, nil
	}
	f, err := e.scalar(expr.Input(), row)
	if err != nil || f.Null {
		return nil, true, err
	}
	var cells []Cell
	limit := e.db.Config.Query.Effective().SortMaxBytes
	const size = int(unsafe.Sizeof(Cell{}))
	err = e.directMembers(f.GraphID, func(id graphid.GraphID) error {
		if len(cells) >= limit/size {
			return &BudgetError{Reason: "sort_memory_bytes", Operator: "members", Used: size * len(cells), Requested: size, Limit: limit, Work: e.work}
		}
		cells = append(cells, Cell{Type: query.TYPE_GRAPH_ID, GraphID: id})
		return nil
	})
	return cells, false, err
}
