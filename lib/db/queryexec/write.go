package queryexec

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

var (
	ErrWriteTarget  = errors.New("write target not found")
	ErrPrecondition = errors.New("graph write precondition failed")
)

type WriteError struct {
	Row    int
	Offset int
	Op     string
	Err    error
}

func (e *WriteError) Error() string {
	return e.Location() + ": " + e.Err.Error()
}

func (e *WriteError) Unwrap() error { return e.Err }

func (e *WriteError) Location() string {
	if e.Offset >= 0 {
		return fmt.Sprintf("строка %d, позиция %d, %s", e.Row, e.Offset+1, e.Op)
	}
	return fmt.Sprintf("строка %d, %s", e.Row, e.Op)
}

func executeWritePlan(ctx context.Context, db *database.MetagraphDb, plan *query.Plan, check func(Result) error) (Result, error) {
	columns := plan.Columns()
	result := Result{Columns: make([]string, len(columns))}
	for i, col := range columns {
		result.Columns[i] = col.Name
	}
	write := plan.Write()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if write.RowCount() == 0 {
		if check != nil {
			if err := check(result); err != nil {
				return Result{}, err
			}
		}
		return result, ctx.Err()
	}
	// Replay only a validated write plan, before its response callback.
	// Keep the work and time budgets across retries. A new batch, bindings
	// and result are required on every attempt.
	targets := writeTargets(write)
	const maxAttempts = 8
	work := 0
	for attempt := 1; ; attempt++ {
		result.Rows = nil
		checked := false
		err := db.WithStorageRequest(ctx, true, func(batch *database.MetagraphDb) error {
			exec := execution{ctx: ctx, db: batch, work: work, workBudget: db.Config.Query.Effective().WorkBudget}
			defer func() { work = exec.work }()
			constraints, err := exec.lockConstraints(plan)
			if err != nil {
				return err
			}
			if len(constraints) > 0 {
				exec.constraintIDs = make(map[graphid.GraphID]struct{})
			}
			batch.GuardQueryWrite(exec.charge)
			if len(targets) > 0 {
				if err := exec.chargeWork(len(targets)); err != nil {
					return err
				}
				tx, txCtx := batch.Tx(ctx)
				for _, target := range targets {
					lock := tx.RLock
					if target.exclusive {
						lock = tx.WLock
					}
					if err := lock(target.id, txCtx); err != nil {
						return err
					}
				}
			}
			if err := exec.startGuard(); err != nil {
				return err
			}
			if err := exec.runWriteRows(plan, columns, &result); err != nil {
				return err
			}
			if err := exec.finishGuard(); err != nil {
				return err
			}
			if err := exec.validateConstraints(constraints); err != nil {
				return err
			}
			if exec.indexes != nil {
				batch.PropertyIndexStore().IndexesSynchronized()
			}
			if check != nil {
				checked = true
				return check(result)
			}
			return nil
		})
		if err == nil {
			return result, nil
		}
		var conflict *storage.ConflictError
		if checked || attempt >= maxAttempts || !errors.As(err, &conflict) {
			return Result{}, classifyReadError(err)
		}
		if err := conflict.Wait(ctx); err != nil {
			return Result{}, err
		}
	}
}

type writeTarget struct {
	id        graphid.GraphID
	exclusive bool
}

