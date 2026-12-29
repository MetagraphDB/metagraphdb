package queryexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	sec "metagraph-db/lib/security"
	"slices"
	"strings"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/metastore"
	"metagraph-db/lib/query"
)

var catalogKey = metastore.MetastoreKey{Keys: []string{"mdb", "query", "catalog"}}
var ErrCatalogChanged = errors.New("каталог изменился во время запроса, повторите запрос")

// Definitions are stored in creation order. Recompiling in that order allows
// references only to preceding entries, so a dependency cycle cannot arise.
type catalog struct {
	Version uint64
	Entries []query.CatalogCommand
}

func loadCatalog(db *database.MetagraphDb) (catalog, error) {
	raw, err := db.Metastore.Retrieve(catalogKey)
	if err != nil || raw == nil {
		return catalog{}, err
	}
	data, ok := raw.([]byte)
	var c catalog
	if !ok || json.Unmarshal(data, &c) != nil || c.Version == 0 {
		return catalog{}, ErrData
	}
	return c, nil
}

func (c catalog) compile(ctx context.Context, db *database.MetagraphDb, caller *sec.Session) (query.Inputs, error) {
	in := query.Inputs{
		Limits: db.Config.Query.Effective(), CatalogVersion: c.Version,
		Functions: make(map[string]query.Function), Views: make(map[string]*query.Plan),
		EntityTypes: make(map[string]*query.Constraint),
	}
	// TYPES in an older view must also see definitions created after that view.
	// Type filters are local and cannot reference another catalog entry.
	for _, cmd := range c.Entries {
		if cmd.Object != "TYPE" || !visibleDefinition(caller, cmd) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return in, err
		}
		rules, err := catalogRules(cmd, in.Limits)
		if err != nil {
			return in, err
		}
		if caller != nil {
			rules[0].Name = strings.ToUpper(fullName(cmd.Name))
		}
		in.EntityTypes[cmd.Name] = rules[0]
	}
	in.PrepareEntityTypes()
	for _, cmd := range c.Entries {
		if err := ctx.Err(); err != nil {
			return in, err
		}
		if !visibleDefinition(caller, cmd) {
			continue
		}
		scope := in
		if db.Config.Security != nil {
			d, _, _ := strings.Cut(fullName(cmd.Name), ".")
			scope = local(in, d)
		}
		switch cmd.Object {
		case "FUNCTION":
			fn, err := query.ParseFunctionWithLimits(cmd.Definition, scope.Functions, in.Limits)
			if err != nil {
				if caller != nil {
					continue
				}
				return in, err
			}
			if db.Config.Security != nil {
				fn.Name = strings.ToUpper(fullName(cmd.Name))
				fn.Bound = make(map[string]query.Function, len(fn.Dependencies))
				for _, dep := range fn.Dependencies {
					fn.Bound[dep] = scope.Functions[dep]
				}
			}
			in.Functions[cmd.Name] = *fn
		case "VIEW":
			view, err := query.CompileRequest(cmd.Definition, scope)
			if err != nil {
				if caller != nil {
					continue
				}
				return in, err
			}
			if view.Write() != nil || view.IsExplain() || view.IsProfile() {
				return in, ErrData
			}
			in.Views[cmd.Name] = view
		}
	}
	if caller != nil {
		in = local(in, caller.Domain)
	}
	return in, nil
}

// ResolveCatalog runs only when the first compilation needs a stored name.
func ResolveCatalog(ctx context.Context, db *database.MetagraphDb, in *query.Inputs) error {
	return db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
		c, err := loadCatalog(snapshot)
		if err != nil {
			return err
		}
		bindings, err := c.compile(ctx, snapshot, sec.Current(ctx))
		if err != nil {
			return err
		}
		in.BindCatalog(bindings)
		return nil
	})
}

func catalogRules(entry query.CatalogCommand, limits config.QueryLimits) ([]*query.Constraint, error) {
	switch entry.Object {
	case "TYPE":
		rules, err := query.ParseEntityType(entry.Definition, limits)
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			if rule.Explicit {
				if entry.TypeID == 0 {
					return nil, ErrData
				}
				rule.TypeID = entry.TypeID
			}
		}
		return rules, nil
	case "CONSTRAINT":
		rule, err := query.ParseConstraint(entry.Definition, limits)
		if err != nil {
			return nil, err
		}
		return []*query.Constraint{rule}, nil
	default:
		return nil, nil
	}
}

// Retrieve holds the shared catalog key until commit. Schema changes take
// its exclusive lock before checking existing rows. UNIQUE serializes only
// writers of the same value ranges once the index is installed.
func (e *execution) lockConstraints(plan *query.Plan) ([]*query.Constraint, error) {
	c, err := loadCatalog(e.db)
	if err != nil {
		return nil, err
	}
	if plan.CatalogResolved() && plan.CatalogVersion() != c.Version {
		return nil, ErrCatalogChanged
	}
	var all []*query.Constraint

	for _, entry := range c.Entries {
		if err := e.ctx.Err(); err != nil {
			return nil, err
		}
		rules, err := catalogRules(entry, e.db.Config.Query.Effective())
		if err != nil {
			return nil, err
		}
		if entry.TypeID != 0 {
			if e.activeTypeIDs == nil {
				e.activeTypeIDs = make(map[uint64]bool)
			}
			e.activeTypeIDs[entry.TypeID] = true
		}
		all = append(all, rules...)
	}
	return all, e.prepareIndexes(all)
}

