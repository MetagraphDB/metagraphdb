package queryexec

import (
	"cmp"
	"fmt"
	"slices"

	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	sec "metagraph-db/lib/security"
)

// Dynamic writes cannot know their cardinality at compile time. Count all
// targets and effects across the entire batch, including copies and keys.
type writeBudget struct {
	steps, maxSteps int
	rows, maxRows   int
}

func (b *writeBudget) step(e *execution) error {
	if b.steps >= b.maxSteps {
		return &BudgetError{Reason: "write_max_steps", Operator: "write", Limit: b.maxSteps, Used: b.steps, Requested: 1, Work: e.work}
	}
	b.steps++
	return nil
}

func (b *writeBudget) row(e *execution) error {
	if b.rows >= b.maxRows {
		return &BudgetError{Reason: "write_max_rows", Operator: "match_targets", Limit: b.maxRows, Used: b.rows, Requested: 1, Work: e.work}
	}
	b.rows++
	return nil
}

func writeBinding(id graphid.GraphID) value {
	typ := query.TYPE_NODE
	switch id.EntityType {
	case graphid.ENTITY_TYPE_EDGE:
		typ = query.TYPE_EDGE
	case graphid.ENTITY_TYPE_FRAGMENT:
		typ = query.TYPE_FRAGMENT
	}
	return value{Cell: Cell{GraphID: id, Type: typ}}
}