// Reserve known mutation targets in the same order across all rows before
// LET reads can take shared locks. The order of actual effects and RETURN
// rows stays unchanged. Created IDs and cascades acquire locks as discovered.
func writeTargets(plan *query.WritePlan) []writeTarget {
	aliases := make([]query.EntityRef, plan.SlotCount())
	modes := make(map[graphid.GraphID]bool)
	for _, step := range plan.Steps() {
		if step.Op == query.WRITE_BIND {
			aliases[step.OutSlot] = step.Target
			continue
		}
		// Edges and memberships change indexes only. Keep the owner alive,
		// upgrading upfront if any other step also mutates its record.
		exclusive := step.Op != query.WRITE_CREATE_EDGE && step.Op != query.WRITE_ADD_MEMBERSHIP && step.Op != query.WRITE_REMOVE_MEMBERSHIP
		for index, ref := range []query.EntityRef{step.Target, step.Other, step.End} {
			// A first inclusion can assign a fragment to this owner.
			lockWrite := exclusive || step.ByOwner && index == 1 && step.Op == query.WRITE_ADD_MEMBERSHIP
			if ref.Kind == 0 {
				continue
			}
			if ref.Slot >= 0 {
				ref = aliases[ref.Slot]
				if ref.Kind == 0 {
					// The identifier is allocated by CREATE during execution.
					continue
				}
			}
			if !ref.ID.FromRow {
				id := ref.ID.Value.GraphID
				modes[id] = lockWrite || modes[id]
				continue
			}
			for row := 0; row < plan.RowCount(); row++ {
				id := plan.Input(row, ref.ID).GraphID
				modes[id] = lockWrite || modes[id]
			}
		}
		for _, id := range step.MemberIDs() {
			if _, ok := modes[id]; !ok {
				modes[id] = false
			}
		}
	}
	targets := make([]writeTarget, 0, len(modes))
	for id, exclusive := range modes {
		targets = append(targets, writeTarget{id, exclusive})
	}
	slices.SortFunc(targets, func(a, b writeTarget) int { return cmp.Compare(a.id.Marshall(), b.id.Marshall()) })
	return targets
}

