package queryexec

import (
	"maps"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	sec "metagraph-db/lib/security"
)

type writeGuard struct {
	*visibility
	created map[gid]bool
	initial map[gid][]string
	dirty   bool
}

func (e *execution) startGuard() error {
	s := sec.Current(e.ctx)
	if s == nil {
		return nil
	}
	// Each retry must start with the caller's unchanged permissions.
	// Clone ownership data lazily, only when this attempt mutates it.
	attempt := *s
	s = &attempt
	e.ctx = sec.WithSession(e.ctx, s)
	v, err := newVisibility(e.db, s)
	if err != nil {
		return err
	}
	e.guard = &writeGuard{visibility: v, created: map[gid]bool{}, initial: map[gid][]string{}}
	return nil
}

func (e *execution) check(id gid, action, field string) bool {
	g := e.guard
	if g == nil {
		return true
	}
	switch id.EntityType {
	case graphid.ENTITY_TYPE_FRAGMENT:
		f, err := e.db.FragmentRepo.GetByID(id)
		if err != nil {
			return false
		}
		owner := f.GetAssignedEntityId()
		return e.check(owner, "expand", "") && (action == "read" || e.check(owner, action, field))
	case graphid.ENTITY_TYPE_EDGE:
		edge, err := e.db.EdgeRepo.GetByID(id)
		if err != nil || !e.check(edge.GetFromId(), "read", "") || !e.check(edge.GetToId(), "read", "") {
			return false
		}
	case graphid.ENTITY_TYPE_NODE:
		if _, err := e.db.NodeRepo.GetByID(id); err != nil {
			return false
		}
	default:
		return false
	}
	t, err := target(e.db, g.s, id, g.names)
	if err != nil || !g.s.Allows(t, "read", "") {
		return false
	}
	return g.s.Allows(t, action, field)
}

func (g *writeGuard) mutableCatalog() *sec.Catalog {
	if !g.dirty {
		c := *g.s.Catalog
		c.Owners = maps.Clone(c.Owners)
		c.Exposures = maps.Clone(c.Exposures)
		g.s.Catalog = &c
		g.dirty = true
	}
	return g.s.Catalog
}

func (e *execution) created(id gid) error {
	if e.guard == nil || id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
		return nil
	}
	g := e.guard
	g.mutableCatalog().Owners[id.Marshall()] = g.s.Domain
	g.created[id] = true
	g.dirty = true
	return nil
}

func (e *execution) finishGuard() error {
	g := e.guard
	if g == nil {
		return nil
	}
	for id := range g.created {
		t, err := target(e.db, g.s, id, g.names)
		if err != nil || !g.s.Allows(t, "create", "") {
			return sec.Denied
		}
		// A typed CREATE may write attributes before its explicit type is
		// attached. Authorize those fields against the final assignment.
		for _, field := range g.initial[id] {
			if !g.s.Allows(t, "update_field", field) {
				return sec.Denied
			}
		}
	}
	if g.dirty {
		return g.s.Catalog.Save(e.db.Metastore)
	}
	return nil
}

