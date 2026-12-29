// Package queryexec executes validated plans on transaction-bound repositories.
package queryexec

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

const (
	QUERY_TIMEOUT    = config.DefaultQueryTimeoutMS * time.Millisecond
	MAX_RESULT_BYTES = config.DEFAULT_QUERY_RESULT_BYTES
	maxWork          = config.DefaultQueryWorkBudget
)

var (
	ErrData         = errors.New("invalid query data")
	ErrBudget       = errors.New("query budget exhausted")
	errLimitReached = errors.New("query limit reached")
)

// BudgetError provides the measured values at the point where a budget was exhausted.
type BudgetError struct {
	Reason                 string
	Operator               string
	Limit, Used, Requested int
	Work, Rows             int
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("%s: %s (%d used, %d requested, limit %d)", ErrBudget, e.Reason, e.Used, e.Requested, e.Limit)
}

func (e *BudgetError) Unwrap() error { return ErrBudget }

type Cell struct {
	List       []Cell
	Type       query.ValueType
	GraphID    graphid.GraphID
	Int64      int64
	Bool       bool
	Float64    float64
	String     string
	Null       bool
	Path       *Path
	Properties *Properties
	Entity     *EntityLinks
}

type Properties struct {
	Values map[string]Cell
	bytes  int
}

type Path struct {
	Cost     int64
	Nodes    []graphid.GraphID
	Edges    []graphid.GraphID
	Reversed []bool // aligned with Edges, true for a step against the stored direction
}

type Result struct {
	Columns []string
	Rows    [][]Cell
}

type value struct {
	chain    *fragmentChain
	memberOf graphid.GraphID
	Cell
	parent           graphid.GraphID
	depth            int64
	memberCount      int64
	countKnown       bool
	attributeHead    *graphid.GraphID
	memberProperties *memberProjection
}

type bindings []value

type execution struct {
	nestingBytes    int
	mergeLookup     *mergeLookup
	indexes         *propertyIndexes
	view            *visibility
	guard           *writeGuard
	activeTypeIDs   map[uint64]bool
	lastAssignments typeAssignments
	outer           []bindings
	subqueries      map[*query.Expr]value
	subqueryBytes   int
	countRoot       graphid.GraphID
	constraintIDs   map[graphid.GraphID]struct{}
	profile         *queryProfile
	transitive      transitiveScope
	countScope      *repo.FragmentMembership
	writePlan       *query.WritePlan
	writeRow        int
	ctx             context.Context
	db              *database.MetagraphDb
	work            int
	workBudget      int

	// Данные для повторного чтения действуют в пределах одного снимка.
	readOnly      bool
	memberProbes  map[graphid.GraphID]*memberProbe
	lastAttribute attributeRead
}

func ExecutePlan(ctx context.Context, db *database.MetagraphDb, plan *query.Plan) (Result, error) {
	return ExecutePlanChecked(ctx, db, plan, nil)
}

// ExecutePlanChecked checks the complete result before committing a write.
// The callback must only prepare or validate the result, since commit can still fail.
func ExecutePlanChecked(ctx context.Context, db *database.MetagraphDb, plan *query.Plan, check func(Result) error) (Result, error) {
	return executeChecked(ctx, db, plan, check, nil)
}

// ExecuteReadRows passes only final rows of one read branch to a synchronous
// consumer. The consumer must discard all accumulated rows on any error.
func ExecuteReadRows(ctx context.Context, db *database.MetagraphDb, plan *query.Plan, emit func([]Cell) error) error {
	if plan == nil || plan.Write() != nil || plan.IsProfile() || len(plan.Sets()) != 0 || emit == nil {
		return errors.New("expected a single read branch")
	}
	_, err := executeChecked(ctx, db, plan, nil, emit)
	return err
}