func (e *execution) runWriteRows(queryPlan *query.Plan, columns []query.Column, result *Result) error {
	plan := queryPlan.Write()
	e.writePlan = plan
	steps := plan.Steps()
	slots := make(bindings, plan.SlotCount())
	bytes := 0
	resultLimit := e.resultLimit()
	q := e.db.Config.Query.Effective()
	e.prepareMergeLookup(steps, plan.RowCount(), q.SortMaxBytes)
	budget := writeBudget{maxSteps: min(plan.StepLimit(), q.WriteMaxSteps), maxRows: min(plan.RowLimit(), q.WriteMaxRows)}
	split := len(steps)
	for i, step := range steps {
		if step.Op == query.WRITE_MATCH {
			split = i
			break
		}
	}
	for row := 0; row < plan.RowCount(); row++ {
		e.writeRow = row
		run := func(commands []query.WriteStep) error {
			var attrs attributeBatch
			for _, step := range commands {
				if err := e.performWrite(plan, row, slots, step, &attrs, &budget); err != nil {
					return &WriteError{Row: row + 1, Offset: step.Offset, Op: step.Op.String(), Err: err}
				}
			}
			return nil
		}
		if err := run(steps[:split]); err != nil {
			return err
		}
		projectRow := func() error {
			if len(columns) == 0 {
				return nil
			}
			cells := make([]Cell, len(columns))
			for i, column := range columns {
				cell, err := e.projectCell(queryPlan, column.Expr, slots)
				if err != nil {
					return &WriteError{Row: row + 1, Offset: -1, Op: "RETURN", Err: err}
				}
				// A conservative lower bound avoids keeping unbounded projections.
				// The transport checks the exact envelope before commit.
				cellBytes := 4 + cell.payloadBytes()
				if cellBytes > resultLimit-bytes {
					budget := &BudgetError{Reason: "response_projection_bytes", Operator: "write_return", Limit: resultLimit, Used: bytes, Requested: cellBytes, Work: e.work, Rows: len(result.Rows)}
					return &WriteError{Row: row + 1, Offset: -1, Op: "RETURN", Err: budget}
				}
				bytes += cellBytes
				cells[i] = cell
			}
			result.Rows = append(result.Rows, cells)
			return nil
		}
		project := func() error {
			if len(columns) == 0 {
				return nil
			}
			return e.projected(projectRow)
		}
		if split == len(steps) {
			if err := project(); err != nil {
				return err
			}
			continue
		}
		match := steps[split]
		ids, err := e.selectWriteIDs(match.Selection, slots, &budget, true)
		if err != nil {
			return &WriteError{Row: row + 1, Offset: match.Offset, Op: match.Op.String(), Err: err}
		}
		for _, id := range ids {
			slots[match.OutSlot] = writeBinding(id)
			if err := run(steps[split+1:]); err != nil {
				return err
			}
		}
		if len(columns) > 0 && len(ids) > 0 {
			// All selected writes have completed. RETURN shares one immutable
			// projection for this batch of targets.
			if err := e.projected(func() error {
				for _, id := range ids {
					slots[match.OutSlot] = writeBinding(id)
					if err := projectRow(); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// An attribute chain can be reused only for consecutive assignments to
// one owner within the current row. CREATE and LET already have that owner.
type attributeBatch struct {
	owner  entities.MetaEntity
	writer *database.AttributeWriter
}

func (e *execution) performWrite(plan *query.WritePlan, row int, slots bindings, step query.WriteStep, attrs *attributeBatch, budget *writeBudget) error {
	if step.Op != query.WRITE_SET_ATTRIBUTE {
		*attrs = attributeBatch{}
	}
	if err := e.charge(); err != nil {
		return err
	}
	if step.Op != query.WRITE_BIND {
		if err := budget.step(e); err != nil {
			return err
		}
	}
	resolve := func(ref query.EntityRef) graphid.GraphID {
		if ref.Slot >= 0 {
			return slots[ref.Slot].GraphID
		}
		return plan.Input(row, ref.ID).GraphID
	}
	store := func(id graphid.GraphID) {
		slots[step.OutSlot] = writeBinding(id)
		if step.Op != query.WRITE_BIND {
			e.markChanged(id)
		}
	}
	if err := e.guardStep(step, resolve); err != nil {
		return err
	}
	switch step.Op {
	case query.WRITE_BIND:
		id := resolve(step.Target)
		if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
			if err := e.requireWriteEntity(id); err != nil {
				return err
			}
		} else {
			owner, err := e.fetchMetaEntity(id)
			if err != nil {
				return writeTargetError(err)
			}
			attrs.owner = owner
		}
		store(id)
	case query.WRITE_CREATE_NODE:
		cmd := commands.CreateNode{}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return err
		}
		attrs.owner = cmd.Result
		store(cmd.Result.GraphId())
		return e.created(cmd.Result.GraphId())
	case query.WRITE_CREATE_EDGE:
		cmd := commands.CreateEdge{NodeFromId: resolve(step.Target), NodeToId: resolve(step.Other)}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return writeTargetError(err)
		}
		attrs.owner = cmd.Result
		store(cmd.Result.GraphId())
		return e.created(cmd.Result.GraphId())
	case query.WRITE_CREATE_FRAGMENT:
		id, err := e.createWriteFragment(resolve(step.Target), step, slots, budget)
		if err != nil {
			return err
		}
		store(id)
	case query.WRITE_REWIRE:
		e.markChanged(resolve(step.Target))
		return e.rewireEdge(resolve(step.Target), resolve(step.Other), resolve(step.End))
	case query.WRITE_COPY:
		id, err := e.copyEntity(resolve(step.Target), step, resolve, budget)
		if err != nil {
			return err
		}
		store(id)
		return e.created(id)
	case query.WRITE_MERGE_NODE, query.WRITE_MERGE_EDGE:
		owner, err := e.mergeEntity(step, slots, resolve, budget)
		if err != nil {
			return err
		}
		attrs.owner = owner
		store(owner.GraphId())
	case query.WRITE_CHECK_TYPE:
		id := resolve(step.Target)
		var applies bool
		err := e.projected(func() error {
			var err error
			applies, err = e.hasEntityType(id, step.EntityType)
			return err
		})
		if err != nil {
			return err
		}
		if !applies {
			return fmt.Errorf("%w: %s не соответствует условию типа %s", ErrPrecondition, id.Text(), step.EntityType.Name)
		}
	case query.WRITE_ADD_TYPE, query.WRITE_REMOVE_TYPE:
		id := resolve(step.Target)
		add := step.Op == query.WRITE_ADD_TYPE
		if err := e.requireWriteEntity(id); err != nil {
			if !add && step.Conditional && errors.Is(err, ErrWriteTarget) {
				return nil
			}
			return err
		}
		assigned, err := e.hasEntityType(id, step.EntityType)
		if err != nil {
			return err
		}
		if assigned == add {
			if step.Conditional {
				return nil
			}
			if add {
				return fmt.Errorf("%w: тип %s уже назначен %s", ErrPrecondition, step.EntityType.Name, id.Text())
			}
			return fmt.Errorf("%w: тип %s не назначен %s", ErrPrecondition, step.EntityType.Name, id.Text())
		}
		e.markChanged(id)
		return e.setEntityType(id, step.EntityType, add)
	case query.WRITE_ADD_MEMBERSHIP, query.WRITE_REMOVE_MEMBERSHIP:
		fragment := resolve(step.Other)
		if step.ByOwner {
			if step.End.Kind != 0 && resolve(step.End) == fragment {
				return fmt.Errorf("%w: MOVE требует другого владельца", ErrPrecondition)
			}
			var err error
			fragment, err = e.membershipFragment(fragment, step.Op == query.WRITE_ADD_MEMBERSHIP, budget)
			if err != nil {
				return err
			}
			if fragment.Undefined() {
				if step.Conditional {
					return nil
				}
				return fmt.Errorf("%w: включение отсутствует", ErrPrecondition)
			}
		}
		if step.Op == query.WRITE_ADD_MEMBERSHIP {
			cmd := commands.AddToFragment{EntityId: resolve(step.Target), FragmentId: fragment}
			err := cmd.Execute(e.db, e.ctx)
			if step.Conditional && (errors.Is(err, repo.ErrNodeAlreadyInFragment) || errors.Is(err, repo.ErrEdgeAlreadyInFragment)) {
				return nil
			}
			return membershipWriteError(err)
		}
		cmd := commands.RemoveFromFragment{EntityId: resolve(step.Target), FragmentId: fragment}
		err := cmd.Execute(e.db, e.ctx)
		if step.Conditional && (errors.Is(err, repo.ErrNodeNotInFragment) || errors.Is(err, repo.ErrEdgeNotInFragment) || errors.Is(writeTargetError(err), ErrWriteTarget)) {
			return nil
		}
		return membershipWriteError(err)
	case query.WRITE_SET_ATTRIBUTE:
		id := resolve(step.Target)
		e.markChanged(id)
		if attrs.owner == nil || attrs.owner.GraphId() != id {
			owner, err := e.fetchMetaEntity(id)
			if step.Conditional && errors.Is(writeTargetError(err), ErrWriteTarget) {
				return nil
			}
			if err != nil {
				return writeTargetError(err)
			}
			*attrs = attributeBatch{owner: owner}
		}
		if attrs.writer == nil {
			attrs.writer = e.db.NewAttributeWriter(attrs.owner)
		}
		kind, value, err := e.writeAttributeValue(step.Value, slots)
		if err != nil {
			return err
		}
		return writeAttributeError(attrs.writer.Set(step.Attribute, kind, value))
	case query.WRITE_REMOVE_ATTRIBUTE:
		id := resolve(step.Target)
		e.markChanged(id)
		if err := e.requireWriteEntity(id); err != nil {
			if step.Conditional && errors.Is(err, ErrWriteTarget) {
				return nil
			}
			return err
		}
		cmd := commands.DeleteAttribute{EntityId: id, DeleteAttributeName: step.Attribute}
		return cmd.Execute(e.db, e.ctx)
	case query.WRITE_DELETE:
		// A cascade may also delete the last owner whose types we read.
		e.lastAssignments = typeAssignments{}
		return e.guardDelete(resolve(step.Target), step.Cascade)
	default:
		return fmt.Errorf("unknown write operation %d", step.Op)
	}
	return nil
}

func writeAttributeError(err error) error {
	if errors.Is(err, database.ErrAttributeTypeChange) {
		return fmt.Errorf("%w: тип существующего атрибута сохраняется", ErrPrecondition)
	}
	return writeTargetError(err)
}

func (e *execution) requireWriteEntity(id graphid.GraphID) error {
	if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
		_, err := e.db.FragmentRepo.GetByID(id)
		return writeTargetError(err)
	}
	_, err := e.fetchMetaEntity(id)
	return writeTargetError(err)
}

func (e *execution) fetchMetaEntity(id graphid.GraphID) (entities.MetaEntity, error) {
	switch id.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		return e.db.Node_FetchById(id, e.ctx)
	case graphid.ENTITY_TYPE_EDGE:
		return e.db.Edge_FetchById(id, e.ctx)
	default:
		return nil, fmt.Errorf("unsupported write entity kind %d", id.EntityType)
	}
}

func (e *execution) deleteEntity(ctx context.Context, id graphid.GraphID, cascade bool) error {
	var cmd commands.Command
	switch id.EntityType {
	case graphid.ENTITY_TYPE_NODE:
		cmd = &commands.DeleteNode{DeleteNodeId: id, WithClearFragment: cascade}
	case graphid.ENTITY_TYPE_EDGE:
		cmd = &commands.DeleteEdge{DeleteEdgeId: id, WithClearFragment: cascade}
	case graphid.ENTITY_TYPE_FRAGMENT:
		cmd = &commands.DeleteFragment{DeleteFragmentId: id, WithClearFragment: cascade}
	default:
		return fmt.Errorf("unsupported delete entity kind %d", id.EntityType)
	}
	err := cmd.Execute(e.db, ctx)
	if errors.Is(err, database.ErrFragmentOwnerInCascade) {
		return fmt.Errorf("%w: каскад достигает владельца фрагмента", ErrPrecondition)
	}
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", ErrData, err)
	}
	return err
}

