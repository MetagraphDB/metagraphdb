package queryexec

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"unsafe"

	"metagraph-db/lib/query"
)

func (e *execution) countMatches(sub *query.Predicate, outer bindings) (value, error) {
	total := value{Cell: Cell{Type: query.TYPE_INTEGER}}
	count := func(row bindings) error {
		pass, err := e.accepts(sub.Condition, row, e.countScope)
		if pass {
			total.Int64++
		}
		return err
	}
	var err error
	if sub.Pattern != nil {
		err = e.fixedMatches(outer, e.countScope, sub.Pattern, count)
	} else {
		row := make(bindings, sub.StreamSlot+1)
		copy(row, outer)
		err = e.stream(sub.Stream, outer, func(found value) error {
			row[sub.StreamSlot] = found
			return count(row)
		})
	}
	return total, err
}

// Groups, DISTINCT keys, collected values and sort buffers share a bound.
type aggregateBudget struct {
	e           *execution
	used, limit int
}

func (b *aggregateBudget) reserve(n int) error {
	if n > b.limit-b.used {
		return &BudgetError{Reason: "sort_memory_bytes", Operator: "aggregate", Limit: b.limit, Used: b.used, Requested: n, Work: b.e.work}
	}
	b.used += n
	return nil
}

type rowSet map[string]struct{}

func (set *rowSet) add(b *aggregateBudget, row []Cell) (bool, error) {
	k := rowIdentity(row)
	if _, ok := (*set)[k]; ok {
		return false, nil
	}
	if err := b.reserve(len(k) + 64); err != nil {
		return false, err
	}
	if *set == nil {
		*set = make(rowSet)
	}
	(*set)[k] = struct{}{}
	return true, nil
}

type accumulator struct {
	// Preserve low bits even when two large inputs nearly cancel out.
	numerator *big.Rat
	count     int64
	seen      rowSet
}

type group struct {
	row    []Cell
	states []accumulator
}

func newGroup(columns []query.Column) *group {
	g := &group{row: make([]Cell, len(columns)), states: make([]accumulator, len(columns))}
	for i, col := range columns {
		kind := col.Expr.Kind()
		g.row[i] = Cell{Type: col.Expr.Type(), Null: kind != query.OP_COUNT && kind != query.OP_COLLECT}
	}
	return g
}

func keepCell(c Cell) Cell {
	if c.Path != nil {
		c.Path = c.Path.clone()
	}
	return c
}

func retainedPayload(c Cell) int {
	size := c.payloadBytes()
	size += retainedContainers(c)
	if c.Path != nil {
		size += 32*(len(c.Path.Nodes)+len(c.Path.Edges)) + int(unsafe.Sizeof(Path{})) + len(c.Path.Reversed)
	}
	return size
}

func retainedContainers(c Cell) int {
	size := len(c.List) * int(unsafe.Sizeof(Cell{}))
	for _, item := range c.List {
		size += retainedContainers(item)
	}
	if c.Properties != nil {
		size += len(c.Properties.Values) * (int(unsafe.Sizeof(Cell{})) + 64)
		for _, item := range c.Properties.Values {
			size += retainedContainers(item)
		}
	}
	return size
}

func (g *group) accumulate(b *aggregateBudget, plan *query.Plan, columns []query.Column, row bindings, first bool) error {
	for i, col := range columns {
		x := col.Expr
		dst := &g.row[i]
		if !x.Aggregate() {
			if first {
				c, err := b.e.projectCell(plan, x, row)
				if err != nil {
					return err
				}
				if err = b.reserve(retainedPayload(c)); err != nil {
					return err
				}
				*dst = keepCell(c)
			}
			continue
		}
		if x.Input() == nil {
			dst.Int64++
			continue
		}
		var c Cell
		var err error
		if x.Kind() == query.OP_COLLECT {
			c, err = b.e.projectCell(plan, x.Input(), row)
		} else {
			var v value
			v, err = b.e.scalar(x.Input(), row)
			c = v.Cell
		}
		if err != nil {
			return err
		}
		if c.Null {
			continue
		}
		st := &g.states[i]
		if x.Distinct() {
			fresh, err := st.seen.add(b, []Cell{c})
			if err != nil {
				return err
			}
			if !fresh {
				continue
			}
		}
		st.count++
		switch x.Kind() {
		case query.OP_COUNT:
			dst.Int64++
		case query.OP_COLLECT:
			if err := b.reserve(2*int(unsafe.Sizeof(c)) + retainedPayload(c)); err != nil {
				return err
			}
			dst.List = append(dst.List, keepCell(c))
		case query.OP_MIN, query.OP_MAX:
			if err := scalarOperands("MIN/MAX", c); err != nil {
				return err
			}
			if dst.Null || x.Kind() == query.OP_MIN && compareSortCells(c, *dst) < 0 || x.Kind() == query.OP_MAX && compareSortCells(c, *dst) > 0 {
				if err := b.reserve(len(c.String) - len(dst.String)); err != nil {
					return err
				}
				*dst = c
			}
		case query.OP_AVG, query.OP_SUM:
			if err := st.aggregateNumber(b, dst, c, x.Kind() == query.OP_AVG); err != nil {
				return err
			}
		}
	}
	return nil
}