func executeChecked(ctx context.Context, db *database.MetagraphDb, plan *query.Plan, check func(Result) error, emit func([]Cell) error) (Result, error) {
	if plan == nil || (plan.Source() == nil && plan.Write() == nil) || plan.IsExplain() {
		return Result{}, errors.New("a validated execution plan is required")
	}
	limits := db.Config.Query.Effective()
	ctx, cancel := context.WithTimeout(ctx, limits.Timeout())
	defer cancel()
	if plan.Write() != nil {
		return executeWritePlan(ctx, db, plan, check)
	}
	var result Result
	exec := execution{ctx: ctx, readOnly: true, workBudget: limits.WorkBudget}
	err := exec.projectRead(plan, db, func(snapshot *database.MetagraphDb, v *visibility) error {
		if plan.CatalogResolved() {
			c, err := loadCatalog(snapshot)
			if err != nil {
				return err
			}
			if c.Version != plan.CatalogVersion() {
				return ErrCatalogChanged
			}
		}
		exec.db, exec.view = snapshot, v
		var err error
		if emit != nil {
			result, err = exec.executeBranchTo(plan, emit)
		} else if plan.IsProfile() {
			result, err = exec.executeProfile(plan)
		} else {
			result, err = exec.execute(plan)
		}
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return Result{}, err
	}
	if check != nil {
		if err := check(result); err != nil {
			return Result{}, err
		}
	}
	return result, nil
}

func (e *execution) resultLimit() int {
	return e.db.Config.System.QueryResultBytes()
}

func (e *execution) charge() error {
	return e.chargeWork(1)
}

func (e *execution) chargeWork(count int) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	limit := e.workBudget
	if limit == 0 {
		limit = maxWork
	}
	if count > limit-e.work {
		// Resolve the operation only for a rejection.
		pc, _, _, _ := runtime.Caller(1)
		caller := runtime.FuncForPC(pc)
		if caller != nil && caller.Name() == "metagraph-db/lib/db/queryexec.(*execution).charge" {
			pc, _, _, _ = runtime.Caller(2)
			caller = runtime.FuncForPC(pc)
		}
		var operator string
		if caller != nil {
			operator = caller.Name()
		}
		return &BudgetError{Reason: "work_budget", Operator: operator, Limit: limit, Used: e.work, Requested: count, Work: e.work}
	}
	e.work += count
	return nil
}

func (e *execution) executeBranch(plan *query.Plan) (Result, error) {
	return e.executeBranchTo(plan, nil)
}

