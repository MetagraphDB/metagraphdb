package main

import (
	"runtime/metrics"
	"testing"
	"time"

	"metagraph-db/lib/storage"
)

func TestWriteStagePercentiles(t *testing.T) {
	// Nearest rank over all workers, not an average of their p99s.
	a, b := new(worker), new(worker)
	for i := 1; i <= 100; i++ {
		w := a
		if i%2 == 0 {
			w = b
		}
		w.phases = append(w.phases, storage.WriteTiming{
			Attempts: 1 + i%2, Execute: time.Duration(i) * time.Microsecond,
			Publication: time.Duration(101-i) * time.Millisecond,
		})
	}
	got := stages([]*worker{a, b})
	if got["Retries"] != 50 || got["ExecuteP99us"] != 99.0 || got["PublicationP99us"] != 99000.0 {
		t.Fatal(got)
	}
}

func TestSchedulerHistogramDelta(t *testing.T) {
	before := &metrics.Float64Histogram{Counts: []uint64{9000, 10, 99}}
	after := &metrics.Float64Histogram{Buckets: []float64{0, 1e-6, 2e-6, 3e-6}, Counts: []uint64{9098, 11, 100}}
	if got := schedulerP99(before, after); got != 2 {
		t.Fatal(got)
	}
	if got := schedulerP99(after, after); got != 0 {
		t.Fatal(got)
	}
}
