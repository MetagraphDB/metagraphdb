package queryexec

import (
	"context"
	"errors"

	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
	sec "metagraph-db/lib/security"
)

type gid = graphid.GraphID
type visibility struct {
	s                *sec.Session
	names            map[uint64]string
	allowed          map[gid]bool
	fragments        map[gid]gid
	blockedTraversal map[uint64]bool
}

func newVisibility(tx *db.MetagraphDb, s *sec.Session) (*visibility, error) {
	c, err := loadCatalog(tx)
	if err != nil {
		return nil, err
	}
	return &visibility{s: s, names: c.typeNames(), allowed: map[gid]bool{}, fragments: map[gid]gid{}, blockedTraversal: map[uint64]bool{}}, nil
}

// IsPointProjection reports whether a read depends only on one literal
// entity and directly projected fields.
func IsPointProjection(plan *query.Plan) bool {
	if plan == nil || plan.Source() == nil || plan.Source().Input() == nil || plan.Source().Input().Kind() != query.OP_ID_LITERAL {
		return false
	}
	_, ok := pointProjection(plan)
	return ok
}

// Only plans whose entire dependency set is known may use a restricted
// projection. In particular a subquery or another set branch could otherwise
// read an unrelated entity which has never passed a visibility check.
func pointProjection(plan *query.Plan) (gid, bool) {
	source := plan.Source()
	if source.Kind() != query.OP_SEEK_NODE && source.Kind() != query.OP_SEEK_EDGE {
		return gid{}, false
	}
	input := source.Input()
	if input == nil || input.Kind() != query.OP_ID_LITERAL && input.Kind() != query.OP_PARAMETER {
		return gid{}, false
	}
	if _, match := plan.Match(); match || plan.FragmentRows() != nil || plan.FragmentScope() != nil ||
		plan.BeforeMatch() != nil || plan.AfterMatch() != nil || plan.HasStages() || plan.WithInput() != nil ||
		len(plan.Sets()) != 0 || plan.HasOrder() || plan.Aggregate() || plan.Having() != nil {
		return gid{}, false
	}
	for _, c := range plan.Columns() {
		if c.Expr.Kind() != query.OP_ATTRIBUTE && c.Expr.Kind() != query.OP_FIELD_ID {
			return gid{}, false
		}
		ref := c.Expr.Input()
		if ref == nil || ref.Kind() != query.OP_BINDING || ref.BindingIndex() != 0 {
			return gid{}, false
		}
	}
	return input.GraphID(), true
}

func (e *execution) projectRead(plan *query.Plan, source *db.MetagraphDb, run func(*db.MetagraphDb, *visibility) error) error {
	if plan.IsProfile() {
		e.profile = &queryProfile{}
		finish := e.measure(profilePrepare)
		next := run
		run = func(tx *db.MetagraphDb, v *visibility) error {
			finish()
			return next(tx, v)
		}
	}
	if s := sec.Current(e.ctx); s != nil {
		if id, ok := pointProjection(plan); ok {
			return source.WithProjection(e.ctx, func(tx *db.MetagraphDb) error {
				v, err := newVisibility(tx, s)
				if err != nil {
					return err
				}
				if err := v.point(tx, id, e.charge); err != nil {
					return err
				}
				return run(tx, v)
			})
		}
	}
	return project(e.ctx, source, e.charge, run)
}

func (v *visibility) point(tx *db.MetagraphDb, id gid, charge func() error) error {
	if err := charge(); err != nil {
		return err
	}
	var missing repo.ErrEntityNotFound
	if id.EntityType == graphid.ENTITY_TYPE_EDGE {
		edge, err := tx.EdgeRepo.GetByID(id)
		if errors.As(err, &missing) {
			return nil // The normal seek will produce no rows.
		}
		if err != nil {
			return err
		}
		// An edge needs both endpoints visible. Their fields cannot occur
		// in this plan, so only check existence and object permissions.
		for _, end := range []gid{edge.GetFromId(), edge.GetToId()} {
			if err := charge(); err != nil {
				return err
			}
			if _, err := tx.NodeRepo.GetByID(end); errors.As(err, &missing) {
				continue
			} else if err != nil {
				return err
			}
			t, err := target(tx, v.s, end, v.names)
			if err != nil {
				return err
			}
			if v.s.Allows(t, "read", "") {
				v.allowed[end] = true
			}
		}
	} else if _, err := tx.NodeRepo.GetByID(id); errors.As(err, &missing) {
		return nil
	} else if err != nil {
		return err
	}
	return v.entity(tx, id, charge)
}