func (e *execution) executeBranchTo(plan *query.Plan, emit func([]Cell) error) (Result, error) {
	columns := plan.Columns()
	result := Result{Columns: make([]string, len(columns))}
	for i, c := range columns {
		result.Columns[i] = c.Name
	}
	limit, limited := plan.Limit()
	if limited && limit == 0 {
		return result, nil
	}
	if plan.Aggregate() || plan.DistinctRows() {
		return e.aggregate(plan, columns, result, emit)
	}
	// The wire encoding uses at least two bytes per row and four per cell.
	// This lower bound avoids allocating obviously oversized results.
	count := 0
	minRowBytes := 2 + 4*len(columns)
	resultBytes := 0
	resultLimit := e.resultLimit()
	tooLarge := func(rowBytes int) error {
		return &BudgetError{Reason: "response_projection_bytes", Operator: "project", Limit: resultLimit, Used: resultBytes, Requested: rowBytes, Work: e.work, Rows: count}
	}
	offset := plan.Offset()
	group := e.groupAttributes(columns)
	project := func(binding bindings) error {
		if offset > 0 {
			offset--
			return nil
		}
		rowBytes := minRowBytes
		if rowBytes > resultLimit-resultBytes {
			return tooLarge(rowBytes)
		}
		if group != nil {
			owner := &binding[group.slot]
			if !owner.Null && owner.memberProperties == nil {
				props, err := e.loadAttributeGroup(group, *owner, resultLimit-resultBytes-rowBytes, tooLarge, rowBytes)
				if err != nil {
					return err
				}
				// Bindings may be reused for the next record. Keep this cache
				// scoped to this projection only.
				owner.memberProperties = props
				defer func() { owner.memberProperties = nil }()
			}
		}
		row := make([]Cell, len(columns))
		var sourcePath, retainedPath *Path
		for i, c := range columns {
			v, err := e.projectCell(plan, c.Expr, binding)
			if err != nil {
				return err
			}
			rowBytes += v.payloadBytes()
			if rowBytes > resultLimit-resultBytes {
				return tooLarge(rowBytes)
			}
			if v.Path != nil {
				// A canonical ID such as node-1:1 takes at least eight bytes,
				// plus its protobuf tag and length.
				rowBytes += v.Path.minBytes()
				if rowBytes > resultLimit-resultBytes {
					return tooLarge(rowBytes)
				}
				if sourcePath != v.Path {
					sourcePath = v.Path
					retainedPath = v.Path.clone()
				}
				v.Path = retainedPath
			}
			row[i] = v
		}
		resultBytes += rowBytes
		if emit != nil {
			if err := emit(row); err != nil {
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
	var err error
	if kind, after, ordered := plan.OrderedEntityScan(); ordered && e.db.HasOrderedEntityKeys() {
		err = e.scanOrderedEntities(plan, kind, after, project)
	} else if plan.HasOrder() {
		err = e.readOrderedRows(plan, project)
	} else {
		err = e.readRows(plan, project)
	}
	if err == errLimitReached {
		err = nil
	}
	var budget *BudgetError
	if errors.As(err, &budget) {
		budget.Rows = count
	}
	return result, err
}

func (e *execution) readRows(plan *query.Plan, yield func(bindings) error) error {
	if e.profile != nil {
		defer e.measure(profileRead)()
		yield = e.countOutput(profileRead, yield)
	}
	yield = e.pipeline(plan, yield)
	if plan.WithInput() != nil {
		return e.readWith(plan, yield)
	}
	if used, err := e.indexedRows(plan, yield); used {
		return err
	}
	if filter, ok := plan.AttributeScan(); ok {
		return e.scanAttributes(plan.Source(), filter, yield)
	}
	match, graphMatch := plan.Match()
	var opts matchOptions
	if graphMatch {
		opts = matchOptionsFor(plan)
	}
	fragmentRows := plan.FragmentRows()
	var member, intersection *query.Expr
	var propertyColumns []query.Column
	if e.readOnly {
		member, intersection = plan.MemberSeek(), plan.MemberIntersection()
		if plan.BatchMemberProperties() {
			propertyColumns = plan.Columns()
		}
	}
	var seen map[graphid.GraphID]bool
	var distinctLimit int
	if plan.NeedsTargetDistinct() {
		seen = make(map[graphid.GraphID]bool)
		distinctLimit = e.db.Config.Query.Effective().SortMaxBytes
	}
	emit := func(row bindings, scope *repo.FragmentMembership) error {
		outer := e.countScope
		e.countScope = scope
		defer func() { e.countScope = outer }()
		pass, err := e.accepts(plan.AfterMatch(), row, scope)
		if err != nil || !pass {
			return err
		}
		if seen != nil {
			id := row[1].GraphID
			if seen[id] {
				return nil
			}
			const bytesPerID = 48
			if len(seen) >= distinctLimit/bytesPerID {
				return &BudgetError{Reason: "sort_memory_bytes", Operator: "distinct_targets", Limit: distinctLimit, Used: len(seen) * bytesPerID, Requested: bytesPerID, Work: e.work}
			}
			seen[id] = true
		}
		return yield(row)
	}
	// COUNT(*) consumes the binding synchronously without retaining it.
	var scratch bindings
	if plan.Aggregate() && !graphMatch && fragmentRows == nil && !plan.HasStages() && len(plan.GroupBy()) == 0 && plan.Having() == nil && len(plan.ExtraAggregates()) == 0 {
		cols := plan.Columns()
		if len(cols) == 1 && cols[0].Expr.Kind() == query.OP_COUNT && cols[0].Expr.Input() == nil {
			scratch = make(bindings, 1)
		}
	}
	return e.stream(plan.Source(), nil, func(source value) error {
		initial := scratch
		if initial == nil {
			initial = bindings{source}
		} else {
			initial[0] = source
		}
		pass, err := e.accepts(plan.BeforeMatch(), initial, nil)
		if err != nil || !pass {
			return err
		}
		if graphMatch {
			return e.matchRows(source, plan.FragmentScope(), match, opts, emit)
		}
		if fragmentRows == nil {
			return emit(initial, nil)
		}
		row := bindings{source, {}}
		indexed := func(id graphid.GraphID) error {
			row[1] = value{Cell: Cell{Type: query.TYPE_MEMBER, GraphID: id}}
			return yield(row)
		}
		if member != nil {
			return e.seekFragmentMember(fragmentRows.Input(), row, member.GraphID(), indexed)
		}
		if intersection != nil {
			return e.intersectFragmentMembers(fragmentRows.Input(), intersection, row, indexed)
		}
		if propertyColumns != nil {
			return e.readFragmentMemberProperties(fragmentRows.Input(), row, propertyColumns, func(found value) error {
				row[1] = found
				return yield(row)
			})
		}
		return e.stream(fragmentRows, row, func(found value) error {
			row[1] = found
			return emit(row, nil)
		})
	})
}

func (e *execution) scalar(expr *query.Expr, binding bindings) (value, error) {
	switch expr.Kind() {
	case query.OP_PARAMETER, query.OP_ID_LITERAL:
		return value{Cell: Cell{Type: expr.Type(), GraphID: expr.GraphID()}}, nil
	case query.OP_OUTER:
		return e.scalar(expr.Input(), e.outer[len(e.outer)-expr.BindingIndex()])
	case query.OP_SUBQUERY:
		return e.evalSubquery(expr, binding)
	case query.OP_LAMBDA:
		return e.evalLambda(expr, binding)
	case query.OP_COLLECTION:
		return e.collection(expr, binding)
	case query.OP_COMPUTE:
		return e.compute(expr, binding)
	case query.OP_SCALAR_VALUE:
		return value{Cell: scalarCell(expr.Scalar())}, nil
	case query.OP_ROW_FIELD:
		v := e.writePlan.Input(e.writeRow, query.InputOperand{FromRow: true, RowColumn: expr.BindingIndex()})
		return value{Cell: scalarCell(v)}, nil
	case query.OP_BINDING:
		return binding[expr.BindingIndex()], nil
	case query.OP_COUNT_MATCH:
		return e.countMatches(expr.CountMatch(), binding)
	case query.OP_FRAGMENT_FUNCTION:
		return e.fragmentFunction(expr, binding)
	case query.OP_SIZE:
		return e.size(expr.Input(), binding)
	}
	input, err := e.scalar(expr.Input(), binding)
	if err != nil {
		return value{}, err
	}
	if input.Null {
		return value{Cell: Cell{Type: expr.Type(), Null: true}}, nil
	}
	switch expr.Kind() {
	case query.OP_TYPES:
		return e.entityTypeNames(expr, input)
	case query.OP_CAST:
		v, err := expr.Cast(input.scalarValue())
		return value{Cell: scalarCell(v)}, err
	case query.OP_PATH_FUNC:
		return e.pathFunction(expr.Name(), input)
	case query.OP_SEEK, query.OP_SEEK_NODE, query.OP_SEEK_EDGE:
		return e.seek(input.GraphID, expr.Type())
	case query.OP_MAP_FIELD:
		if input.Properties != nil {
			if c, ok := input.Properties.Values[expr.Name()]; ok {
				return value{Cell: c}, nil
			}
		}
		return value{Cell: Cell{Null: true, Type: query.TYPE_NULL}}, nil
	case query.OP_ATTRIBUTE:
		if input.memberProperties != nil {
			if input.memberProperties.single.Type != 0 {
				return value{Cell: input.memberProperties.single}, nil
			}
			if property, ok := input.memberProperties.Values[expr.Name()]; ok {
				return value{Cell: property}, nil
			}
			return value{Cell: Cell{Type: query.TYPE_ATTRIBUTE_VALUE, Null: true}}, nil
		}
		if input.attributeHead != nil {
			return e.loadAttribute(input.GraphID, expr.Name(), true, input.attributeHead)
		}
		return e.readAttribute(input.GraphID, expr.Name(), true)
	case query.OP_ENTITY_FIELD:
		return e.readEntityField(input.GraphID, expr.Name())
	case query.OP_PROPERTIES:
		if input.memberProperties != nil {
			return value{Cell: Cell{Type: query.TYPE_PROPERTIES, Properties: &input.memberProperties.Properties}}, nil
		}
		return e.readProperties(input.GraphID)
	case query.OP_FIELD_ID:
		return value{Cell: Cell{Type: query.TYPE_GRAPH_ID, GraphID: input.GraphID}}, nil
	case query.OP_FIELD_FRAGMENT:
		input.Type = query.TYPE_FRAGMENT
		return input, nil
	case query.OP_FIELD_DEPTH:
		return value{Cell: Cell{Type: query.TYPE_INTEGER, Int64: input.depth}}, nil
	default:
		return value{}, fmt.Errorf("unexpected scalar operator %v", expr.Kind())
	}
}

func (e *execution) seek(id graphid.GraphID, resultType query.ValueType) (value, error) {
	if err := e.charge(); err != nil {
		return value{}, err
	}
	var err error
	switch resultType {
	case query.TYPE_NODE:
		if id.EntityType != graphid.ENTITY_TYPE_NODE {
			return value{}, fmt.Errorf("%w: expected a node ID", ErrData)
		}
		_, err = e.db.NodeRepo.GetByID(id)
	case query.TYPE_EDGE:
		if id.EntityType != graphid.ENTITY_TYPE_EDGE {
			return value{}, fmt.Errorf("%w: expected an edge ID", ErrData)
		}
		_, err = e.db.EdgeRepo.GetByID(id)
	default:
		if id.EntityType != graphid.ENTITY_TYPE_FRAGMENT {
			return value{}, fmt.Errorf("%w: expected a fragment ID", ErrData)
		}
		_, err = e.db.FragmentRepo.GetByID(id)
	}
	if err != nil {
		var missing repo.ErrEntityNotFound
		if errors.As(err, &missing) {
			return value{Cell: Cell{Type: resultType, Null: true}}, nil
		}
		return value{}, classifyReadError(err)
	}
	return value{Cell: Cell{Type: resultType, GraphID: id}}, nil
}

func classifyReadError(err error) error {
	if errors.Is(err, storage.ErrAttributeRecordLimit) {
		return fmt.Errorf("%w: %w", ErrBudget, err)
	}
	if errors.Is(err, repo.ErrInvalidData) || errors.Is(err, storage.ErrInvalidMemberIndex) {
		return fmt.Errorf("%w: %w", ErrData, err)
	}
	return err
}

func (e *execution) size(input *query.Expr, binding bindings) (value, error) {
	result := value{Cell: Cell{Type: query.TYPE_INTEGER}}
	if input.Kind() == query.OP_MEMBERS {
		fragment, err := e.scalar(input.Input(), binding)
		if err != nil || fragment.Null {
			return result, err
		}
		if fragment.countKnown {
			result.Int64 = fragment.memberCount
			return result, nil
		}
		// A count measures the direct inclusions in the snapshot. VisitMembers
		// validates the index without loading its target records.
		err = e.db.FragmentRepo.VisitMembers(fragment.GraphID, func(graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			result.Int64++
			return nil
		})
		return result, classifyReadError(err)
	}
	err := e.stream(input, binding, func(value) error {
		result.Int64++
		return nil
	})
	return result, err
}

func (e *execution) stream(expr *query.Expr, binding bindings, yield func(value) error) error {
	if e.profile != nil {
		defer e.measure(profileSource)()
		next := yield
		yield = func(v value) error { e.profile[profileSource].rows++; return next(v) }
	}
	switch expr.Kind() {
	case query.OP_VIEW:
		if err := e.charge(); err != nil {
			return err
		}
		view := expr.ViewPlan()
		cols := view.Columns()
		accept := func(row []Cell) error {
			if err := e.charge(); err != nil {
				return err
			}
			m := &Properties{Values: make(map[string]Cell, len(row))}
			for i, v := range row {
				name := cols[i].Name
				m.Values[name] = v
				m.bytes += 4 + len(name) + v.payloadBytes()
			}
			return yield(value{Cell: Cell{Type: query.TYPE_PROPERTIES, Properties: m}})
		}
		if streamIDView(view) {
			// Do not let the inner LIMIT handler swallow an outer stop signal.
			stopped := errors.New("view consumer finished")
			_, err := e.executeBranchTo(view, func(row []Cell) error {
				err := accept(row)
				if err == errLimitReached {
					return stopped
				}
				return err
			})
			if err == stopped {
				return errLimitReached
			}
			return err
		}
		rows, err := e.execute(view)
		if err != nil {
			return err
		}
		for _, row := range rows.Rows {
			if err := accept(row); err != nil {
				return err
			}
		}
		return nil
	case query.OP_SCAN_METAGRAPH:
		for _, kind := range []graphid.EntityType{graphid.ENTITY_TYPE_NODE, graphid.ENTITY_TYPE_EDGE, graphid.ENTITY_TYPE_FRAGMENT} {
			err := e.db.VisitQueryEntities(kind, func(id graphid.GraphID) error {
				if err := e.charge(); err != nil {
					return err
				}
				return yield(value{Cell: Cell{Type: query.TYPE_ENTITY, GraphID: id}})
			})
			if err != nil {
				return classifyReadError(err)
			}
		}
		return nil
	case query.OP_FRAGMENT_STREAM:
		return e.fragmentStream(expr, binding, yield)
	case query.OP_SCAN_NODES, query.OP_SCAN_EDGES, query.OP_SCAN_FRAGMENTS:
		kind := graphid.ENTITY_TYPE_NODE
		if expr.Kind() == query.OP_SCAN_EDGES {
			kind = graphid.ENTITY_TYPE_EDGE
		} else if expr.Kind() == query.OP_SCAN_FRAGMENTS {
			kind = graphid.ENTITY_TYPE_FRAGMENT
		}
		return classifyReadError(e.db.VisitQueryEntities(kind, func(id graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			return yield(value{Cell: Cell{Type: expr.Type(), GraphID: id}})
		}))
	case query.OP_SEEK_ENTITIES:
		for _, id := range expr.GraphIDs() {
			typ := query.TYPE_NODE
			switch id.EntityType {
			case graphid.ENTITY_TYPE_EDGE:
				typ = query.TYPE_EDGE
			case graphid.ENTITY_TYPE_FRAGMENT:
				typ = query.TYPE_FRAGMENT
			}
			v, err := e.seek(id, typ)
			if err != nil {
				return err
			}
			if !v.Null {
				if err := yield(v); err != nil {
					return err
				}
			}
		}
		return nil
	case query.OP_MEMBERS, query.OP_NODE_MEMBERS, query.OP_EDGE_MEMBERS, query.OP_OCCURRENCES, query.OP_NESTED_FRAGMENTS, query.OP_CONTAINING_DIRECT, query.OP_CONTAINING_TRANSITIVE:
		f, err := e.scalar(expr.Input(), binding)
		if err != nil || f.Null {
			return err
		}
		switch expr.Kind() {
		case query.OP_OCCURRENCES, query.OP_NESTED_FRAGMENTS:
			return e.hierarchy(f.GraphID, expr.Kind() == query.OP_NESTED_FRAGMENTS, expr.FragmentDepth(), yield)
		case query.OP_CONTAINING_DIRECT, query.OP_CONTAINING_TRANSITIVE:
			return e.containingFragments(f.GraphID, expr.Kind() == query.OP_CONTAINING_TRANSITIVE, expr.FragmentDepth(), yield)
		}
		return e.fragmentMemberBatches(f.GraphID, func(kind graphid.EntityType, batch []uint64) error {
			typ := query.TYPE_MEMBER
			switch expr.Kind() {
			case query.OP_NODE_MEMBERS:
				if kind != graphid.ENTITY_TYPE_NODE {
					return nil
				}
				typ = query.TYPE_NODE
			case query.OP_EDGE_MEMBERS:
				if kind != graphid.ENTITY_TYPE_EDGE {
					return nil
				}
				typ = query.TYPE_EDGE
			}
			return e.readMemberIDs(kind, batch, func(id graphid.GraphID) error {
				return yield(value{Cell: Cell{Type: typ, GraphID: id}, memberOf: f.GraphID})
			})
		})
	default:
		v, err := e.scalar(expr, binding)
		if err != nil || v.Null {
			return err
		}
		return yield(v)
	}
}

// Limit early termination to plain identity projections. Blocking operators,
// expressions and stored calls retain their full evaluation and error order.
func streamIDView(p *query.Plan) bool {
	if p.HasStages() || p.WithInput() != nil || len(p.Sets()) > 0 || p.Aggregate() || p.DistinctRows() || p.HasOrder() || p.BeforeMatch() != nil || p.FragmentRows() != nil {
		return false
	}
	if _, ok := p.Match(); ok {
		return false
	}
	if kind := p.Source().Kind(); kind != query.OP_SCAN_NODES && kind != query.OP_SCAN_EDGES {
		return false
	}
	for _, col := range p.Columns() {
		if col.Expr.Kind() != query.OP_FIELD_ID || col.Expr.Input() == nil || col.Expr.Input().Kind() != query.OP_BINDING || col.Expr.Input().BindingIndex() != 0 {
			return false
		}
	}
	return true
}