// Pebble protects a namespace scan and each dependent read until commit.
// Materialize unique targets before mutating any of them. On a lock conflict
// executeWritePlan retries selection on a fresh batch and the remaining budget.
func (e *execution) selectWriteIDs(sel *query.WriteSelection, slots bindings, budget *writeBudget, exclusive bool) ([]graphid.GraphID, error) {
	if e.guard != nil && e.view == nil {
		var ids []graphid.GraphID
		err := e.projected(func() error { var err error; ids, err = e.selectWriteIDs(sel, slots, budget, exclusive); return err })
		return ids, err
	}
	seen := make(map[graphid.GraphID]bool)
	var ids []graphid.GraphID
	visit := func(row bindings) error {
		pass, err := e.accepts(sel.Filter, row, nil)
		if err != nil || !pass {
			return err
		}
		id := row[sel.Target].GraphID
		if seen[id] {
			return nil
		}
		if err := budget.row(e); err != nil {
			return err
		}
		seen[id] = true
		ids = append(ids, id)
		return nil
	}
	expand := func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		row := bindings{writeBinding(id)}
		if sel.Pattern != nil {
			return e.fixedMatches(row, nil, sel.Pattern, visit)
		}
		return visit(row)
	}
	var err error
	if sel.Seed != nil {
		anchor := slots[sel.Seed.Slot]
		start, seekErr := e.seek(anchor.GraphID, anchor.Type)
		if seekErr != nil || start.Null {
			return nil, seekErr
		}
		err = expand(start.GraphID)
	} else {
		err = e.db.VisitQueryEntities(sel.Source, expand)
	}
	if err != nil {
		return nil, classifyReadError(err)
	}
	slices.SortFunc(ids, func(a, b graphid.GraphID) int { return cmp.Compare(a.Marshall(), b.Marshall()) })
	tx, ctx := e.db.Tx(e.ctx)
	lock := tx.RLock
	if exclusive {
		lock = tx.WLock
	}
	for _, id := range ids {
		if err := e.charge(); err != nil {
			return nil, err
		}
		if err := lock(id, ctx); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (e *execution) addWriteMember(fragment, member graphid.GraphID, budget *writeBudget) error {
	if err := budget.step(e); err != nil {
		return err
	}
	if err := e.charge(); err != nil {
		return err
	}
	if !e.check(fragment, "include", "") || !e.check(member, "references", "") {
		return sec.Denied
	}
	add := commands.AddToFragment{EntityId: member, FragmentId: fragment}
	return membershipWriteError(add.Execute(e.db, e.ctx))
}

func (e *execution) createWriteFragment(id graphid.GraphID, step query.WriteStep, slots bindings, budget *writeBudget) (graphid.GraphID, error) {
	var zero graphid.GraphID
	owner, err := e.fetchMetaEntity(id)
	if err != nil {
		return zero, writeTargetError(err)
	}
	if existing := owner.GetAssignedFragmentId(); !existing.Undefined() {
		if step.Conditional {
			f, err := e.db.FragmentRepo.GetByID(existing)
			if err != nil {
				return zero, classifyReadError(err)
			}
			if f.GetAssignedEntityId() != id {
				return zero, ErrData
			}
			return existing, nil
		}
		return zero, fmt.Errorf("%w: %s уже владеет фрагментом", ErrPrecondition, id.Text())
	}
	members := step.MemberIDs()
	if step.Selection != nil {
		members, err = e.selectWriteIDs(step.Selection, slots, budget, false)
		if err != nil {
			return zero, err
		}
	}
	cmd := commands.CreateFragment{AssignToEntity: owner, AssignToEntityId: id}
	if err := cmd.Execute(e.db, e.ctx); err != nil {
		return zero, err
	}
	for _, member := range members {
		if err := e.addWriteMember(cmd.Result.Id, member, budget); err != nil {
			return zero, err
		}
	}
	return cmd.Result.Id, nil
}

// Replacing an edge record in a bound batch removes only its old adjacency
// entries. Graph deletion would also discard properties and memberships.
func (e *execution) rewireEdge(id, from, to graphid.GraphID) error {
	current, err := e.db.EdgeRepo.GetByID(id)
	if err != nil {
		return writeTargetError(err)
	}
	a, err := e.db.Node_FetchById(from, e.ctx)
	if err != nil {
		return writeTargetError(err)
	}
	b, err := e.db.Node_FetchById(to, e.ctx)
	if err != nil {
		return writeTargetError(err)
	}
	next := entities.NewEdge(a, b)
	next.SetGraphId(id)
	next.Directed = current.Directed
	next.SetFirstAttributeId(current.GetFirstAttributeId())
	if assigned := current.GetAssignedFragmentId(); !assigned.Undefined() {
		next.SetAssignedFragment(&entities.Fragment{Id: assigned})
	}
	if err := e.db.EdgeRepo.Delete(id); err != nil {
		return err
	}
	return e.db.EdgeRepo.Set(next)
}

func (e *execution) copyEntity(id graphid.GraphID, step query.WriteStep, resolve func(query.EntityRef) graphid.GraphID, budget *writeBudget) (graphid.GraphID, error) {
	var zero graphid.GraphID
	var owner entities.MetaEntity
	switch id.EntityType {
	case graphid.ENTITY_TYPE_FRAGMENT:
		if err := e.requireWriteEntity(id); err != nil {
			return zero, err
		}
		clone, err := e.createWriteFragment(resolve(step.Other), step, nil, budget)
		if err != nil {
			return zero, err
		}
		err = e.db.FragmentRepo.VisitMembers(id, func(member graphid.GraphID) error {
			return e.addWriteMember(clone, member, budget)
		})
		return clone, err
	case graphid.ENTITY_TYPE_NODE:
		if err := e.requireWriteEntity(id); err != nil {
			return zero, err
		}
		cmd := commands.CreateNode{}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return zero, err
		}
		owner = cmd.Result
	case graphid.ENTITY_TYPE_EDGE:
		edge, err := e.db.EdgeRepo.GetByID(id)
		if err != nil {
			return zero, writeTargetError(err)
		}
		cmd := commands.CreateEdge{NodeFromId: edge.GetFromId(), NodeToId: edge.GetToId()}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return zero, writeTargetError(err)
		}
		owner = cmd.Result
	default:
		return zero, ErrData
	}
	writer := e.db.NewAttributeWriter(owner)
	err := e.db.VisitAttributes(id, func(a *entities.Attribute) (bool, error) {
		if err := budget.step(e); err != nil {
			return false, err
		}
		if err := e.charge(); err != nil {
			return false, err
		}
		if e.guard != nil {
			if !e.check(id, "read_field", a.Name) {
				return true, nil
			}
			t := e.guard.s.Object(owner.GraphId(), nil)
			t.Domain = e.guard.s.Domain
			t.Scope = "owned"
			t.Owner = t.Domain
			if !e.guard.s.Allows(t, "update_field", a.Name) {
				return false, sec.Denied
			}
		}
		return true, writeAttributeError(writer.Set(a.Name, a.AttrType, a.Value))
	})
	return owner.GraphId(), err
}