func writeTargetError(err error) error {
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", ErrWriteTarget, missing)
	}
	return err
}

func membershipWriteError(err error) error {
	if errors.Is(err, repo.ErrNodeAlreadyInFragment) || errors.Is(err, repo.ErrEdgeAlreadyInFragment) ||
		errors.Is(err, repo.ErrNodeNotInFragment) || errors.Is(err, repo.ErrEdgeNotInFragment) {
		return fmt.Errorf("%w: %v", ErrPrecondition, err)
	}
	return writeTargetError(err)
}

type attributeRead struct {
	entity     graphid.GraphID
	name       string
	projection bool
	result     Cell
	work       int
}

func (e *execution) readAttribute(id graphid.GraphID, name string, projection bool) (value, error) {
	if !e.readOnly {
		return e.loadAttribute(id, name, projection, nil)
	}
	cached := &e.lastAttribute
	if cached.work != 0 && cached.entity == id && cached.name == name && cached.projection == projection {
		// Повторное обращение расходует столько же единиц работы, сколько исходное чтение.
		return value{Cell: cached.result}, e.chargeWork(cached.work)
	}
	before := e.work
	result, err := e.loadAttribute(id, name, projection, nil)
	if err == nil {
		*cached = attributeRead{entity: id, name: name, projection: projection, result: result.Cell, work: e.work - before}
	}
	return result, err
}

