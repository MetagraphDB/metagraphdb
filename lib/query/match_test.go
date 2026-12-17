package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestCompileMatch(t *testing.T) {
	node := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 5, MachineId: 1}
	tests := []struct {
		name  string
		text  string
		match query.Match
		idOp  query.Op
		slots []int
	}{
		{"single hop", "FROM NODE($root) AS a MATCH (a)-->(b) RETURN a._id, b._id", query.Match{MaxDepth: 1}, query.OP_PARAMETER, []int{0, 1}},
		{"single hop distinct", "FROM NODE('node-5:1') AS a MATCH (a)-->(b) RETURN DISTINCT b._id AS target", query.Match{MaxDepth: 1, Distinct: true}, query.OP_ID_LITERAL, []int{1}},
		{"zero hops", "FROM NODE($root) AS a MATCH WALK (a)-->{0,0}(b) RETURN DISTINCT b._id", query.Match{Reachability: true, Distinct: true}, query.OP_PARAMETER, []int{1}},
		{"bounded BFS", "EXPLAIN FROM NODE($root) AS a MATCH WALK (a)-->{0,64}(b) RETURN DISTINCT b._id", query.Match{Reachability: true, MaxDepth: 64, Distinct: true}, query.OP_PARAMETER, []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := query.CompileWithTextIDs(tt.text, nil, map[string]string{"root": node.Text()})
			if err != nil {
				t.Fatalf("CompileWithTextIDs: %v", err)
			}
			if got, ok := p.Match(); !ok || got != tt.match {
				t.Fatalf("Match = %v, %t, want %v, true", got, ok, tt.match)
			}
			source := p.Source()
			if source.Type() != query.TYPE_NODE || source.Kind() != query.OP_SEEK_NODE ||
				source.Input().Kind() != tt.idOp || source.Input().GraphID() != node {
				t.Fatalf("unexpected source: %v", source)
			}
			cols := p.Columns()
			if len(cols) != len(tt.slots) {
				t.Fatalf("columns = %v, want %d columns", cols, len(tt.slots))
			}
			for i, slot := range tt.slots {
				if e := cols[i].Expr; e.Kind() != query.OP_FIELD_ID || e.Input().Kind() != query.OP_BINDING || e.Input().BindingIndex() != slot {
					t.Fatalf("column %d = %v, want field id of binding %d", i, e, slot)
				}
			}
			if p.IsExplain() {
				got := p.Explain()
				if !strings.Contains(got.Logical, "Reachable") || !strings.Contains(got.Physical, "BoundedBFS") || strings.Contains(got.Physical, node.Text()) {
					t.Fatalf("unexpected EXPLAIN: %+v", got)
				}
			}
		})
	}
}

func TestCompileRejectsUnsupportedMatch(t *testing.T) {
	const from = "FROM NODE('node-1:1') AS a "
	for _, tail := range []string{
		"MATCH (x)-->(b) RETURN b._id",
		"MATCH (a)-->(b)-->(c), (x)-->(d) RETURN c._id",
		"MATCH (a)-->{0,1}(b) RETURN b._id",
		"MATCH TRAIL (a)-->{2,1}(b) RETURN b._id",
		"MATCH WALK (a)-->(b) RETURN b._id",
		"MATCH WALK (a)-->{0,65}(b) RETURN DISTINCT b._id",
		"MATCH WALK (a)-->{0,01}(b) RETURN DISTINCT b._id",
		"MATCH WALK (a)-->{0}(b) RETURN DISTINCT b._id",
		"MATCH WALK (a)-->{1,2}(b) RETURN DISTINCT b._id",
		"MATCH WALK (a)-->{0,2}(b) RETURN b._id",
		"MATCH (a)-->(b) RETURN NODE(b._id)._id",
		"MATCH (a)-->(b) WHERE b._id RETURN b._id",
	} {
		t.Run(tail, func(t *testing.T) {
			var diagnostic *query.CompileError
			if plan, err := query.Compile(from+tail, nil); plan != nil || !errors.As(err, &diagnostic) {
				t.Fatalf("Compile = %v, %v, want compile error", plan, err)
			}
		})
	}
}