func (e *execution) guardStep(step query.WriteStep, resolve func(query.EntityRef) gid) error {
	if e.guard == nil {
		return nil
	}
	if step.ByOwner && !e.check(resolve(step.Other), "expand", "") {
		return sec.Denied
	}
	var ok bool
	switch step.Op {
	case query.WRITE_CREATE_NODE, query.WRITE_MERGE_NODE:
		return nil
	case query.WRITE_CREATE_EDGE, query.WRITE_MERGE_EDGE:
		ok = e.check(resolve(step.Target), "references", "") && e.check(resolve(step.Other), "references", "")
	case query.WRITE_REWIRE:
		ok = e.check(resolve(step.Target), "alter_structure", "") && e.check(resolve(step.Other), "references", "") && e.check(resolve(step.End), "references", "")
	case query.WRITE_BIND, query.WRITE_CHECK_TYPE:
		ok = e.check(resolve(step.Target), "read", "")
	case query.WRITE_ADD_TYPE, query.WRITE_REMOVE_TYPE:
		id := resolve(step.Target)
		t, err := target(e.db, e.guard.s, id, e.guard.names)
		if err != nil {
			return err
		}
		ok = t.Scope == "owned" && (e.guard.created[id] && step.Op == query.WRITE_ADD_TYPE || e.check(id, "assign_type", ""))
		if ok && step.Op == query.WRITE_ADD_TYPE && e.guard.created[id] {
			t.Types = []string{fullName(step.EntityType.Name)}
			ok = e.guard.s.Allows(t, "create", "")
		}
		if ok && step.Op == query.WRITE_REMOVE_TYPE {
			c := e.guard.s.Catalog
			for d, key := range c.Exposures[id.Marshall()] {
				for _, r := range c.Policies[key].Rules {
					if r.Type == fullName(step.EntityType.Name) {
						if !e.check(id, "unexpose", "") {
							return sec.Denied
						}
						c = e.guard.mutableCatalog()
						c.Exposures[id.Marshall()] = maps.Clone(c.Exposures[id.Marshall()])
						delete(c.Exposures[id.Marshall()], d)
						e.guard.dirty = true
					}
				}
			}
		}
	case query.WRITE_ADD_MEMBERSHIP:
		ok = e.check(resolve(step.Other), "include", "") && e.check(resolve(step.Target), "references", "")
	case query.WRITE_REMOVE_MEMBERSHIP:
		ok = e.check(resolve(step.Other), "exclude", "") && e.check(resolve(step.Target), "read", "")
	case query.WRITE_CREATE_FRAGMENT:
		ok = e.check(resolve(step.Target), "alter_structure", "") && e.check(resolve(step.Target), "expand", "")
	case query.WRITE_SET_ATTRIBUTE, query.WRITE_REMOVE_ATTRIBUTE:
		id := resolve(step.Target)
		t, err := target(e.db, e.guard.s, id, e.guard.names)
		if err != nil {
			return err
		}
		if e.guard.created[id] {
			e.guard.initial[id] = append(e.guard.initial[id], step.Attribute)
			return nil
		}
		ok = e.guard.s.CanUpdateField(t, step.Attribute) && e.check(id, "read", "")
	case query.WRITE_DELETE:
		id := resolve(step.Target)
		action := "delete"
		if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
			action = "alter_structure"
		}
		ok = e.check(id, action, "")
	case query.WRITE_COPY:
		id := resolve(step.Target)
		ok = e.check(id, "read", "")
		if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
			ok = ok && e.check(resolve(step.Other), "alter_structure", "")
		}
		if ok && id.EntityType == graphid.ENTITY_TYPE_EDGE {
			edge, err := e.db.EdgeRepo.GetByID(id)
			if err != nil {
				return err
			}
			ok = e.check(edge.GetFromId(), "references", "") && e.check(edge.GetToId(), "references", "")
		}
	}
	if !ok {
		return sec.Denied
	}
	return nil
}

// Authorize each actual deletion in the storage traversal, before its links
// disappear. Entity removal drops all reverse memberships. Fragment removal
// also drops members that survive, including when CASCADE is absent.
func (e *execution) checkDeletion(id gid) error {
	if err := e.charge(); err != nil {
		return err
	}
	if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
		if !e.check(id, "alter_structure", "") {
			return sec.Denied
		}
		exclude := e.check(id, "exclude", "")
		return e.db.FragmentRepo.VisitMembers(id, func(member gid) error {
			if err := e.charge(); err != nil {
				return err
			}
			if !exclude || !e.check(member, "read", "") {
				return sec.Denied
			}
			return nil
		})
	}
	if !e.check(id, "delete", "") {
		return sec.Denied
	}
	return e.db.FragmentRepo.VisitContainingFragments(id, func(fragment gid) error {
		if err := e.charge(); err != nil {
			return err
		}
		if !e.check(fragment, "exclude", "") {
			return sec.Denied
		}
		return nil
	})
}

func (e *execution) guardDelete(id gid, cascade bool) error {
	if e.guard == nil {
		ctx := e.ctx
		if e.indexes != nil {
			ctx = database.WithDeletionCheck(ctx, func(victim gid) error { e.markChanged(victim); return nil })
		}
		return e.deleteEntity(ctx, id, cascade)
	}
	var removed []gid
	ctx := database.WithDeletionCheck(e.ctx, func(victim gid) error {
		if err := e.checkDeletion(victim); err != nil {
			return err
		}
		e.markChanged(victim)
		removed = append(removed, victim)
		return nil
	})
	// A cascade reaches its root owner only through a checked fragment
	// or edge. Inaccessible dependencies already stopped it with Denied.
	if err := e.deleteEntity(ctx, id, cascade); err != nil {
		return err
	}
	c := e.guard.mutableCatalog()
	for _, x := range removed {
		delete(c.Owners, x.Marshall())
		delete(c.Exposures, x.Marshall())
		delete(e.guard.created, x)
		e.guard.dirty = true
	}
	return nil
}
