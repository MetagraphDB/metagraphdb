package queryexec

import (
	"slices"
	"unsafe"

	"metagraph-db/lib/query"
)

func (e *execution) pipeline(plan *query.Plan, yield func(bindings) error) func(bindings) error {
	stages := plan.Stages()
	if len(stages) == 0 && !plan.BindDepth() {
		return yield
	}
	opts := matchOptionsFor(plan)
	// Cache only CALL plans that never refer to the outer row.
	calls := make(map[*query.Plan]Result)
	retained := 0
	var step func(int, bindings) error
	step = func(index int, row bindings) error {
		if index == len(stages) {
			return yield(row)
		}
		if err := e.charge(); err != nil {
			return err
		}
		s := stages[index]
		found := false
		emit := func(next bindings) error {
			pass, err := e.accepts(s.Filter, next, nil)
			if err != nil || !pass {
				return err
			}
			found = true
			return step(index+1, next)
		}
		var err error
		switch {
		case s.Path != nil:
			err = e.pathStage(s.Path, row, emit)
		case s.Pattern != nil:
			err = e.fixedMatchesBatched(row, nil, s.Pattern, opts, emit)
		case s.Stream != nil:
			err = e.stream(s.Stream, row, func(item value) error {
				next := append(row, item)
				if s.Depth {
					next = append(next, value{Cell: Cell{Type: query.TYPE_INTEGER, Int64: item.depth}})
				}
				return emit(next)
			})
		case s.Project != nil:
			next := make(bindings, len(s.Project))
			for i, col := range s.Project {
				next[i], err = e.scalar(col.Expr, row)
				if err != nil {
					return err
				}
			}
			return emit(next)
		case s.Call != nil:
			result, ok := calls[s.Call]
			if !ok {
				result, err = e.executeSubplan(s.Call, row)
				if err != nil {
					return err
				}
				before := retained
				limit := e.db.Config.Query.Effective().SortMaxBytes
				for _, cells := range result.Rows {
					size := int(unsafe.Sizeof(cells)) + len(cells)*int(unsafe.Sizeof(Cell{}))
					for _, cell := range cells {
						size += retainedPayload(cell)
					}
					if size > limit-retained {
						return &BudgetError{Reason: "sort_memory_bytes", Operator: "call", Limit: limit, Used: retained, Requested: size, Work: e.work}
					}
					retained += size
				}
				if s.Call.Correlated() {
					// Downstream CALL stages may add their own cached rows.
					// Release only this invocation's memory on return.
					consumed := retained - before
					defer func() { retained -= consumed }()
				} else {
					calls[s.Call] = result
				}
			}
			for _, cells := range result.Rows {
				if err = e.charge(); err != nil {
					return err
				}
				next := slices.Grow(row, len(cells))
				for _, cell := range cells {
					next = append(next, projectedBinding(cell))
				}
				if err = emit(next); err != nil {
					return err
				}
			}
		case s.Unwind != nil:
			items, err := e.scalar(s.Unwind, row)
			if err != nil {
				return err
			}
			for _, cell := range items.List {
				if err = e.charge(); err != nil {
					return err
				}
				if err = emit(append(row, projectedBinding(cell))); err != nil {
					return err
				}
			}
		}
		if err == nil && s.Optional && !found {
			for len(row) < s.Width {
				row = append(row, value{Cell: Cell{Type: query.TYPE_NULL, Null: true}})
			}
			return step(index+1, row)
		}
		return err
	}
	return func(row bindings) error {
		if plan.BindDepth() {
			row = append(row, value{Cell: Cell{Type: query.TYPE_INTEGER, Int64: row[1].depth}})
		}
		if len(stages) == 0 {
			return yield(row)
		}
		// An anonymous traversal can carry a private path slot. Append
		// new bindings immediately after the visible inputs.
		return step(0, row[:stages[0].InputWidth])
	}
}

func (e *execution) execute(plan *query.Plan) (Result, error) {
	left, err := e.executeBranch(plan)
	if err != nil {
		return Result{}, err
	}
	for _, op := range plan.Sets() {
		right, err := e.executeBranch(op.Right)
		if err != nil {
			return Result{}, err
		}
		left.Rows, err = e.combineRows(left.Rows, right.Rows, op.Name)
		if err != nil {
			return Result{}, err
		}
	}
	return left, nil
}

func (e *execution) combineRows(left, right [][]Cell, op string) ([][]Cell, error) {
	keys := make(map[string]bool)
	keyBytes, outputBytes := 0, 0
	keyLimit := e.db.Config.Query.Effective().SortMaxBytes
	out := make([][]Cell, 0)
	add := func(row []Cell) error {
		n := 2 + 4*len(row)
		for _, c := range row {
			n += c.payloadBytes()
		}
		if n > e.resultLimit()-outputBytes {
			return &BudgetError{Reason: "response_projection_bytes", Operator: op, Used: outputBytes, Requested: n, Limit: e.resultLimit(), Work: e.work}
		}
		outputBytes += n
		out = append(out, row)
		return nil
	}
	// For INTERSECT and EXCEPT, remember right-side keys and emit only
	// the first matching (respectively non-matching) row from the left.
	if op == "EXCEPT" || op == "INTERSECT" {
		left, right = right, left
	}
	for i, rows := range [][][]Cell{left, right} {
		for _, row := range rows {
			if err := e.charge(); err != nil {
				return nil, err
			}
			if op != "UNION ALL" {
				k := rowIdentity(row)
				if op == "INTERSECT" && i == 1 {
					if !keys[k] {
						continue
					}
					delete(keys, k)
				} else {
					if keys[k] {
						continue
					}
					n := len(k) + 32
					if n > keyLimit-keyBytes {
						return nil, &BudgetError{Reason: "sort_memory_bytes", Operator: op, Used: keyBytes, Requested: n, Limit: keyLimit, Work: e.work}
					}
					keys[k] = true
					keyBytes += n
					if op != "UNION" && i == 0 {
						continue
					}
				}
			}
			if err := add(row); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// A blocking WITH runs the prefix once, sharing the snapshot, deadline and
// work budget. Only the output columns survive into the next lexical scope.
func (e *execution) readWith(plan *query.Plan, yield func(bindings) error) error {
	result, err := e.executeBranch(plan.WithInput())
	if err != nil {
		return err
	}
	for _, cells := range result.Rows {
		if err = e.chargeWork(len(cells)); err != nil {
			return err
		}
		row := make(bindings, len(cells))
		for i, c := range cells {
			row[i] = projectedBinding(c)
		}
		pass, err := e.accepts(plan.BeforeMatch(), row, nil)
		if err != nil {
			return err
		}
		if pass {
			if err = yield(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func projectedBinding(c Cell) value {
	v := value{Cell: c}
	if c.Entity != nil {
		v.chain = c.Entity.chain
		v.depth = c.Entity.Depth
		if v.chain != nil && v.chain.previous != nil {
			v.parent = v.chain.previous.id
		}
	}
	return v
}
