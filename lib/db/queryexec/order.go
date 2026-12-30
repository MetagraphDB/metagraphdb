package queryexec

import (
	"cmp"
	"container/heap"
	"math"
	"math/bits"
	"slices"
	"strings"
	"unsafe"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/lib/scalar"
)

type orderedRow struct {
	countRoot graphid.GraphID
	keys      []Cell
	inputs    bindings
	position  int
	bytes     int
}

func (e *execution) scanOrderedEntities(plan *query.Plan, kind graphid.EntityType, after *query.Expr, yield func(bindings) error) error {
	if e.profile != nil {
		defer e.measure(profileSource)()
		yield = e.countOutput(profileSource, yield)
	}
	var lower graphid.GraphID
	if after != nil {
		id := after.GraphID()
		if id.EntityType == kind && id.MachineId == e.db.MachineID {
			lower = id
		}
	}
	row := bindings{{Cell: Cell{Type: plan.Source().Type()}}}
	var attributeHead graphid.GraphID
	row[0].attributeHead = &attributeHead
	return classifyReadError(e.db.VisitQueryEntityRange(kind, lower, plan.Order()[0].Descending, func(id, head graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		row[0].GraphID = id
		attributeHead = head
		if pass, err := e.accepts(plan.BeforeMatch(), row, nil); err != nil || !pass {
			return err
		}
		return yield(row)
	}))
}

type rowHeap struct {
	keys []query.SortKey
	rows []orderedRow
}

func (h *rowHeap) Len() int           { return len(h.rows) }
func (h *rowHeap) Less(i, j int) bool { return h.compare(h.rows[i], h.rows[j]) > 0 }
func (h *rowHeap) Swap(i, j int)      { h.rows[i], h.rows[j] = h.rows[j], h.rows[i] }
func (h *rowHeap) Push(row any)       { h.rows = append(h.rows, row.(orderedRow)) }
func (h *rowHeap) Pop() any {
	last := len(h.rows) - 1
	row := h.rows[last]
	h.rows[last] = orderedRow{}
	h.rows = h.rows[:last]
	return row
}

func (h *rowHeap) compare(a, b orderedRow) int {
	for i, key := range h.keys {
		left, right := a.keys[i], b.keys[i]
		if left.Null || right.Null {
			switch {
			case left.Null && !right.Null:
				return 1
			case right.Null && !left.Null:
				return -1
			default:
				continue
			}
		}
		order := compareSortCells(left, right)
		if order != 0 {
			if key.Descending {
				return -order
			}
			return order
		}
	}
	return cmp.Compare(a.position, b.position)
}

func compareSortCells(a, b Cell) int {
	if a.Type != b.Type {
		return cmp.Compare(a.Type, b.Type)
	}
	switch a.Type {
	case query.TYPE_GRAPH_ID:
		return cmp.Compare(a.GraphID.Marshall(), b.GraphID.Marshall())
	case query.TYPE_DECIMAL:
		return scalar.CompareDecimal(a.String, b.String)
	case query.TYPE_DATETIME:
		// UTC RFC3339Nano sorts by digits once the trailing Z is removed.
		return cmp.Compare(strings.TrimSuffix(a.String, "Z"), strings.TrimSuffix(b.String, "Z"))
	case query.TYPE_FLOAT:
		return cmp.Compare(a.Float64, b.Float64)
	case query.TYPE_BOOL:
		if a.Bool == b.Bool {
			return 0
		}
		if a.Bool {
			return 1
		}
		return -1
	case query.TYPE_INTEGER, query.TYPE_DURATION:
		return cmp.Compare(a.Int64, b.Int64)
	default:
		return cmp.Compare(a.String, b.String)
	}
}

