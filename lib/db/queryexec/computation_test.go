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

func TestRoundBinaryFloat(t *testing.T) {
	for _, d := range []int{0, 1, 2, 15, 308} {
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(d)), nil)
		for _, x := range []float64{0, math.SmallestNonzeroFloat64, 1.005, 2.675, 2.625, math.Nextafter(2.625, 0), math.Nextafter(2.625, 3), 2.5, math.MaxFloat64} {
			r := new(big.Rat).SetFloat64(x)
			q, rem := new(big.Int), new(big.Int)
			q.QuoRem(new(big.Int).Mul(r.Num(), scale), r.Denom(), rem)
			if rem.Lsh(rem, 1).Cmp(r.Denom()) >= 0 {
				q.Add(q, big.NewInt(1))
			}
			abs, _ := new(big.Rat).SetFrac(q, scale).Float64()
			for _, sign := range []float64{1, -1} {
				got, err := floatArithmetic("ROUND", sign*x, 0, d)
				if err != nil || math.Float64bits(got) != math.Float64bits(sign*abs) {
					t.Errorf("ROUND(%v,%d)=%v,%v want %v", sign*x, d, got, err, sign*abs)
				}
			}
		}
	}
}
