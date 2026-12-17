package query_test

import (
	"errors"
	"slices"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/query"
)

func TestFunctionCatalog(t *testing.T) {
	inputs := query.Inputs{Functions: map[string]query.Function{}}
	for _, definition := range []string{
		"CREATE FUNCTION double(x) AS x*2",
		"CREATE FUNCTION discount(amount, percent) AS amount * (100 - percent) / 100;",
		"CREATE FUNCTION price(p) AS CASE WHEN p < 0 THEN 0 ELSE discount(DOUBLE(p), 10) END",
	} {
		fn, err := query.ParseFunction(definition, inputs.Functions)
		if err != nil {
			t.Fatal(err)
		}
		inputs.Functions[fn.Name] = *fn
	}
	if deps := inputs.Functions["PRICE"].Dependencies; !slices.Equal(deps, []string{"DISCOUNT", "DOUBLE"}) {
		t.Fatal(deps)
	}
	if _, err := query.CompileRequest("FROM NODE AS n RETURN price(n.qty) AS value", inputs); err != nil {
		t.Fatal(err)
	}
	for _, definition := range []string{
		"CREATE FUNCTION power(x,x) AS x",
		"CREATE FUNCTION double(x) AS x+x",
		"CREATE FUNCTION Abs(x) AS x",
		"CREATE FUNCTION bad(x) AS bad(x)",
		"CREATE FUNCTION bad(x) AS $unknown",
		"CREATE FUNCTION bad(x) AS y*2",
		"CREATE FUNCTION bad(x) AS node('node-1:1').secret",
		"CREATE FUNCTION bad(x) AS CASE WHEN EXISTS { MATCH MEMBER m IN FRAGMENT FRAGMENT('fragment-1:1') } THEN 1 END",
		"CREATE FUNCTION bad(x) AS double(x,1)",
		"CREATE FUNCTION bad(x) AS x; WRITE {}",
	} {
		if _, err := query.ParseFunction(definition, inputs.Functions); err == nil {
			t.Errorf("accepted %s", definition)
		}
	}
	inputs.Functions["LOOP"] = query.Function{Name: "LOOP", Body: "loop()"}
	if _, err := query.CompileRequest("FROM NODE AS n RETURN loop() AS value", inputs); err == nil {
		t.Error("recursive definition accepted")
	}
	inputs.Limits = config.QueryLimits{ExpressionMaxDepth: 2}
	_, err := query.CompileRequest("FROM NODE AS n RETURN double(1) AS a, ABS(double(2)) AS b", inputs)
	var limit *query.CompileError
	if !errors.As(err, &limit) || !limit.Limit {
		t.Fatalf("cached body bypassed depth limit: %v", err)
	}
	limits := config.QueryLimits{ExpressionMaxDepth: 1}
	_, err = query.ParseFunctionWithLimits("CREATE FUNCTION limited(x) AS double(x)", inputs.Functions, limits)
	if !errors.As(err, &limit) || !limit.Limit {
		t.Fatalf("expected depth error, got %v", err)
	}
}