func (st *accumulator) aggregateNumber(b *aggregateBudget, dst *Cell, c Cell, avg bool) error {
	if !dst.Null && dst.Type != c.Type {
		return fmt.Errorf("%w: разные типы чисел в группе", query.ErrConversion)
	}
	// AVG can be representable even when the intermediate sum overflows.
	if avg && (c.Type == query.TYPE_INTEGER || c.Type == query.TYPE_FLOAT) {
		if st.numerator == nil {
			// Int64 count is bounded by work_budget. IEEE-754 exponents
			// range from -1074 to +1023, including subnormal values.
			bytes := 144
			if c.Type == query.TYPE_FLOAT {
				bytes = 640
			}
			if err := b.reserve(bytes); err != nil {
				return err
			}
			st.numerator = new(big.Rat)
		}
		var term big.Rat
		if c.Type == query.TYPE_INTEGER {
			term.SetInt64(c.Int64)
		} else if term.SetFloat64(c.Float64) == nil {
			return ErrData
		}
		st.numerator.Add(st.numerator, &term)
		*dst = c
		return nil
	}
	switch c.Type {
	case query.TYPE_INTEGER:
		if c.Int64 > 0 && dst.Int64 > math.MaxInt64-c.Int64 || c.Int64 < 0 && dst.Int64 < math.MinInt64-c.Int64 {
			return fmt.Errorf("%w: переполнение SUM", query.ErrConversion)
		}
		c.Int64 += dst.Int64
	case query.TYPE_FLOAT:
		c.Float64 += dst.Float64
		if math.IsInf(c.Float64, 0) || math.IsNaN(c.Float64) {
			return fmt.Errorf("%w: переполнение суммы", query.ErrConversion)
		}
	case query.TYPE_DECIMAL:
		if err := b.e.chargeWork((len(c.String) + len(dst.String)) / 256); err != nil {
			return err
		}
		if !dst.Null {
			sum, err := decimalArithmetic("+", dst.String, c.String)
			if err != nil {
				return err
			}
			c.String = sum
		}
		if err := b.reserve(len(c.String) - len(dst.String)); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: SUM и AVG требуют число", query.ErrConversion)
	}
	*dst = c
	return nil
}

func (g *group) finish(e *execution, plan *query.Plan, cols []query.Column) (bool, error) {
	for i, col := range cols {
		c := &g.row[i]
		if col.Expr.Kind() != query.OP_AVG || c.Null {
			continue
		}
		n := g.states[i].count
		if c.Type == query.TYPE_DECIMAL {
			avg, err := decimalArithmetic("/", c.String, strconv.FormatInt(n, 10))
			if err != nil {
				return false, err
			}
			c.String = avg
		} else {
			numerator := g.states[i].numerator
			mean, _ := numerator.Quo(numerator, new(big.Rat).SetInt64(n)).Float64()
			*c = Cell{Type: query.TYPE_FLOAT, Float64: mean}
		}
	}
	if plan.Having() == nil {
		return true, nil
	}
	row := make(bindings, len(g.row))
	for i, v := range g.row {
		row[i].Cell = v
	}
	return e.accepts(plan.Having(), row, nil)
}