func (e *execution) readOrderedRows(plan *query.Plan, yield func(bindings) error) error {
	if e.profile != nil {
		defer e.measure(profileSort)()
		yield = e.countOutput(profileSort, yield)
	}
	sortLimit := e.db.Config.Query.Effective().SortMaxBytes
	limit, limited := plan.Limit()
	keep := int64(math.MaxInt64)
	if limited && limit <= keep-plan.Offset() {
		keep = limit + plan.Offset()
	}
	if limited && plan.Offset() > 0 && keep > 0 {
		cols := plan.Columns()
		if _, _, ok := plan.OrderedEntityScan(); ok && len(cols) == 1 && cols[0].Expr.Kind() == query.OP_FIELD_ID && cols[0].Expr.Input().Kind() == query.OP_BINDING && cols[0].Expr.Input().BindingIndex() == 0 {
			return e.readIDPage(plan, keep, yield)
		}
	}
	order := rowHeap{keys: plan.Order()}
	scratch := make([]Cell, len(order.keys))
	used, position := 0, 0
	err := e.readRows(plan, func(input bindings) error {
		if err := e.chargeWork(len(order.keys)); err != nil {
			return err
		}
		for i, key := range order.keys {
			v, err := e.scalar(key.Expr, input)
			if err != nil {
				return err
			}
			if err := scalarOperands("ORDER BY", v.Cell); err != nil {
				return err
			}
			scratch[i] = v.Cell
		}
		row := orderedRow{keys: scratch, inputs: input, position: position}
		// Reopen the scope only if a later projection can contain a count.
		// Never retain membership caches inside the sort buffer.
		if plan.ScopedCounts() {
			row.countRoot = e.countRoot
		}
		position++
		replacing := int64(order.Len()) == keep
		if replacing && order.compare(row, order.rows[0]) >= 0 {
			return nil
		}

		retained := used
		if replacing {
			retained -= order.rows[0].bytes
		}
		row.bytes = orderedRowBytes(row)
		if row.bytes > sortLimit-retained {
			return &BudgetError{Reason: "sort_memory_bytes", Operator: "sort", Limit: sortLimit, Used: retained, Requested: row.bytes, Work: e.work}
		}
		if limited {
			if err := e.chargeWork(len(order.keys) * bits.Len(uint(order.Len()+1))); err != nil {
				return err
			}
		}
		row.keys, row.inputs = slices.Clone(scratch), slices.Clone(input)
		for i, input := range row.inputs {
			if input.Path != nil {
				row.inputs[i].Path = input.Path.clone()
			}
		}
		used = retained + row.bytes
		if e.profile != nil {
			stats := &e.profile[profileSort]
			stats.peakBytes = max(stats.peakBytes, used)
		}
		switch {
		case replacing:
			order.rows[0] = row
			heap.Fix(&order, 0)
		case limited:
			heap.Push(&order, row)
		default:
			order.rows = append(order.rows, row)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := e.chargeWork(order.Len() * len(order.keys) * bits.Len(uint(order.Len()))); err != nil {
		return err
	}
	slices.SortFunc(order.rows, order.compare)
	outer := e.countScope
	defer func() { e.countScope = outer }()
	for _, row := range order.rows {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		if !row.countRoot.Undefined() {
			e.countScope, err = e.fragmentScope(row.countRoot, plan.FragmentScope().FragmentDepth())
			if err != nil {
				return err
			}
		}
		if err := yield(row.inputs); err != nil {
			return err
		}
	}
	return nil
}

func orderedRowBytes(row orderedRow) int {
	// Reserve room for the rows slice to grow as well as each row's contents.
	size := 2*int(unsafe.Sizeof(row)) + len(row.inputs)*int(unsafe.Sizeof(value{})) + len(row.keys)*int(unsafe.Sizeof(Cell{}))
	for _, key := range row.keys {
		size += len(key.String)
	}
	for _, input := range row.inputs {
		if input.Path == nil {
			size += retainedPayload(input.Cell)
		}
		if input.Path != nil {
			size += int(unsafe.Sizeof(Path{})) + len(input.Path.Reversed) +
				(len(input.Path.Nodes)+len(input.Path.Edges))*int(unsafe.Sizeof(graphid.GraphID{}))
		}
	}
	return size
}

// pageIDs is a bounded heap of the best primary IDs in a plain scan.
// On a legacy (little-endian) layout OFFSET cannot be translated into
// a physical seek. Avoid retaining an entire binding and sort cell per ID.
type pageIDs struct {
	values []uint64
	desc   bool
}

func (p pageIDs) Len() int { return len(p.values) }
func (p pageIDs) Less(i, j int) bool {
	if p.desc {
		return p.values[i] < p.values[j]
	}
	return p.values[i] > p.values[j]
}
func (p pageIDs) Swap(i, j int) { p.values[i], p.values[j] = p.values[j], p.values[i] }
func (p *pageIDs) Push(x any)   { p.values = append(p.values, x.(uint64)) }
func (p *pageIDs) Pop() any {
	i := len(p.values) - 1
	x := p.values[i]
	p.values = p.values[:i]
	return x
}

func (e *execution) readIDPage(plan *query.Plan, keep int64, yield func(bindings) error) error {
	ids := pageIDs{desc: plan.Order()[0].Descending}
	limit := e.db.Config.Query.Effective().SortMaxBytes
	err := e.readRows(plan, func(row bindings) error {
		if err := e.charge(); err != nil {
			return err
		}
		id := row[0].GraphID.Marshall()
		if int64(ids.Len()) < keep {
			if ids.Len() == cap(ids.values) {
				// Include the transient allocation while growing the buffer.
				size := min(int64(max(1, ids.Len()*2)), keep, int64(limit/8-ids.Len()))
				if size <= int64(ids.Len()) {
					return &BudgetError{Reason: "sort_memory_bytes", Operator: "sort", Limit: limit, Used: ids.Len() * 8, Requested: (ids.Len() + 1) * 8, Work: e.work}
				}
				grown := make([]uint64, ids.Len(), int(size))
				copy(grown, ids.values)
				if e.profile != nil {
					e.profile[profileSort].peakBytes = max(e.profile[profileSort].peakBytes, (cap(grown)+cap(ids.values))*8)
				}
				ids.values = grown
			}
			ids.values = append(ids.values, id)
			if int64(ids.Len()) == keep {
				if err := e.chargeWork(ids.Len()); err != nil {
					return err
				}
				heap.Init(&ids)
			}
		} else if ids.desc && id > ids.values[0] || !ids.desc && id < ids.values[0] {
			if err := e.chargeWork(bits.Len(uint(ids.Len()))); err != nil {
				return err
			}
			ids.values[0] = id
			heap.Fix(&ids, 0)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if int64(ids.Len()) <= plan.Offset() {
		return nil
	}
	if err := e.chargeWork(ids.Len() * bits.Len(uint(ids.Len()))); err != nil {
		return err
	}
	slices.Sort(ids.values)
	if ids.desc {
		slices.Reverse(ids.values)
	}
	row := bindings{{Cell: Cell{Type: plan.Source().Type()}}}
	for _, raw := range ids.values {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		id, err := graphid.Unmarshall(raw)
		if err != nil {
			return ErrData
		}
		row[0].GraphID = id
		if err := yield(row); err != nil {
			return err
		}
	}
	return nil
}
