package queryexec

import (
	"context"
	"math"
	"math/big"
	"testing"

	"metagraph-db/lib/query"
)

func TestEvaluateFunction(t *testing.T) {
	db, _ := queryFixture(t, "blocks")
	inputs := query.Inputs{Functions: map[string]query.Function{}}
	for _, definition := range []string{
		"CREATE FUNCTION base() AS 7",
		"CREATE FUNCTION square(x) AS x*x",
		"CREATE FUNCTION total(x,qty) AS COALESCE(square(x),base()) * qty",
	} {
		fn, err := query.ParseFunction(definition, inputs.Functions)
		if err != nil {
			t.Fatal(err)
		}
		inputs.Functions[fn.Name] = *fn
	}
	plan, err := query.CompileRequest("WRITE { CREATE NODE AS n SET qty=3, result=total(4,n.qty); RETURN n.result,total(NULL,2) AS other }", inputs)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ExecutePlan(context.Background(), db, plan)
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].Int64 != 48 || result.Rows[0][1].Int64 != 14 {
		t.Fatalf("%v %v", result, err)
	}
}

func TestCheckedArithmetic(t *testing.T) {
	values := []int64{math.MinInt64, math.MinInt64 + 1, -2, -1, 0, 1, 2, math.MaxInt64 - 1, math.MaxInt64}
	ops := map[string]func(*big.Int, *big.Int, *big.Int) *big.Int{
		"+": (*big.Int).Add, "-": (*big.Int).Sub, "*": (*big.Int).Mul, "/": (*big.Int).Quo, "%": (*big.Int).Rem,
	}
	for op, fn := range ops {
		for _, a := range values {
			for _, b := range values {
				got, err := integerArithmetic(op, a, b)
				if b == 0 && (op == "/" || op == "%") {
					if err == nil {
						t.Errorf("%d %s 0: missing error", a, op)
					}
					continue
				}
				want := fn(new(big.Int), big.NewInt(a), big.NewInt(b))
				if (err == nil) != want.IsInt64() || err == nil && got != want.Int64() {
					t.Errorf("%d %s %d got %d, %v want %v", a, op, b, got, err, want)
				}
			}
		}
	}
}
