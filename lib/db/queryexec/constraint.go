package queryexec

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/lib/security"
)

// ValidateConstraints checks existing data in the transaction that installs
// the rules. A nil touched set signals a full validation of each rule.
func ValidateConstraints(ctx context.Context, db *database.MetagraphDb, constraints []*query.Constraint) error {
	e := execution{ctx: ctx, db: db, workBudget: db.Config.Query.Effective().WorkBudget}
	return e.validateConstraints(constraints)
}

func (e *execution) markChanged(id graphid.GraphID) {
	if e.constraintIDs != nil && (id.EntityType == graphid.ENTITY_TYPE_NODE || id.EntityType == graphid.ENTITY_TYPE_EDGE) {
		e.constraintIDs[id] = struct{}{}
		if e.indexes != nil {
			e.indexes.dirty[id] = struct{}{}
		}
	}
}

func (e *execution) validateConstraints(constraints []*query.Constraint) error {
	if len(constraints) == 0 {
		return nil
	}
	if err := e.syncIndexes(); err != nil {
		return err
	}
	// A legacy or invalidated index becomes authoritative only after
	// checking the complete final graph in this transaction.
	checkAll := e.constraintIDs == nil || e.indexes != nil && e.indexes.validateAll
	changed := make(map[graphid.EntityType][]graphid.GraphID)
	for id := range e.constraintIDs {
		changed[id.EntityType] = append(changed[id.EntityType], id)
	}
	for _, ids := range changed {
		slices.SortFunc(ids, func(a, b graphid.GraphID) int { return cmp.Compare(a.Marshall(), b.Marshall()) })
	}
	limit := e.db.Config.Query.Effective().SortMaxBytes
	for _, c := range constraints {
		ids := changed[c.Kind]
		if !checkAll && len(ids) == 0 {
			continue
		}
		keys := make(map[string]struct{})
		used := 0
		indexed := !checkAll && c.Unique && e.indexes.has(indexedProperty{c.Kind, c.Property})
		full := checkAll || c.Unique && !indexed
		visit := func(id graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			cell := writeBinding(id)
			if !full {
				v, err := e.seek(id, cell.Type)
				if err != nil || v.Null {
					return err
				}
			}
			row := bindings{cell}
			if c.Explicit {
				if member, err := e.hasEntityType(id, c); err != nil || !member {
					return err
				}
			} else if applies, err := e.accepts(c.Filter, row, nil); err != nil || !applies {
				return err
			}
			violation := func() error {
				// A global uniqueness check may have visited an invisible
				// record. Do not include its ID or constraint in the error.
				if s := security.Current(e.ctx); s != nil && !s.Can("system", "", "manage_catalog") {
					return ErrPrecondition
				}
				return fmt.Errorf("%w: нарушено ограничение %s для %s", ErrPrecondition, c.Name, id.Text())
			}
			if c.Check != nil {
				result, err := e.testPredicate(c.Check, row, nil)
				if err != nil {
					return err
				}
				// SQL CHECK rejects FALSE. A separate NOT NULL rule can require presence.
				if result == no {
					return violation()
				}
				return nil
			}
			v, err := e.readAttribute(id, c.Property, true)
			if err != nil {
				return err
			}
			if v.Null {
				if c.NotNull {
					return violation()
				}
				return nil
			}
			if c.Type != 0 && v.Type != c.Type {
				return violation()
			}
			if indexed {
				return e.checkUniqueOwner(c, id, v.Cell, violation)
			}
			if c.Unique {
				key := rowIdentity([]Cell{v.Cell})
				if _, exists := keys[key]; exists {
					return violation()
				}
				size := len(key) + 48
				if size > limit-used {
					return &BudgetError{Reason: "sort_bytes", Operator: "constraint_unique", Used: used, Requested: size, Limit: limit, Work: e.work}
				}
				used += size
				keys[key] = struct{}{}
			}
			return nil
		}
		if full {
			if err := e.db.VisitQueryEntities(c.Kind, visit); err != nil {
				return classifyReadError(err)
			}
		} else {
			for _, id := range ids {
				if err := visit(id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
