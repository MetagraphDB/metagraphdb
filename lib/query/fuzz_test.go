package query_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func FuzzCompileQuery(f *testing.F) {
	const base = "FROM FRAGMENT_BY_ID($root) AS f RETURN "
	root := fragmentID.Marshall()
	for _, text := range []string{
		"", "\xff", "// comment\r\n", base + "f._id",
		base + "SIZE(MEMBERS(f)) AS size;",
		base + "MAP(id IN MEMBERS(f) | (FROM NODE AS n WHERE n._id=id RETURN n.name)) AS names",
		"FROM FRAGMENT AS f WHERE f CONTAINS PATTERN { (a {k:1})-[e]->(b) WHERE e.weight>0 } RETURN f",
		"FROM FRAGMENT AS f WHERE f CONTAINS ALL COLLECT { FROM NODE AS n RETURN n._id } RETURN f",
		"FROM FRAGMENT AS f CALL { FROM MEMBERS(f) AS m RETURN COUNT(*) AS n } RETURN f, n",
		"FROM NODE AS n WHERE ANY(i IN [1,2] WHERE i IN (FROM NODE AS x RETURN x.rank)) RETURN DISTINCT(n.rank)",
		"eXpLaIn " + base + "f.'i\\u0064', $root AS other",
		"FROM MEMBERS(FRAGMENT_BY_ID($root)) AS e RETURN MAX(SIZE(MEMBERS(FRAGMENT_BY_ID($root)))) AS n",
		"FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN SUM(SIZE(MEMBERS(v.'fragment'))) AS n, MAX(v.depth) AS d",
		"FROM FRAGMENT($root) AS r MATCH OCCURRENCE v IN HIERARCHY OF r WITH DEPTH AS d RETURN MAX(d) AS depth, SUM(COUNT { MATCH MEMBER m IN FRAGMENT v.fragment }) AS n",
		"FROM FRAGMENT($root) AS r MATCH FRAGMENT f NESTED IN r RETURN f._id",
		base + "f.'\\uD800'", base + "f._id, f._id AS _id", base + "f._id;;",
		base + strings.Repeat("(", 65) + "f._id" + strings.Repeat(")", 65),
	} {
		f.Add(text, root)
	}
	f.Add(base+"f._id", root|1<<48)
	f.Add(base+"f._id", uint64(0))
	node := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 42, MachineId: 1}
	f.Add("FROM NODE($root) AS a MATCH (a)-->(b) RETURN a._id, b._id", node.Marshall())
	f.Add("EXPLAIN FROM NODE('node-42:1') AS a MATCH WALK (a)-->{0,5}(b) RETURN DISTINCT b._id", node.Marshall())
	f.Add("FROM NODE($root) AS a MATCH WALK (a)-->{0,65}(b) RETURN DISTINCT b._id", node.Marshall())
	f.Add("FROM NODE($root) AS a MATCH p = ACYCLIC (a)-->{1,5}(b) RETURN b._id, p", node.Marshall())
	f.Add("FROM NODE($root) AS a IN FRAGMENT FRAGMENT_BY_ID('fragment-5:1') { MATCH p = ACYCLIC (a)-->{1,5}(b) } RETURN p", node.Marshall())
	f.Add("FROM NODE($root) AS a IN FRAGMENT('fragment-5:1') { MATCH p = ACYCLIC (a)-->{1,5}(b) } RETURN p", node.Marshall())
	f.Add("FROM NODE($root) AS a MATCH FRAGMENT f CONTAINING a TRANSITIVELY WITH DEPTH AS d RETURN f._id, d", node.Marshall())
	f.Add("FROM NODE($root) AS a MATCH (a)-[e]->(b {role: 'посредник'})-[f]->(c), (a)-[g]->(c) WHERE a._id <> b._id AND b._id <> c._id AND a._id <> c._id RETURN b._id, c._id, e._id, f._id, g._id", node.Marshall())
	f.Add("FROM NODE AS a WHERE (a.score >= -1 AND a.name IS NOT NULL) OR NOT EXISTS { MATCH (a)-->(b) WHERE a._id <> b._id } RETURN a._id LIMIT 8", node.Marshall())
	f.Add("FROM NODE AS a MATCH (a)-->(b) WHERE EXISTS { MATCH (b)<--(a) WHERE NOT EXISTS { MATCH (a)-->(c) WHERE c._id = b._id } } RETURN b._id", node.Marshall())

	f.Add("FROM NODE AS n WHERE (n.qty+1)*2>3 RETURN CASE WHEN n.qty IS NULL THEN 0 ELSE int(n.qty)+1 END AS next_qty, UPPER(n.name) AS label", node.Marshall())
	f.Add("FROM NODE AS n RETURN COALESCE(n.price,decimal('0')) * decimal(n.qty) AS total, [n.qty,n.price] AS values", node.Marshall())
	f.Add("WRITE { CREATE NODE AS n SET counter=1; UPDATE n SET counter=n.counter+1; RETURN n, n.counter }", node.Marshall())
	f.Add("PROFILE FROM NODE AS n WHERE n.k IN (1,2,NULL) AND (n.k+1) BETWEEN 1 AND 5 RETURN n._id", node.Marshall())
	f.Add("EXPLAIN ANALYZE FROM NODE AS n WHERE NOT HAS_PROPERTY(n, 'k') OR n.k IS MISSING OR n.name LIKE 'Т_%' RETURN n", node.Marshall())
	f.Add("FROM NODE AS n WHERE n.name REGEX '^a[bc]' AND n.title STARTS WITH 'A' RETURN n._id", node.Marshall())
	f.Add("FROM NODE AS n OPTIONAL MATCH (n)-->(m) WITH n, m WHERE NOT EXISTS { MATCH (m)-->(q) } RETURN n", node.Marshall())
	f.Add(writeExample, node.Marshall())
	f.Add("FROM EDGE('edge-1:1') AS e RETURN e._id, e.weight", node.Marshall())
	f.Add("FROM NODE('node-1:1') AS n RETURN n.''", node.Marshall())
	f.Add("MATCH (n:Order)-[e:Delivery]->(m:Order) RETURN e._id, TYPES(n)", node.Marshall())
	f.Add("FROM TYPE(Order) AS n WHERE n IS NOT TYPE Large RETURN n._id", node.Marshall())
	f.Add("WRITE { CREATE NODE OF TYPE Order AS n SET x = 1; RETURN TYPES(n) }", node.Marshall())
	f.Add("WRITE { MATCH (n:Large) ADD IF NOT EXISTS TYPE Order TO n; RETURN n }", node.Marshall())
	catalog := query.Inputs{EntityTypes: make(map[string]*query.Constraint)}
	for _, decl := range []string{
		"CREATE TYPE Order ON NODE EXPLICIT (x int)",
		"CREATE TYPE Delivery ON EDGE EXPLICIT (days int)",
		"CREATE TYPE Large ON NODE AS n WHERE n.x > 10 (x int)",
	} {
		def, err := query.ParseEntityType(decl, catalog.Limits)
		if err != nil {
			f.Fatal(err)
		}
		catalog.EntityTypes[def[0].Name] = def[0]
	}
	catalog.PrepareEntityTypes()
	f.Fuzz(func(t *testing.T, text string, id uint64) {
		params := map[string]uint64{"root": id}
		compile := func() (*query.Plan, error) {
			plan, err := query.Compile(text, params)
			if pending, _ := query.PendingCatalog(text, err); pending {
				in := catalog
				in.NumericIDs = params
				return query.CompileRequest(text, in)
			}
			return plan, err
		}
		plan, err := compile()
		if err != nil {
			var diagnostic *query.CompileError
			if plan != nil || !errors.As(err, &diagnostic) || diagnostic.Message == "" ||
				diagnostic.Offset < 0 || diagnostic.Offset > len(text) {
				t.Fatalf("invalid compile failure: plan=%v err=%v", plan, err)
			}
			return
		}
		if !utf8.ValidString(text) || len(text) > query.MAX_TEXT_BYTES ||
			(plan.Write() == nil && (plan.Source() == nil || len(plan.Columns()) == 0)) {
			t.Fatal("accepted query has an invalid plan or input")
		}
		seen := make(map[string]bool)
		for _, col := range plan.Columns() {
			typ := col.Expr.Type()
			if col.Name == "" && col.Expr.Kind() != query.OP_ATTRIBUTE || seen[col.Name] ||
				!validProjectionType(typ) {
				t.Fatalf("invalid output column %q, type %v", col.Name, col.Expr.Type())
			}
			seen[col.Name] = true
		}
		plans := plan.Explain()
		again, err := compile()
		if err != nil || plans != again.Explain() || plans.Logical == "" || plans.Physical == "" {
			t.Fatal("valid query did not produce deterministic plans")
		}
	})
}