func TestExplainMatchDistinct(t *testing.T) {
	plan, err := query.Compile("EXPLAIN FROM NODE('node-5:1') AS a MATCH (a)-->(b) RETURN DISTINCT a._id,b._id", nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	want := query.Explanation{
		Logical:  "Distinct <- Project(a._id=FieldID(Binding), b._id=FieldID(Binding(1))) <- MatchOutbound <- NodeByID(GraphIDLiteral)",
		Physical: "Project(a._id=FieldID(Binding), b._id=FieldID(Binding(1))) <- DistinctTargets <- ExpandOutbound <- SeekNode(GraphIDLiteral)",
	}
	if got := plan.Explain(); got != want {
		t.Fatalf("Explain = %+v, want %+v", got, want)
	}
}

func TestCompileGraphIDInputs(t *testing.T) {
	for _, text := range []string{
		"FROM FRAGMENT_BY_ID('fragment-23:1') AS f RETURN f._id",
		"FROM FRAGMENT_BY_ID((('fragment-23:1'))) AS f RETURN f._id",
		"FROM FRAGMENT_BY_ID($root) AS f RETURN f._id",
	} {
		plan, err := query.CompileWithTextIDs(text, nil, map[string]string{"root": "fragment-23:1"})
		if err != nil {
			t.Fatalf("CompileWithTextIDs(%q): %v", text, err)
		}
		if got := plan.Source().Input().GraphID(); got != fragmentID {
			t.Fatalf("GraphID = %v, want %v", got, fragmentID)
		}
	}
	for _, tt := range []struct {
		text   string
		legacy map[string]uint64
		ids    map[string]string
	}{
		{"FROM FRAGMENT_BY_ID($root) AS f RETURN f._id", map[string]uint64{"root": fragmentID.Marshall()}, map[string]string{"root": "fragment-23:1"}},
		{"FROM FRAGMENT_BY_ID($root) AS f RETURN f._id", nil, map[string]string{"root": "fragment-023:1"}},
		{"FROM FRAGMENT_BY_ID('node-1:1') AS f RETURN f._id", nil, nil},
		{"FROM NODE($root) AS a RETURN a._id", nil, map[string]string{"root": "fragment-23:1"}},
		{"FROM NODE('edge-1:1') AS a RETURN a._id", nil, nil},
		{"FROM NODE('node-1:1') AS a RETURN 'node-42:1' AS id", nil, nil},
		{"FROM NODE('node-1:1') AS a RETURN (('node-42:1')) AS id", nil, nil},
		{"FROM FRAGMENT_BY_ID('fragment-1:1') AS a MATCH (a)-->(b) RETURN b._id", nil, nil},
	} {
		var diagnostic *query.CompileError
		if plan, err := query.CompileWithTextIDs(tt.text, tt.legacy, tt.ids); plan != nil || !errors.As(err, &diagnostic) {
			t.Errorf("CompileWithTextIDs(%q) = %v, %v, want compile error", tt.text, plan, err)
		}
	}
}

func TestCompileAcyclicPaths(t *testing.T) {
	const start = "FROM NODE('node-42:1') AS a "
	text := start + "MATCH p = ACYCLIC (a)-->{1,5}(b) RETURN b._id AS target_id, p AS path"
	plan, err := query.Compile(text, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Explain().Physical; !strings.Contains(got, "BoundedDFS(1,5,ACYCLIC)") {
		t.Fatalf("физический план: %s", got)
	}
	for _, invalid := range []string{
		"MATCH p = ACYCLIC (a)-->{5,1}(b) RETURN p",
		"MATCH p = ACYCLIC (a)-->{1,65}(b) RETURN p",
		"MATCH a = ACYCLIC (a)-->{1,5}(b) RETURN a",
		"MATCH b = ACYCLIC (a)-->{1,5}(b) RETURN b",
		"MATCH p = ACYCLIC (a)-->{1,5}(b) RETURN p._id",
	} {
		if _, err := query.Compile(start+invalid, nil); err == nil {
			t.Errorf("недопустимый запрос принят: %s", invalid)
		}
	}
}

func TestCompileFragmentScope(t *testing.T) {
	const from = "FROM NODE('node-42:1') AS a IN FRAGMENT "
	const path = "{ MATCH p = ACYCLIC (a)-->{1,5}(b) } RETURN b._id AS target, p"
	for _, scope := range []string{"FRAGMENT_BY_ID('fragment-5:1')", "FRAGMENT_BY_ID($scope)"} {
		plan, err := query.CompileWithTextIDs("EXPLAIN "+from+scope+" "+path, nil, map[string]string{"scope": "fragment-5:1"})
		if err != nil {
			t.Fatal(err)
		}
		if got := plan.Explain(); !strings.Contains(got.Physical, "CheckFragmentMembership") ||
			!strings.Contains(got.Physical, "BoundedDFS(1,5,ACYCLIC)") ||
			!strings.Contains(got.Logical, "InFragment") {
			t.Fatalf("план области: %+v", got)
		}
	}
	for _, text := range []string{
		from + "a " + path,
		from + "FRAGMENT_BY_ID('node-5:1') " + path,
		from + "FRAGMENT_BY_ID('fragment-5:1') MATCH (a)-->(b) RETURN b._id",
		from + "FRAGMENT_BY_ID('fragment-5:1') { MATCH (a)-->(b) RETURN b._id",
		from + "FRAGMENT_BY_ID('fragment-5:1') { } RETURN a._id",
	} {
		if _, err := query.Compile(text, nil); err == nil {
			t.Errorf("недопустимая форма принята: %s", text)
		}
	}
}

func TestCompileFixedPattern(t *testing.T) {
	const source = "FROM NODE('node-42:1') AS a "
	const pattern = "MATCH (a)-[e]->(b {role: 'посредник'})-[f]->(c), (a)-[g]->(c) "
	const condition = "WHERE a._id <> b._id AND b._id <> c._id AND a._id <> c._id "
	const projection = "RETURN b._id AS via_id, c._id AS target_id, e._id AS e1, f._id AS e2, g._id AS e3"
	plan, err := query.Compile("EXPLAIN "+source+pattern+condition+projection, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Explain()
	if !strings.Contains(got.Physical, "JoinBindings") || !strings.Contains(got.Physical, "FilterNodeProperty") ||
		!strings.Contains(got.Physical, "FilterDistinctNodes") {
		t.Fatalf("план составного шаблона: %+v", got)
	}
	for _, text := range []string{
		"MATCH (a)-[b]->(b) RETURN b._id",
		"MATCH (a)-->(b), (x)-->(c) RETURN c._id",
		"MATCH (a)-[e]->(b {role: 7, role: 8}) RETURN b._id",
		"MATCH (a)-[e]->(b) WHERE a._id <> c._id RETURN b._id",
	} {
		if _, err := query.Compile(source+text, nil); err == nil {
			t.Errorf("недопустимая форма принята: %s", text)
		}
	}
}
