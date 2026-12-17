package queryexec

import (
	"unsafe"

	"metagraph-db/lib/query"
)

func (e *execution) evalLambda(expr *query.Expr, env bindings) (value, error) {
	if err := e.charge(); err != nil {
		return value{}, err
	}
	items, null, err := e.listCells(expr.Arg(0), env)
	if err != nil || null {
		return value{Cell: Cell{Type: expr.Type(), Null: true}}, err
	}
	switch expr.Name() {
	case "FLATTEN", "DISTINCT":
		return e.transformList(expr, items, nil)
	}
	// Private slots avoid modifying MATCH's reusable row and keep nested
	// lambdas independent even if env has extra anonymous path slots.
	width := expr.BindingIndex() + 1
	if expr.Name() == "REDUCE" {
		width++
	}
	row := make(bindings, width)
	copy(row, env)
	switch expr.Name() {
	case "REDUCE":
		return e.reduceList(expr, items, row, env)
	case "FILTER", "MAP":
		return e.transformList(expr, items, row)
	default:
		return e.quantifyList(expr, items, row)
	}
}

func (e *execution) quantifyList(expr *query.Expr, items []Cell, row bindings) (value, error) {
	boolean := func(v bool) value { return value{Cell: Cell{Type: query.TYPE_BOOL, Bool: v}} }
	var matched, uncertain bool
	for _, c := range items {
		row[expr.BindingIndex()] = projectedBinding(c)
		test, err := e.testPredicate(expr.Condition(0), row, e.countScope)
		if err != nil {
			return value{}, err
		}
		// An undecidable element matters only when no later element
		// establishes a definitive answer.
		switch test {
		case unknown:
			uncertain = true
		case no:
			if expr.Name() == "ALL" {
				return boolean(false), nil
			}
		case yes:
			switch expr.Name() {
			case "ANY":
				return boolean(true), nil
			case "NONE":
				return boolean(false), nil
			case "SINGLE":
				if matched {
					return boolean(false), nil
				}
				matched = true
			}
		}
	}
	if uncertain {
		return value{Cell: Cell{Type: query.TYPE_BOOL, Null: true}}, nil
	}
	return boolean(expr.Name() == "ALL" || expr.Name() == "NONE" || matched), nil
}

func (e *execution) reduceList(expr *query.Expr, items []Cell, row, env bindings) (value, error) {
	slot := expr.BindingIndex()
	acc, err := e.scalar(expr.Arg(2), env)
	if err != nil {
		return value{}, err
	}
	typ := expr.Type()
	check := func(v value) error {
		if v.Null {
			return nil
		}
		if typ == query.TYPE_ATTRIBUTE_VALUE {
			typ = v.Type
		}
		if !v.Type.IsScalar() || v.Type != typ {
			return calculationError("REDUCE", "меняется тип аккумулятора")
		}
		return nil
	}
	if err = check(acc); err != nil {
		return value{}, err
	}
	for _, c := range items {
		if err = e.charge(); err != nil {
			return value{}, err
		}
		row[slot], row[slot+1] = projectedBinding(c), acc
		acc, err = e.scalar(expr.Arg(1), row)
		if err != nil {
			return value{}, err
		}
		if err = check(acc); err != nil {
			return value{}, err
		}
	}
	return acc, nil
}

func (e *execution) transformList(expr *query.Expr, items []Cell, row bindings) (value, error) {
	out := value{Cell: Cell{Type: query.TYPE_LIST}}
	used := 0
	budget := aggregateBudget{e: e, limit: e.db.Config.Query.Effective().SortMaxBytes}
	var seen rowSet
	var consume func([]Cell) error
	consume = func(items []Cell) error {
		for _, c := range items {
			if err := e.charge(); err != nil {
				return err
			}
			switch expr.Name() {
			case "FLATTEN":
				if !c.Null && c.Type == query.TYPE_LIST {
					if err := consume(c.List); err != nil {
						return err
					}
					continue
				}
			case "DISTINCT":
				fresh, err := seen.add(&budget, []Cell{c})
				if err != nil {
					return err
				}
				if !fresh {
					continue
				}
			case "FILTER":
				row[expr.BindingIndex()] = projectedBinding(c)
				ok, err := e.accepts(expr.Condition(0), row, e.countScope)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			case "MAP":
				row[expr.BindingIndex()] = projectedBinding(c)
				item, err := e.projectCell(&query.Plan{}, expr.Arg(1), row)
				if err != nil {
					return err
				}
				c = item
			}
			size := 4 + c.payloadBytes()
			if c.Path != nil {
				size += 10 * (len(c.Path.Nodes) + len(c.Path.Edges))
			}
			if size > e.resultLimit()-used {
				return &BudgetError{Reason: "response_projection_bytes", Operator: expr.Name(), Limit: e.resultLimit(), Used: used, Requested: size, Work: e.work}
			}
			if err := budget.reserve(2*int(unsafe.Sizeof(c)) + retainedPayload(c)); err != nil {
				return err
			}
			used += size
			out.List = append(out.List, keepCell(c))
		}
		return nil
	}
	if err := consume(items); err != nil {
		return value{}, err
	}
	return out, nil
}
