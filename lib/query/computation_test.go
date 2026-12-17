package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestExpressionTree(t *testing.T) {
	p, err := query.Compile("FROM NODE AS n RETURN -int(n.x) + 3 * 2 AS x", nil)
	if err != nil {
		t.Fatal(err)
	}
	expr := p.Columns()[0].Expr
	if expr.Kind() != query.OP_COMPUTE || expr.Type() != query.TYPE_INTEGER || expr.Name() != "+" || expr.Arg(0).Name() != "NEGATE" || expr.Arg(1).Name() != "*" {
		t.Fatalf("incorrect precedence: %s", p.Explain().Logical)
	}
	for _, s := range []string{"ABS()", "ABS('x')", "int(1) + decimal(1)", "n + 1", "1 % float(1)", "1 +", "CASE WHEN true THEN 1 ELSE 'b' END", "CASE WHEN true THEN 1", "LOWER(10)", "ROUND(1,'2')", "COALESCE()", "NULLIF(1)", "DAY(42)", "MINUTE(date('2026-01-01'))", "LENGTH(false)"} {
		if _, err := query.Compile("FROM NODE AS n RETURN "+s+" AS x", nil); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, s := range []string{
		strings.Repeat("1+", query.MAX_EXPRESSION_DEPTH+1) + "1",
		strings.Repeat("-", query.MAX_EXPRESSION_DEPTH+2) + "1",
		strings.Repeat("ABS(", query.MAX_EXPRESSION_DEPTH+1) + "1" + strings.Repeat(")", query.MAX_EXPRESSION_DEPTH+1),
	} {
		_, err := query.Compile("FROM NODE AS n RETURN "+s+" AS x", nil)
		var limit *query.CompileError
		if !errors.As(err, &limit) || !limit.Limit {
			t.Errorf("missing depth error for %s: %v", s, err)
		}
	}
}

func TestGroupedCaseExpressions(t *testing.T) {
	const group = "CASE WHEN n.price > decimal('10') THEN 'a' ELSE 'b' END"
	p, err := query.Compile("FROM NODE AS n RETURN "+group+" AS bucket, COUNT(*) AS num GROUP BY "+group, nil)
	if err != nil || !p.Aggregate() {
		t.Fatalf("matching CASE expressions should be equivalent: %v", err)
	}
	if _, err := query.Compile("FROM NODE AS n RETURN "+group+" AS bucket, COUNT(*) AS num GROUP BY "+strings.Replace(group, "10", "20", 1), nil); err == nil {
		t.Error("different CASE conditions must produce different grouping keys")
	}
}
