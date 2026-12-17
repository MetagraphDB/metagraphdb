package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestLambdaCompile(t *testing.T) {
	for _, text := range []string{
		"FROM NODE AS n WHERE ANY(v IN [1,2] WHERE v = n.rank) RETURN n",
		"FROM NODE AS n RETURN MAP(x IN [n] | {label:x.name}) AS labels",
		"FROM NODE AS n RETURN REDUCE(a=0, v IN [1,2] | a+v) AS total",
		"FROM NODE AS n RETURN FILTER(v IN [n] WHERE v.rank>1) AS selected",
		"FROM NODE AS n RETURN DISTINCT([1,1]) AS vals",
		"FROM NODE AS n RETURN LIST_DISTINCT([1,1]) AS vals",
		"FROM NODE AS n RETURN FLATTEN([[1],[2]]) AS vals",
		"FROM NODE AS n RETURN MAP(x IN [1] | MAP(y IN [2] | x+y)) AS vals",
		"FROM NODE AS n RETURN ALL(v IN [TRUE,NULL] WHERE v) AS result",
		"FROM NODE AS n WITH COLLECT(n) AS nodes WHERE SINGLE(v IN nodes WHERE v.status='ok') RETURN nodes",
		"FROM FRAGMENT AS f WHERE NONE(v IN MEMBERS(f) WHERE v='node-1:1') RETURN f",
	} {
		plan, err := query.Compile(text, nil)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		explain := plan.Explain()
		if strings.Contains(explain.Logical, "node-1:1") || strings.Contains(explain.Physical, "node-1:1") {
			t.Errorf("exposed literal in plan: %v", explain)
		}
	}
}

func TestLambdaInvalid(t *testing.T) {
	for _, expr := range []string{
		"MAP(v IN [1] | v) AS vals, v",
		"FILTER(n IN [1] WHERE n=1)",
		"FILTER(v IN [1] WHERE missing=1)",
		"ANY(x IN [1] WHERE NONE(x IN [2] WHERE x>0))",
		"SINGLE(x IN [1] | x)",
		"ALL(x IN 1 WHERE x>0)",
		"NONE(x IN [x] WHERE x>0)",
		"REDUCE(a=0, a IN [1] | a)",
		"REDUCE(a=0, x IN [a] | x)",
		"REDUCE(a=0, x IN ['a'] | x)",
		"REDUCE(a=0, x IN [1] | [x])",
		"MAP(x IN [1] | MEMBERS(FRAGMENT('fragment-1:1')))",
		"FLATTEN(1)",
		"LIST_DISTINCT()",
	} {
		if _, err := query.Compile("FROM NODE AS n RETURN "+expr+" AS result", nil); err == nil {
			t.Errorf("accepted %s", expr)
		}
	}
	n := query.MAX_EXPRESSION_DEPTH + 1
	expr := strings.Repeat("FLATTEN(", n) + "[]" + strings.Repeat(")", n)
	_, err := query.Compile("FROM NODE AS n RETURN "+expr+" AS out", nil)
	var problem *query.CompileError
	if !errors.As(err, &problem) || !problem.Limit {
		t.Fatalf("missing depth error: %v", err)
	}
}