// aggregate retains only one accumulator per group, not the input rows.
// With DISTINCT alone and no ordering, LIMIT stops the producer immediately.
func (e *execution) aggregate(plan *query.Plan, columns []query.Column, result Result, consume func([]Cell) error) (Result, error) {
	count := 0
	b := &aggregateBudget{e: e, limit: e.db.Config.Query.Effective().SortMaxBytes}
	if e.profile != nil {
		defer e.measure(profileAggregate)()
		defer func() {
			stats := &e.profile[profileAggregate]
			stats.peakBytes = max(stats.peakBytes, b.used)
			stats.rows += count
		}()
	}
	offset := plan.Offset()
	limit, limited := plan.Limit()
	bytes := 0
	output := func(row []Cell) error {
		if offset > 0 {
			offset--
			return nil
		}
		size := 2 + 4*len(row)
		for _, c := range row {
			size += c.payloadBytes()
			if c.Path != nil {
				size += c.Path.minBytes()
			}
		}
		if size > e.resultLimit()-bytes {
			return &BudgetError{Reason: "response_projection_bytes", Operator: "aggregate", Limit: e.resultLimit(), Used: bytes, Requested: size, Rows: count, Work: e.work}
		}
		bytes += size
		if consume != nil {
			if err := consume(row); err != nil {
				return err
			}
		} else {
			result.Rows = append(result.Rows, row)
		}
		count++
		if limited && int64(count) == limit {
			return errLimitReached
		}
		return nil
	}
	order := rowHeap{keys: plan.Order()}
	positions := make([]int, len(order.keys))
	for i, key := range order.keys {
		for j, col := range columns {
			if col.Expr == key.Expr {
				positions[i] = j
				break
			}
		}
	}
	var seen rowSet
	var pending [][]Cell
	emit := func(row []Cell) error {
		if plan.DistinctRows() {
			fresh, err := seen.add(b, row)
			if !fresh || err != nil {
				return err
			}
		}
		if !plan.HasOrder() {
			return output(row)
		}
		size := 2*int(unsafe.Sizeof(orderedRow{})) + len(positions)*int(unsafe.Sizeof(Cell{})) + 48
		if !plan.Aggregate() {
			for _, c := range row {
				size += int(unsafe.Sizeof(Cell{})) + retainedPayload(c)
			}
		}
		if err := b.reserve(size); err != nil {
			return err
		}
		entry := orderedRow{keys: make([]Cell, len(positions)), position: len(pending)}
		for i, pos := range positions {
			if err := scalarOperands("ORDER BY", row[pos]); err != nil {
				return err
			}
			entry.keys[i] = row[pos]
		}
		pending = append(pending, row)
		order.rows = append(order.rows, entry)
		return nil
	}
	var err error
	if !plan.Aggregate() {
		err = e.readRows(plan, func(binding bindings) error {
			if err := e.chargeWork(len(columns)); err != nil {
				return err
			}
			row := make([]Cell, len(columns))
			for i, col := range columns {
				v, err := e.projectCell(plan, col.Expr, binding)
				if err != nil {
					return err
				}
				row[i] = keepCell(v)
			}
			return emit(row)
		})
	} else {
		err = e.groups(plan, columns, b, emit)
	}
	if errors.Is(err, errLimitReached) {
		return result, nil
	}
	if err != nil {
		return Result{}, err
	}
	if len(order.rows) > 0 {
		if err = e.chargeWork(len(order.rows) * len(order.keys) * bits.Len(uint(len(order.rows)))); err != nil {
			return Result{}, err
		}
		slices.SortFunc(order.rows, order.compare)
		for _, row := range order.rows {
			if err = e.ctx.Err(); err != nil {
				return Result{}, err
			}
			if err = output(pending[row.position]); err == errLimitReached {
				break
			} else if err != nil {
				return Result{}, err
			}
		}
	}
	return result, nil
}

func (e *execution) groups(plan *query.Plan, columns []query.Column, b *aggregateBudget, emit func([]Cell) error) error {
	keys := plan.GroupBy()
	cols := append(columns, plan.ExtraAggregates()...)
	if len(keys) == 0 {
		// A global aggregate needs one accumulator even on empty input. Depth
		// and member counts are already charged by the hierarchy traversal.
		cost := len(cols)
		for _, col := range cols {
			x := col.Expr
			if (x.Kind() == query.OP_SUM || x.Kind() == query.OP_MAX) && !x.Distinct() &&
				(x.Input().Kind() == query.OP_FIELD_DEPTH || x.Input().Kind() == query.OP_SIZE) {
				cost--
			}
		}
		g := newGroup(cols)
		err := e.readRows(plan, func(input bindings) error {
			if cost > 0 {
				if err := e.chargeWork(cost); err != nil {
					return err
				}
			}
			return g.accumulate(b, plan, cols, input, false)
		})
		if err != nil {
			return err
		}
		keep, err := g.finish(e, plan, cols)
		if err != nil || !keep {
			return err
		}
		return emit(g.row[:len(columns)])
	}
	cells := make([]Cell, len(keys))
	groups := make(map[string]*group)
	var all []*group
	err := e.readRows(plan, func(input bindings) error {
		if err := e.chargeWork(len(cols) + len(keys)); err != nil {
			return err
		}
		for i, x := range keys {
			v, err := e.scalar(x, input)
			if err != nil {
				return err
			}
			cells[i] = v.Cell
		}
		key := rowIdentity(cells)
		g, found := groups[key]
		if !found {
			size := len(key) + 128 + len(cols)*(int(unsafe.Sizeof(Cell{}))+int(unsafe.Sizeof(accumulator{})))
			if err := b.reserve(size); err != nil {
				return err
			}
			g = newGroup(cols)
			groups[key] = g
			all = append(all, g)
		}
		return g.accumulate(b, plan, cols, input, !found)
	})
	if err != nil {
		return err
	}
	for _, g := range all {
		if err = e.ctx.Err(); err != nil {
			return err
		}
		keep, err := g.finish(e, plan, cols)
		if err != nil {
			return err
		}
		if keep {
			if err = emit(g.row[:len(columns)]); err != nil {
				return err
			}
		}
	}
	return nil
}
