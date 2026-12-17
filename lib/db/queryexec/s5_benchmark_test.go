package queryexec

import (
	"context"
	"testing"

	"metagraph-db/lib/query"
)

func BenchmarkS5PreparedPlan(b *testing.B) {
	mdb, fragments := queryFixture(b, "blocks")
	ctx := context.Background()
	plan, err := query.Compile(queryS5, map[string]uint64{"root": fragments[0].Id.Marshall()})
	if err != nil {
		b.Fatal(err)
	}
	result, err := ExecutePlan(ctx, mdb, plan)
	if err != nil || len(result.Rows) != 1 || len(result.Rows[0]) != 2 ||
		result.Rows[0][0].Int64 != 6 || result.Rows[0][1].Int64 != 4 {
		b.Fatalf("готовый план S5: %+v, %v, ожидались 6 участников и глубина 4", result, err)
	}

	failures := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ExecutePlan(ctx, mdb, plan); err != nil {
			failures++
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(failures)/float64(b.N), "errors/op")
	if failures != 0 {
		b.Errorf("готовый план: %d неуспешных выполнений", failures)
	}
}