func (e *execution) loadAttribute(id graphid.GraphID, name string, projection bool, head *graphid.GraphID) (value, error) {
	if e.profile != nil {
		defer e.measure(profileAttribute)()
	}
	result := value{Cell: Cell{Type: query.TYPE_ATTRIBUTE_VALUE, Null: true}}
	if err := e.charge(); err != nil {
		return result, err
	}
	visit := func(attr *entities.Attribute) (bool, error) {
		if err := e.charge(); err != nil {
			return false, err
		}
		if result.Type != query.TYPE_ATTRIBUTE_VALUE || attr.Name != name {
			return true, nil
		}
		cell, err := attributeCell(attr.AttrType, attr.Value)
		if err != nil {
			return false, err
		}
		result.Cell = cell
		if e.profile != nil {
			e.profile[profileAttribute].rows++
		}
		// A projection validates all links, including the part after the selected
		// attribute. A pattern filter only needs the matching field.
		return projection, nil
	}
	var err error
	if head == nil {
		err = e.db.VisitAttributes(id, visit)
	} else {
		err = e.db.VisitAttributesFromHead(id, *head, visit)
	}
	var missing repo.ErrEntityNotFound
	if errors.As(err, &missing) {
		// A WRITE projection may use the slot of an entity it just deleted.
		if projection {
			return result, nil
		}
		return result, fmt.Errorf("%w: %w", ErrData, missing)
	}
	return result, classifyReadError(err)
}
