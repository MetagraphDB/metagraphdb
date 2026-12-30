package main

import (
	"runtime/metrics"
	"slices"
	"time"

	"metagraph-db/lib/storage"
)

// Each writer owns its samples. Compute percentiles after all workers return.
// Admission is included in Publication. The phase percentiles are not additive.
func stages(ws []*worker) map[string]any {
	var times []storage.WriteTiming
	retries := 0
	for _, w := range ws {
		times = append(times, w.phases...)
		for _, t := range w.phases {
			if t.Attempts < 1 {
				panic("missing storage timing")
			}
			retries += t.Attempts - 1
		}
	}
	if len(times) == 0 {
		return nil
	}
	result := map[string]any{"Retries": retries}
	vals := make([]time.Duration, len(times))
	for key, extract := range map[string]func(storage.WriteTiming) time.Duration{
		"Execute":     func(t storage.WriteTiming) time.Duration { return t.Execute },
		"Publication": func(t storage.WriteTiming) time.Duration { return t.Publication },
		"Admission":   func(t storage.WriteTiming) time.Duration { return t.AdmissionWait },
		"CommitWait":  func(t storage.WriteTiming) time.Duration { return t.CommitWait },
		"ReleaseWait": func(t storage.WriteTiming) time.Duration { return t.ReleaseWait },
	} {
		for i, t := range times {
			vals[i] = extract(t)
		}
		slices.Sort(vals)
		result[key+"P99us"] = float64(vals[(len(vals)*99+99)/100-1]) / 1e3
	}
	return result
}

func scheduler() *metrics.Float64Histogram {
	if !*timedWrites {
		return nil
	}
	s := []metrics.Sample{{Name: "/sched/latencies:seconds"}}
	metrics.Read(s)
	return s[0].Value.Float64Histogram()
}

// Runtime-wide sampled time spent runnable before execution, not just writers.
func schedulerP99(before, after *metrics.Float64Histogram) float64 {
	var total uint64
	for i, n := range after.Counts {
		total += n - before.Counts[i]
	}
	if total == 0 {
		return 0
	}
	var seen uint64
	for i, n := range after.Counts {
		seen += n - before.Counts[i]
		if seen*100 >= 99*total {
			return after.Buckets[i+1] * 1e6
		}
	}
	return 0
}
