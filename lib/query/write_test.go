package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

const writeExample = "WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e; " +
	"CREATE FRAGMENT FOR a AS f; ADD e TO f; UPDATE e SET weight = -42; RETURN e._id, e.weight }"

func TestCompileWrite(t *testing.T) {
	plan, err := query.Compile("EXPLAIN "+writeExample, nil)
	if err != nil {
		t.Fatal(err)
	}
	explain := plan.Explain()
	for _, op := range []string{"CreateNode", "CreateEdge", "CreateFragment", "AddMembership", "SetAttribute", "Commit"} {
		if !strings.Contains(explain.Physical, op) {
			t.Errorf("physical plan is missing %q: %s", op, explain.Physical)
		}
	}
	for _, input := range []string{
		"WRITE {}", "WRITE { LET n = NODE('node-1:1'); RETURN n._id }",
		"WRITE { CREATE NODE AS a; CREATE NODE AS a; }",
		"WRITE { CREATE EDGE FROM a TO b AS e; }",
		"WRITE { CREATE NODE AS n; CREATE EDGE FROM n TO EDGE('edge-1:1') AS e; }",
		"WRITE { UPDATE EDGE('node-1:1') SET weight = 7; }",
		"WRITE { UPDATE EDGE('edge-1:1') SET _id = 2; }",
		"WRITE { UPDATE EDGE('edge-1:1') SET weight = -9223372036854775809; }",
		"WRITE { CREATE NODE AS a RETURN a._id }",
		"WRITE { CREATE NODE AS a; CREATE NODE AS b; RETURN a._id, b._id }",
		"WRITE { CREATE NODE AS a; RETURN SIZE(MEMBERS(FRAGMENT_BY_ID('fragment-1:1'))) AS n }",
		"WRITE { CREATE NODE AS a; RETURN a._id;; }",
		"WRITE { CREATE NODE AS a; RETURN a; DELETE a; }",
		"WRITE { CREATE NODE AS a; RETURN NODE(a._id) AS n }",
	} {
		_, err := query.Compile(input, nil)
		var diagnostic *query.CompileError
		if !errors.As(err, &diagnostic) || diagnostic.Limit {
			t.Errorf("%s: expected invalid query, got %v", input, err)
		}
	}
}

func TestCompileWritePointRead(t *testing.T) {
	plan, err := query.Compile("EXPLAIN FROM EDGE('edge-1:1') AS e RETURN e._id, e.weight", nil)
	if err != nil {
		t.Fatal(err)
	}
	columns := plan.Columns()
	if columns[0].Name != "_id" || columns[1].Name != "weight" {
		t.Fatalf("columns = %v", columns)
	}
	if _, err := query.Compile("FROM FRAGMENT_BY_ID('fragment-1:1') AS f RETURN f.weight", nil); err == nil {
		t.Fatal("attribute field accepted a fragment")
	}
	plan, err = query.Compile("FROM NODE('node-1:1') AS n RETURN n.''", nil)
	if err != nil || len(plan.Columns()) != 1 || plan.Columns()[0].Name != "" {
		t.Fatalf("quoted empty attribute name: %v, %v", plan, err)
	}
}

func TestCompileWriteLimits(t *testing.T) {
	const step = "DELETE NODE('node-1:1'); "
	for _, tc := range []struct {
		name              string
		rows, steps, size int
		limited           bool
	}{
		{"exact limits", query.MAX_WRITE_ROWS, 16, query.MAX_WRITE_REQUEST_BYTES, false},
		{"row limit", query.MAX_WRITE_ROWS + 1, 1, 0, true},
		{"step limit", query.MAX_WRITE_ROWS, 17, 0, true},
		{"wire limit", 1, 1, query.MAX_WRITE_REQUEST_BYTES + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := query.Inputs{WireBytes: tc.size, Batches: map[string]query.InputBatch{
				"rows": {Rows: make([][]query.InputValue, tc.rows)},
			}}
			text := "WRITE FOR row IN $rows { " + strings.Repeat(step, tc.steps) + "}"
			plan, err := query.CompileRequest(text, input)
			if tc.limited {
				var diagnostic *query.CompileError
				if !errors.As(err, &diagnostic) || !diagnostic.Limit {
					t.Fatalf("expected limit error, got %v", err)
				}
			} else if err != nil || plan.Write().RowCount() != tc.rows || len(plan.Write().Steps()) != tc.steps {
				t.Fatalf("unexpected plan: %v, %v", plan, err)
			}
		})
	}
}