func ExecuteCatalog(ctx context.Context, db *database.MetagraphDb, cmd *query.CatalogCommand, check func(Result) error) error {
	if err := authorizeCatalog(ctx, cmd); err != nil {
		return err
	}
	if cmd.Object == "PROPERTIES" && sec.Current(ctx) != nil {
		meter := execution{ctx: ctx, workBudget: db.Config.Query.Effective().WorkBudget}
		return project(ctx, db, meter.charge, func(tx *database.MetagraphDb, _ *visibility) error {
			rows, err := DiscoverProperties(ctx, tx, cmd.Name)
			if err != nil {
				return err
			}
			return check(rows)
		})
	}
	return db.WithStorageRequest(ctx, cmd.Writes(), func(tx *database.MetagraphDb) error {
		if cmd.Object == "PROPERTIES" {
			rows, err := DiscoverProperties(ctx, tx, cmd.Name)
			if err != nil {
				return err
			}
			return check(rows)
		}
		if cmd.Writes() {
			if err := tx.Metastore.LockForUpdate(catalogKey); err != nil {
				return err
			}
		}
		c, err := loadCatalog(tx)
		if err != nil {
			return err
		}
		if !cmd.Writes() {
			out := Result{Columns: []string{"kind", "name", "definition"}}
			for _, item := range c.Entries {
				if !visibleDefinition(sec.Current(ctx), item) {
					continue
				}
				if cmd.Object == "SCHEMA" || cmd.Object == item.Object+"S" {
					out.Rows = append(out.Rows, []Cell{{Type: query.TYPE_STRING, String: item.Object}, {Type: query.TYPE_STRING, String: item.Name}, {Type: query.TYPE_STRING, String: item.Definition}})
				}
			}
			return check(out)
		}
		index := slices.IndexFunc(c.Entries, func(x query.CatalogCommand) bool {
			return (x.Name == cmd.Name || sec.Current(ctx) != nil && fullName(x.Name) == fullName(cmd.Name)) && x.Object == cmd.Object
		})
		builder := execution{ctx: ctx, db: tx, workBudget: tx.Config.Query.Effective().WorkBudget}
		var droppedUnique bool
		if cmd.Action == "CREATE" {
			if index >= 0 {
				return fmt.Errorf("%w: имя %s занято", ErrPrecondition, cmd.Name)
			}
			// Legacy functions called TYPES can still be loaded from 0.11.
			if cmd.Object == "FUNCTION" && cmd.Name == "TYPES" {
				return fmt.Errorf("%w: имя встроенной функции TYPES занято", ErrPrecondition)
			}
			entry := *cmd
			if cmd.Object == "CONSTRAINT" || cmd.Object == "TYPE" {
				if cmd.Object == "TYPE" {
					entry.TypeID = c.Version + 1
				}
				rules, err := catalogRules(entry, tx.Config.Query.Effective())
				if err != nil {
					return err
				}
				// A fresh explicit type has no members, even after DROP and
				// re-creation with the same name. Avoid scanning unrelated data.
				if !rules[0].Explicit {
					entry.TypeID = 0
					if err = builder.validateConstraints(rules); err != nil {
						return err
					}
				}
			}
			c.Entries = append(c.Entries, entry)
		} else {
			if index < 0 {
				return fmt.Errorf("%w: %s", ErrWriteTarget, cmd.Name)
			}
			oldRules, err := catalogRules(c.Entries[index], tx.Config.Query.Effective())
			if err != nil {
				return err
			}
			droppedUnique = len(indexDefinitions(oldRules)) > 0
			c.Entries = slices.Delete(c.Entries, index, index+1)
		}
		if _, err = c.compile(ctx, tx, nil); err != nil {
			if cmd.Action == "DROP" {
				return fmt.Errorf("%w: от %s зависят другие определения", ErrPrecondition, cmd.Name)
			}
			return err
		}
		if cmd.Object == "CONSTRAINT" || cmd.Object == "TYPE" {
			var rules []*query.Constraint
			for _, entry := range c.Entries {
				rr, err := catalogRules(entry, tx.Config.Query.Effective())
				if err != nil {
					return err
				}
				rules = append(rules, rr...)
			}
			current, err := builder.loadIndexes()
			if err != nil {
				return err
			}
			var previous []indexedProperty
			if current != nil {
				previous = current.props
			}
			if !slices.Equal(previous, indexDefinitions(rules)) || current == nil && droppedUnique {
				if current == nil {
					// A legacy directory or a lower-level write requires a full check.
					prior := rules
					if cmd.Action == "CREATE" {
						// The new definition has already been checked on this snapshot.
						rr, err := catalogRules(c.Entries[len(c.Entries)-1], tx.Config.Query.Effective())
						if err != nil {
							return err
						}
						prior = rules[:len(rules)-len(rr)]
					}
					if err := builder.validateConstraints(prior); err != nil {
						return err
					}
				}
				if err := builder.rebuildIndexes(rules); err != nil {
					return err
				}
			}
		}
		c.Version++
		data, err := json.Marshal(c)
		if err != nil {
			return err
		}
		limit := tx.Config.Query.Effective().WriteRequestMaxBytes
		if len(data) > limit {
			return &BudgetError{Reason: "catalog_bytes", Operator: "catalog", Limit: limit, Requested: len(data)}
		}
		if err = tx.Metastore.Store(catalogKey, data); err != nil {
			return err
		}
		return check(Result{Columns: []string{"action", "kind", "name"}, Rows: [][]Cell{{{Type: query.TYPE_STRING, String: cmd.Action}, {Type: query.TYPE_STRING, String: cmd.Object}, {Type: query.TYPE_STRING, String: cmd.Name}}}})
	})
}