// MERGE uses transaction-protected candidates. A duplicate is ambiguous and
// fails the block. Other commands remain free to create equal attributes.
func (e *execution) mergeEntity(step query.WriteStep, slots bindings, resolve func(query.EntityRef) graphid.GraphID, budget *writeBudget) (entities.MetaEntity, error) {
	typ, v, err := e.writeAttributeValue(step.Value, slots)
	if err != nil {
		return nil, err
	}
	if typ == entities.AttributeTypeNull {
		return nil, fmt.Errorf("%w: ключ MERGE не может быть NULL", ErrPrecondition)
	}
	key, err := attributeCell(typ, v)
	if err != nil {
		return nil, err
	}
	kind := graphid.ENTITY_TYPE_NODE
	var from, to graphid.GraphID
	if step.Op == query.WRITE_MERGE_EDGE {
		kind = graphid.ENTITY_TYPE_EDGE
		from, to = resolve(step.Target), resolve(step.Other)
		if err := e.requireWriteEntity(from); err != nil {
			return nil, err
		}
		if err := e.requireWriteEntity(to); err != nil {
			return nil, err
		}
	}
	var found graphid.GraphID
	if m := e.mergeLookup; m != nil && kind == graphid.ENTITY_TYPE_EDGE {
		// A scan intentionally skips properties on unrelated endpoints.
		if m.candidates == nil {
			m.from, m.to = from, to
		} else if m.from != from || m.to != to {
			e.mergeLookup = nil
		}
	}
	err = e.visitMergeCandidates(step, kind, key, func(id graphid.GraphID) error {
		if err := e.charge(); err != nil {
			return err
		}
		if !e.check(id, "read_field", step.Attribute) {
			return nil
		}
		if kind == graphid.ENTITY_TYPE_EDGE {
			current, err := e.db.EdgeRepo.GetByID(id)
			if err != nil {
				return err
			}
			if current.GetFromId() != from || current.GetToId() != to {
				return nil
			}
		}
		existing, err := e.readAttribute(id, step.Attribute, true)
		if err != nil {
			return err
		}
		if m := e.mergeLookup; m != nil && m.building {
			e.rememberMergeCandidate(existing.Cell, id)
		}
		if existing.Null || existing.Type != key.Type || compareSortCells(existing.Cell, key) != 0 {
			return nil
		}
		if !found.Undefined() {
			return fmt.Errorf("%w: ключ MERGE соответствует нескольким объектам", ErrPrecondition)
		}
		found = id
		return nil
	})
	if err != nil {
		return nil, classifyReadError(err)
	}
	if !found.Undefined() {
		tx, ctx := e.db.Tx(e.ctx)
		if err := tx.WLock(found, ctx); err != nil {
			return nil, err
		}
		return e.fetchMetaEntity(found)
	}
	if err := budget.step(e); err != nil {
		return nil, err
	}
	var owner entities.MetaEntity
	if kind == graphid.ENTITY_TYPE_NODE {
		cmd := commands.CreateNode{}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return nil, err
		}
		owner = cmd.Result
	} else {
		cmd := commands.CreateEdge{NodeFromId: from, NodeToId: to}
		if err := cmd.Execute(e.db, e.ctx); err != nil {
			return nil, writeTargetError(err)
		}
		owner = cmd.Result
	}
	if err := e.created(owner.GraphId()); err != nil {
		return nil, err
	}
	if e.guard != nil {
		id := owner.GraphId()
		e.guard.initial[id] = append(e.guard.initial[id], step.Attribute)
	}
	if err := e.db.NewAttributeWriter(owner).Set(step.Attribute, typ, v); err != nil {
		return nil, writeAttributeError(err)
	}
	e.rememberMergeCandidate(key, owner.GraphId())
	return owner, nil
}

// Resolve the owner's structure only after guardStep has checked expand,
// include/exclude and member access. The owner record is locked through
// commit, including the first assignment of a fragment.
func (e *execution) membershipFragment(id gid, add bool, budget *writeBudget) (gid, error) {
	owner, err := e.fetchMetaEntity(id)
	if err != nil {
		return gid{}, writeTargetError(err)
	}
	if f := owner.GetAssignedFragmentId(); !f.Undefined() {
		fragment, err := e.requiredFragment(f)
		if err != nil {
			return gid{}, err
		}
		if fragment.GetAssignedEntityId() != id {
			return gid{}, ErrData
		}
		return f, nil
	}
	if !add {
		return gid{}, nil
	}
	if !e.check(id, "alter_structure", "") {
		return gid{}, sec.Denied
	}
	if err := budget.step(e); err != nil {
		return gid{}, err
	}
	if err := e.charge(); err != nil {
		return gid{}, err
	}
	cmd := commands.CreateFragment{AssignToEntity: owner, AssignToEntityId: id}
	if err := cmd.Execute(e.db, e.ctx); err != nil {
		return gid{}, err
	}
	e.markChanged(id)
	return cmd.Result.Id, nil
}
