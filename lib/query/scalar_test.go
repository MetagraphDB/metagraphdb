package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestScalarConstructors(t *testing.T) {
	for _, tc := range []struct {
		expr string
		want query.InputValue
	}{
		{"INT('123')", query.InputValue{Type: query.TYPE_INTEGER, Int64: 123}},
		{"decimal(-000012.3400)", query.InputValue{Type: query.TYPE_DECIMAL, String: "-12.34"}},
		{"decimal('0.000')", query.InputValue{Type: query.TYPE_DECIMAL, String: "0"}},
		{"float64(-1.25)", query.InputValue{Type: query.TYPE_FLOAT, Float64: -1.25}},
		{"date(datetime('2026-01-02T01:00:00+03:00'))", query.InputValue{Type: query.TYPE_DATE, String: "2026-01-01"}},
		{"datetime(date('2026-01-02'))", query.InputValue{Type: query.TYPE_DATETIME, String: "2026-01-02T00:00:00Z"}},
		{"int(duration('2s'))", query.InputValue{Type: query.TYPE_INTEGER, Int64: 2000000000}},
		{"nullable(int(decimal('1.2')))", query.InputValue{Type: query.TYPE_NULL}},
		{"nullable(date('bad'))", query.InputValue{Type: query.TYPE_NULL}},
		{"int(NULL)", query.InputValue{Type: query.TYPE_NULL}},
	} {
		p, err := query.Compile("FROM NODE AS n RETURN "+tc.expr+" AS x", nil)
		if err != nil || p.Columns()[0].Expr.Scalar() != tc.want {
			t.Errorf("%s: %v %v", tc.expr, p, err)
		}
	}
	for _, expr := range []string{"int()", "nullable(unknown('x'))", "date('2026-01-01',1)", "datetime('2026-01-01T00:00:00.0000000001Z')", "datetime('2026-01-01T00:00:00+24:00')", "int(float('1.5'))", "int(float('9223372036854775808'))", "decimal(1.)", "nullable($missing)"} {
		if _, err := query.Compile("FROM NODE AS n RETURN "+expr+" AS x", nil); err == nil {
			t.Errorf("accepted %s", expr)
		}
	}
	_, err := query.Compile("FROM NODE AS n RETURN "+strings.Repeat("nullable(", query.MAX_EXPRESSION_DEPTH+1)+"NULL"+strings.Repeat(")", query.MAX_EXPRESSION_DEPTH+1)+" AS x", nil)
	var ce *query.CompileError
	if !errors.As(err, &ce) || !ce.Limit {
		t.Fatalf("expected depth limit: %v", err)
	}
}