func FuzzEquivalentQuerySyntax(f *testing.F) {
	queries := [][]string{
		{"EXPLAIN", "FROM", "FRAGMENT_BY_ID", "(", "$root", ")", "AS", "f", "RETURN", "f", ".", "_id", "AS", "answer"},
		{"FROM", "MEMBERS", "(", "FRAGMENT_BY_ID", "(", "$root", ")", ")", "AS", "m", "RETURN", "m", ".", "_id"},
		{"FROM", "FRAGMENT_OCCURRENCES", "(", "FRAGMENT_BY_ID", "(", "$root", ")", ")", "AS", "v", "RETURN",
			"SUM", "(", "SIZE", "(", "MEMBERS", "(", "v", ".", "'fragment'", ")", ")", ")", "AS", "n", ",",
			"MAX", "(", "v", ".", "depth", ")", "AS", "d"},
	}
	params := map[string]uint64{"root": fragmentID.Marshall()}
	plans := make([]query.Explanation, len(queries))
	for i, tokens := range queries {
		plan, err := query.Compile(strings.Join(tokens, " "), params)
		if err != nil {
			f.Fatal(err)
		}
		plans[i] = plan.Explain()
		f.Add(uint8(i), []byte{0, 1, 2, 3, 4, 5, 6, 7})
	}
	f.Fuzz(func(t *testing.T, index uint8, formatting []byte) {
		i := int(index) % len(queries)
		tokens := queries[i]
		separators := []string{" ", "\t", "\r", "\n", " // пояснение\r\n"}
		var b strings.Builder
		for k, tok := range tokens {
			var variant byte
			if len(formatting) != 0 {
				variant = formatting[k%len(formatting)]
			}
			b.WriteString(separators[int(variant)%len(separators)])
			if variant&8 != 0 && tok == strings.ToUpper(tok) {
				tok = strings.ToLower(tok)
			}
			if variant&16 != 0 && tok == "'fragment'" {
				tok = "'fr\\u0061gment'"
			}
			b.WriteString(tok)
		}
		if index&16 != 0 {
			b.WriteString("; // конец")
		}
		plan, err := query.Compile(b.String(), params)
		if err != nil || plan.Explain() != plans[i] {
			t.Fatalf("equivalent syntax changed the plan: %v", err)
		}
	})
}

func validProjectionType(typ query.ValueType) bool {
	switch typ {
	case query.TYPE_NODE, query.TYPE_EDGE, query.TYPE_FRAGMENT, query.TYPE_ENTITY, query.TYPE_MEMBER, query.TYPE_OCCURRENCE,
		query.TYPE_PATH, query.TYPE_ATTRIBUTE_VALUE, query.TYPE_PROPERTIES, query.TYPE_LIST:
		return true
	}
	return typ.IsScalar()
}
