package query_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

var fragmentID = graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 23, MachineId: 1}

func TestCompileQuery(t *testing.T) {
	params := map[string]uint64{"root": fragmentID.Marshall()}
	type expression struct {
		Ops  []query.Op
		Type query.ValueType
	}
	tests := []struct {
		name    string
		text    string
		source  expression
		names   []string
		outputs []expression
	}{
		{"fragment", `from fragment_by_id($root) as f return f._id as fragment_id;`, expression{[]query.Op{query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_FRAGMENT}, []string{"fragment_id"}, []expression{{[]query.Op{query.OP_FIELD_ID, query.OP_BINDING}, query.TYPE_GRAPH_ID}}},
		{"members", `FROM MEMBERS(FRAGMENT_BY_ID($root)) AS member RETURN member._id`, expression{[]query.Op{query.OP_MEMBERS, query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_MEMBERS}, []string{"_id"}, []expression{{[]query.Op{query.OP_FIELD_ID, query.OP_BINDING}, query.TYPE_GRAPH_ID}}},
		{"S5", `FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN SUM(SIZE(MEMBERS(v.'fragment'))) AS member_count, MAX(v.depth) AS max_depth`, expression{[]query.Op{query.OP_OCCURRENCES, query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_OCCURRENCES}, []string{"member_count", "max_depth"}, []expression{{[]query.Op{query.OP_SUM, query.OP_SIZE, query.OP_MEMBERS, query.OP_FIELD_FRAGMENT, query.OP_BINDING}, query.TYPE_INTEGER}, {[]query.Op{query.OP_MAX, query.OP_FIELD_DEPTH, query.OP_BINDING}, query.TYPE_INTEGER}}},
		{"composition", "FROM FRAGMENT_BY_ID($root) AS F // состав\n RETURN SIZE(MEMBERS(F)) AS direct_count", expression{[]query.Op{query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_FRAGMENT}, []string{"direct_count"}, []expression{{[]query.Op{query.OP_SIZE, query.OP_MEMBERS, query.OP_BINDING}, query.TYPE_INTEGER}}},
		{"seek by fragment field", `FROM FRAGMENT_BY_ID($root) AS f RETURN FRAGMENT_BY_ID(f._id)._id`, expression{[]query.Op{query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_FRAGMENT}, []string{"_id"}, []expression{{[]query.Op{query.OP_FIELD_ID, query.OP_SEEK, query.OP_FIELD_ID, query.OP_BINDING}, query.TYPE_GRAPH_ID}}},
		{"seek by occurrence fragment field", `FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN FRAGMENT_BY_ID(v.'fragment'._id)._id`, expression{[]query.Op{query.OP_OCCURRENCES, query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_OCCURRENCES}, []string{"_id"}, []expression{{[]query.Op{query.OP_FIELD_ID, query.OP_SEEK, query.OP_FIELD_ID, query.OP_FIELD_FRAGMENT, query.OP_BINDING}, query.TYPE_GRAPH_ID}}},
		{"quoted field", `FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN v.'fr\u0061gment'._id`, expression{[]query.Op{query.OP_OCCURRENCES, query.OP_SEEK, query.OP_PARAMETER}, query.TYPE_OCCURRENCES}, []string{"_id"}, []expression{{[]query.Op{query.OP_FIELD_ID, query.OP_FIELD_FRAGMENT, query.OP_BINDING}, query.TYPE_GRAPH_ID}}},
	}
	describe := func(e *query.Expr) expression {
		out := expression{Type: e.Type()}
		for ; e != nil; e = e.Input() {
			out.Ops = append(out.Ops, e.Kind())
			if e.Kind() == query.OP_PARAMETER && e.GraphID() != fragmentID {
				t.Errorf("GraphID = %v, want %v", e.GraphID(), fragmentID)
			}
		}
		return out
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := query.Compile(tt.text, params)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if p.IsExplain() || !reflect.DeepEqual(describe(p.Source()), tt.source) {
				t.Fatalf("invalid source: %+v", describe(p.Source()))
			}
			var names []string
			var outputs []expression
			for _, c := range p.Columns() {
				names = append(names, c.Name)
				outputs = append(outputs, describe(c.Expr))
			}
			if !reflect.DeepEqual(names, tt.names) || !reflect.DeepEqual(outputs, tt.outputs) {
				t.Fatalf("columns = %v, %v, want %v, %v", names, outputs, tt.names, tt.outputs)
			}
			columns := p.Columns()
			columns[0].Name = "modified"
			if p.Columns()[0].Name != tt.names[0] {
				t.Fatal("calling code can modify checked columns")
			}
		})
	}

	base := `FROM FRAGMENT_BY_ID($root) AS f RETURN `
	nodeID := fragmentID
	nodeID.EntityType = graphid.ENTITY_TYPE_NODE
	invalid := []struct {
		name   string
		text   string
		params map[string]uint64
		where  string
		limit  bool
	}{
		{"missing parameter", base + "f._id", nil, "$root", false},
		{"wrong GraphID kind", base + "f._id", map[string]uint64{"root": nodeID.Marshall()}, "$root", false},
		{"member ID used as fragment", `EXPLAIN FROM MEMBERS(FRAGMENT_BY_ID($root)) AS m RETURN FRAGMENT_BY_ID(m._id)._id`, params, "FRAGMENT_BY_ID(m._id)", false},
		{"noncanonical GraphID", base + "f._id", map[string]uint64{"root": fragmentID.Marshall() | 1<<48}, "$root", false},
		{"unknown command", "MATCH (f) RETURN f._id", params, "MATCH", false},
		{"unknown function", base + "FOO(f) AS value", params, "FOO", false},
		{"unknown variable", base + "F._id", params, "F._id", false},
		{"unknown field", base + "f.depth", params, "depth", false},
		{"invalid operand", base + "SIZE(f) AS value", params, "SIZE", false},
		{"nested aggregate", base + "SIZE(SUM(f._id)) AS value", params, "SUM", false},
		{"aggregate mixed with scalar", base + "f._id, MAX(SIZE(MEMBERS(f))) AS size", params, "MAX", false},
		{"duplicate column", base + "f._id, f._id AS _id", params, "f._id", false},
		{"reserved name", `FROM FRAGMENT_BY_ID($root) AS MATCH RETURN MATCH._id`, params, "MATCH", false},
		{"aggregate as group key", base + "f._id GROUP BY MAX(int(1))", params, "MAX", false},
		{"missing alias", base + "SIZE(MEMBERS(f))", params, "SIZE", false},
		{"invalid codepoint", base + `f.'\uD800'`, params, `\u`, false},
		{"separated parameter prefix", `FROM FRAGMENT_BY_ID($ root) AS f RETURN f._id`, params, "$", false},
		{"oversized text", strings.Repeat(" ", query.MAX_TEXT_BYTES+1), params, "", true},
		{"oversized depth", base + strings.Repeat("(", query.MAX_EXPRESSION_DEPTH+1) + "f._id" + strings.Repeat(")", query.MAX_EXPRESSION_DEPTH+1) + " AS id", params, "(", true},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			p, err := query.Compile(tt.text, tt.params)
			var diagnostic *query.CompileError
			if p != nil || !errors.As(err, &diagnostic) || diagnostic.Limit != tt.limit {
				t.Fatalf("Compile = %v, %v, want diagnostic limit=%t", p, err, tt.limit)
			}
			if diagnostic.Offset < 0 || diagnostic.Offset > len(tt.text) || !strings.HasPrefix(tt.text[diagnostic.Offset:], tt.where) {
				t.Fatalf("diagnostic %v, want position at %q", diagnostic, tt.where)
			}
		})
	}

	t.Run("limit boundaries", func(t *testing.T) {
		text := base + strings.Repeat("(", query.MAX_EXPRESSION_DEPTH) + "f._id" + strings.Repeat(")", query.MAX_EXPRESSION_DEPTH) + " AS id"
		text += strings.Repeat(" ", query.MAX_TEXT_BYTES-len(text))
		if _, err := query.Compile(text, params); err != nil {
			t.Fatalf("Compile at limits: %v", err)
		}
	})
}

func TestExplainWithoutDB(t *testing.T) {
	p, err := query.Compile(`EXPLAIN FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN SUM(SIZE(MEMBERS(v.'fragment'))) AS member_count, MAX(v.depth) AS max_depth`, map[string]uint64{"root": fragmentID.Marshall()})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	want := query.Explanation{
		Logical:  "Project(member_count=Sum(Size(Members(FieldFragment(Binding)))), max_depth=Max(FieldDepth(Binding))) <- Aggregate <- FragmentOccurrences(FragmentByID($root))",
		Physical: "Project(member_count=Sum(Size(Members(FieldFragment(Binding)))), max_depth=Max(FieldDepth(Binding))) <- Aggregate <- NestedFragments(Seek($root))",
	}
	if got := p.Explain(); !p.IsExplain() || got != want {
		t.Fatalf("Explain = %+v, want %+v", got, want)
	}
}
