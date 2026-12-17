package queryexec

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
	"unicode/utf8"
	"unsafe"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

var observedTypes = map[entities.AttributeType]string{
	entities.AttributeTypeInt:      "int",
	entities.AttributeTypeString:   "string",
	entities.AttributeTypeFloat:    "float64",
	entities.AttributeTypeGraphID:  "graph_id",
	entities.AttributeTypeBool:     "bool",
	entities.AttributeTypeDecimal:  "decimal",
	entities.AttributeTypeDate:     "date",
	entities.AttributeTypeDateTime: "datetime",
	entities.AttributeTypeDuration: "duration",
	entities.AttributeTypeBytes:    "bytes",
	entities.AttributeTypeNull:     "null",
}

// DiscoverProperties reads the caller's snapshot and reports one row per
// observed owner kind, property name and stored type. No values leave the scan.
func DiscoverProperties(ctx context.Context, db *database.MetagraphDb, kind string) (Result, error) {
	if kind != "" && kind != "EDGE" && kind != "NODE" {
		return Result{}, &query.CompileError{Message: "SHOW PROPERTIES ожидает NODE или EDGE"}
	}
	limits := db.Config.Query.Effective()
	e := execution{ctx: ctx, db: db, readOnly: true, workBudget: limits.WorkBudget}
	type key struct{ kind, name, typ string }
	counts := make(map[key]int64)
	var keys []key
	used := 0
	for _, owner := range []struct {
		name string
		typ  graphid.EntityType
	}{{"NODE", graphid.ENTITY_TYPE_NODE}, {"EDGE", graphid.ENTITY_TYPE_EDGE}} {
		if kind != "" && kind != owner.name {
			continue
		}
		err := db.VisitQueryEntitiesAfter(owner.typ, graphid.GraphID{}, func(id, head graphid.GraphID) error {
			if err := e.charge(); err != nil {
				return err
			}
			return db.VisitAttributesFromHead(id, head, func(attr *entities.Attribute) (bool, error) {
				if err := e.charge(); err != nil {
					return false, err
				}
				typ, ok := observedTypes[attr.AttrType]
				if !ok || !utf8.ValidString(attr.Name) {
					return false, ErrData
				}
				k := key{owner.name, attr.Name, typ}
				if counts[k] == 0 {
					// One map entry and the growing slice of keys used for stable output.
					size := 3*int(unsafe.Sizeof(k)) + len(k.name) + 48
					if size > limits.SortMaxBytes-used {
						return false, &BudgetError{Reason: "sort_memory_bytes", Operator: "show_properties", Limit: limits.SortMaxBytes, Used: used, Requested: size, Work: e.work}
					}
					used += size
					keys = append(keys, k)
				}
				counts[k]++
				return true, nil
			})
		})
		if err != nil {
			return Result{}, classifyReadError(err)
		}
	}
	if err := e.chargeWork(len(keys) * bits.Len(uint(len(keys)))); err != nil {
		return Result{}, err
	}
	slices.SortFunc(keys, func(a, b key) int {
		if c := cmp.Compare(a.kind, b.kind); c != 0 {
			return c
		}
		if c := cmp.Compare(a.name, b.name); c != 0 {
			return c
		}
		return cmp.Compare(a.typ, b.typ)
	})
	result := Result{Columns: []string{"kind", "property", "type", "count"}}
	used = 0
	text := func(s string) Cell { return Cell{Type: query.TYPE_STRING, String: s} }
	for _, k := range keys {
		if err := e.charge(); err != nil {
			return Result{}, err
		}
		size := 2 + 4*len(result.Columns) + len(k.kind) + len(k.name) + len(k.typ)
		if size > e.resultLimit()-used {
			return Result{}, &BudgetError{Reason: "response_projection_bytes", Operator: "show_properties", Limit: e.resultLimit(), Used: used, Requested: size, Work: e.work, Rows: len(result.Rows)}
		}
		used += size
		result.Rows = append(result.Rows, []Cell{text(k.kind), text(k.name), text(k.typ), {Type: query.TYPE_INTEGER, Int64: counts[k]}})
	}
	return result, nil
}