// Construct the visible subgraph for general plans.
// Only the request's disposable view is modified, never the source batch.
func project(ctx context.Context, source *db.MetagraphDb, charge func() error, run func(*db.MetagraphDb, *visibility) error) error {
	s := sec.Current(ctx)
	if s == nil {
		return source.WithStorageRequest(ctx, false, func(tx *db.MetagraphDb) error { return run(tx, nil) })
	}
	return source.WithProjection(ctx, func(tx *db.MetagraphDb) error {
		v, err := newVisibility(tx, s)
		if err != nil {
			return err
		}
		for _, kind := range []graphid.EntityType{graphid.ENTITY_TYPE_NODE, graphid.ENTITY_TYPE_EDGE, graphid.ENTITY_TYPE_FRAGMENT} {
			var ids []gid
			if err = tx.VisitQueryEntities(kind, func(id gid) error {
				if err := charge(); err != nil {
					return err
				}
				ids = append(ids, id)
				return nil
			}); err != nil {
				return err
			}
			for _, id := range ids {
				if err = ctx.Err(); err != nil {
					return err
				}
				if kind == graphid.ENTITY_TYPE_FRAGMENT {
					err = v.fragment(tx, id, charge)
				} else {
					err = v.entity(tx, id, charge)
				}
				if err != nil {
					return err
				}
			}
		}
		return run(tx, v)
	})
}

func (v *visibility) entity(tx *db.MetagraphDb, id gid, charge func() error) error {
	t, err := target(tx, v.s, id, v.names)
	if err != nil {
		return err
	}
	visible := v.s.Allows(t, "read", "")
	var obj entities.MetaEntity
	if id.EntityType == graphid.ENTITY_TYPE_EDGE {
		edge, err := tx.EdgeRepo.GetByID(id)
		if err != nil {
			return err
		}
		_, a := v.allowed[edge.GetFromId()]
		_, b := v.allowed[edge.GetToId()]
		visible = visible && a && b
		if visible && !v.s.Allows(t, "traverse", "") {
			v.blockedTraversal[id.Marshall()] = true
		}
		obj = edge
	} else {
		obj, err = tx.NodeRepo.GetByID(id)
		if err != nil {
			return err
		}
	}
	var keep []*entities.Attribute
	changed := false
	err = tx.VisitAttributes(id, func(a *entities.Attribute) (bool, error) {
		if err := charge(); err != nil {
			return false, err
		}
		if visible && v.s.Allows(t, "read_field", a.Name) {
			keep = append(keep, a)
			return true, nil
		}
		changed = true
		return true, tx.AttributeRepo.Delete(a.Id)
	})
	if err != nil {
		return err
	}
	if !visible {
		if id.EntityType == graphid.ENTITY_TYPE_EDGE {
			return tx.EdgeRepo.Delete(id)
		}
		return tx.NodeRepo.Delete(id)
	}
	v.allowed[id] = true
	if changed {
		obj.SetFirstAttributeId(gid{})
		for i, a := range keep {
			a.SetNextAttribute(nil)
			a.SetPrevAttribute(nil)
			if i > 0 {
				a.SetPrevAttribute(keep[i-1])
			} else {
				obj.SetFirstAttributeId(a.Id)
			}
			if i+1 < len(keep) {
				a.SetNextAttribute(keep[i+1])
			}
			if err := tx.AttributeRepo.Set(a); err != nil {
				return err
			}
		}
	}
	if f := obj.GetAssignedFragmentId(); !f.Undefined() {
		if v.s.Allows(t, "expand", "") {
			v.fragments[f] = id
		} else {
			obj.SetAssignedFragment(nil)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if n, ok := obj.(*entities.Node); ok {
		return tx.NodeRepo.Set(n)
	}
	return tx.EdgeRepo.Set(obj.(*entities.Edge))
}

func (v *visibility) fragment(tx *db.MetagraphDb, id gid, charge func() error) error {
	fr := tx.FragmentRepo
	if _, ok := v.fragments[id]; !ok {
		return fr.Delete(id)
	}
	var hide []gid
	if err := fr.VisitMembers(id, func(m gid) error {
		if err := charge(); err != nil {
			return err
		}
		if _, ok := v.allowed[m]; !ok {
			hide = append(hide, m)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, m := range hide {
		remove := fr.RemoveNodeInclusion
		if m.EntityType == graphid.ENTITY_TYPE_EDGE {
			remove = fr.RemoveEdgeInclusion
		}
		if err := remove(id, m); err != nil {
			return err
		}
	}
	return nil
}

// Evaluate a write's input expressions, target selection and RETURN on the
// same restricted graph as a read, including changes earlier in the batch.
func (e *execution) projected(run func() error) error {
	if e.guard == nil || e.view != nil {
		return run()
	}
	return project(e.ctx, e.db, e.charge, func(tx *db.MetagraphDb, v *visibility) error {
		orig := e.db
		e.db, e.view = tx, v
		e.lastAttribute = attributeRead{}
		e.subqueries = nil
		defer func() { e.db, e.view = orig, nil; e.lastAttribute = attributeRead{}; e.subqueries = nil }()
		return run()
	})
}
