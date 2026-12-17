package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestCompileTypeReads(t *testing.T) {
	in := query.Inputs{EntityTypes: make(map[string]*query.Constraint)}
	for _, decl := range []string{
		"CREATE TYPE Order ON NODE EXPLICIT (price int NOT NULL)",
		"CREATE TYPE HighValue ON NODE AS n WHERE n.price > 10 (price int)",
		"CREATE TYPE Delivery ON EDGE EXPLICIT (days int)",
	} {
		def, err := query.ParseEntityType(decl, in.Limits)
		if err != nil {
			t.Fatal(err)
		}
		in.EntityTypes[def[0].Name] = def[0]
	}
	for _, q := range []string{
		"FROM TYPE(Order) AS n RETURN n",
		"FROM NODE AS n WHERE n IS NOT TYPE Order RETURN n._id",
		"FROM METAGRAPH AS m RETURN TYPES(m)",
	} {
		_, err := query.Compile(q, nil)
		if pending, write := query.PendingCatalog(q, err); !pending || write {
			t.Errorf("%s: expected unresolved catalog read, got %v", q, err)
		}
	}
	for q, want := range map[string]string{
		"FROM TYPE(orDer) AS n WHERE n._id = 'node-1:1' RETURN n":                 "Filter(IsType(Binding, ORDER)) <- SeekNode",
		"FROM TYPE(Delivery) AS e RETURN e._from":                                 "Filter(IsType(Binding, DELIVERY)) <- ScanEdges",
		"FROM NODE AS n WHERE n IS NOT TYPE Order RETURN TYPES(n)":                "types=Types(Binding)",
		"FROM TYPE(HighValue) AS n WHERE n IS TYPE Order RETURN n ORDER BY n._id": "And(IsType(Binding, HIGHVALUE), IsType(Binding, ORDER))",
		"FROM TYPE(Order) AS n MATCH (n)-->(b) RETURN TYPES(b) AS labels":         "IsType(Binding, ORDER)",
		"FROM METAGRAPH AS m WHERE m IS TYPE Delivery RETURN m._id":               "IsType(Binding, DELIVERY)",
		"FROM NODE AS n UNWIND TYPES(n) AS t RETURN t":                            "Unwind",
	} {
		plan, err := query.CompileRequest("EXPLAIN "+q, in)
		if err != nil {
			t.Errorf("%s: %v", q, err)
		} else if desc := plan.Explain().Physical; !strings.Contains(desc, want) {
			t.Errorf("%s: expected %q in %q", q, want, desc)
		}
	}
	for _, q := range []string{
		"FROM TYPE() AS n RETURN n",
		"FROM TYPE(NoSuchType) AS n RETURN n",
		"FROM TYPE(Order, Delivery) AS n RETURN n",
		"FROM EDGE AS e WHERE e IS TYPE Order RETURN e",
		"FROM NODE AS n WHERE n.price IS TYPE Order RETURN n",
		"FROM NODE AS n WHERE n IS TYPE Delivery RETURN n",
		"FROM NODE AS n RETURN TYPES(n._id)",
		"FROM NODE AS n RETURN TYPES(n,n)",
		"FROM FRAGMENT AS f RETURN TYPES(f)",
		"FROM NODE AS n RETURN CASE WHEN n IS TYPE Order THEN 1 ELSE 0 END AS k, COUNT(*) AS c GROUP BY CASE WHEN n IS TYPE HighValue THEN 1 ELSE 0 END",
	} {
		if _, err := query.CompileRequest(q, in); err == nil {
			t.Errorf("accepted %s", q)
		} else if pending, _ := query.PendingCatalog(q, err); pending {
			t.Errorf("requested another catalog for %s: %v", q, err)
		}
	}
}
