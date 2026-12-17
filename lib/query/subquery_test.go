package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/query"
)

func TestSubqueryCompilation(t *testing.T) {
	for _, tc := range []struct {
		q          string
		correlated bool
	}{
		{"FROM MEMBERS(f) AS m RETURN m._id AS member", true},
		{"FROM NODE AS n WHERE n._id=f._owner RETURN n", true},
		{"FROM NODE AS n CALL { FROM MEMBERS(f) AS m RETURN m._id AS id } RETURN id", true},
		{"FROM NODE AS n RETURN n._id AS id UNION FROM MEMBERS(f) AS m RETURN m._id AS id", true},
		{"FROM NODE AS f RETURN f._id AS id", false},
		{"FROM NODE AS n WHERE n.name='private-literal' RETURN n", false},
	} {
		plan, err := query.Compile("EXPLAIN FROM FRAGMENT AS f CALL { "+tc.q+" } RETURN f", nil)
		if err != nil {
			t.Fatal(tc.q, err)
		}
		if plan.Stages()[0].Call.Correlated() != tc.correlated {
			t.Errorf("wrong correlation: %s", tc.q)
		}
		if strings.Contains(plan.Explain().Physical, "private-literal") {
			t.Fatal("exposed literal")
		}
	}
	nested := "FROM NODE AS n RETURN " + strings.Repeat("(FROM NODE AS n RETURN ", 5) + "n._id" + strings.Repeat(") AS value", 5)
	_, err := query.CompileRequest(nested, query.Inputs{Limits: config.QueryLimits{ExpressionMaxDepth: 4}})
	var diagnostic *query.CompileError
	if !errors.As(err, &diagnostic) || !diagnostic.Limit {
		t.Fatalf("depth: %v", err)
	}
}
