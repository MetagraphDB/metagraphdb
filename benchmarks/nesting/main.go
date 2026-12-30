// Command nesting measures MetaDBService.Query in process on a disposable DB.
// Use run.py to ensure that each process starts from the same closed seed.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"slices"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb"
)

var (
	ctx         = context.Background()
	path        = flag.String("path", "", "new seed directory or disposable copy of a seed")
	layout      = flag.String("layout", "blocks", "Pebble layout")
	roots       = flag.Int("roots", 512, "number of trees")
	mode        = flag.String("mode", "mix", "seed, check, alloc, mix, hot, move, first, direct, up, edges, wide or tree")
	readers     = flag.Int("readers", 16, "read goroutines")
	writers     = flag.Int("writers", 4, "MOVE goroutines")
	newRead     = flag.Bool("newread", false, "use nesting operators for reads")
	newWrite    = flag.Bool("newwrite", false, "MOVE by owner")
	duration    = flag.Duration("duration", 3*time.Second, "timed interval")
	warm        = flag.Duration("warm", 600*time.Millisecond, "warmup")
	writeRate   = flag.Int("wrate", 0, "scheduled total write attempts per second, zero for saturation")
	readRate    = flag.Int("rrate", 0, "scheduled total reads per second, zero for saturation")
	timedWrites = flag.Bool("timing", false, "collect storage stage timings and Go scheduler histogram")
	round       = flag.Int("round", 0, "replicate number")
)

type worker struct {
	reads       []request
	moves       [2]request
	times       []int64
	phases      []storage.WriteTiming
	failures    int
	write, back bool
	i, k        int
}

func coords(w int) (int, int) {
	if *mode == "hot" {
		return 0, w
	}
	return w, 0
}
func mixKind(j int) string {
	switch x := j * 37 % 100; {
	case x < 35:
		return "first"
	case x < 60:
		return "direct"
	case x < 75:
		return "up"
	case x < 90:
		return "edges"
	case x < 98:
		return "wide"
	default:
		return "tree"
	}
}
func makeWorkers() []*worker {
	ws := make([]*worker, 0, *readers+*writers)
	for j := 0; j < *readers; j++ {
		w := &worker{times: make([]int64, 0, 65536)}
		for n := 0; n < 2*(*roots); n++ {
			kind := *mode
			i, k := coords((n/2 + j) % max(1, *writers))
			if kind == "hot" {
				kind = "direct"
			} else if n%2 == 1 {
				i = (n/2*113 + j*53) % *roots
				k = 0
			}
			if kind == "mix" {
				kind = mixKind(n + j*13)
			}
			w.reads = append(w.reads, readQuery(kind, i, k, *newRead))
		}
		ws = append(ws, w)
	}
	for j := 0; j < *writers; j++ {
		i, k := coords(j)
		w := &worker{write: true, i: i, k: k, times: make([]int64, 0, 16384)}
		w.moves = [2]request{moveQuery(i, k, *newWrite, false), moveQuery(i, k, *newWrite, true)}
		ws = append(ws, w)
	}
	return ws
}
func run(s *metadb.MetaDBService, ws []*worker, d time.Duration) time.Duration {
	var ready, done sync.WaitGroup
	ready.Add(len(ws))
	done.Add(len(ws))
	gate := make(chan struct{})
	var start, end time.Time
	for j, w := range ws {
		go func() {
			defer done.Done()
			w.failures = 0
			w.times = w.times[:0]
			w.phases = w.phases[:0]
			requestCtx := ctx
			var timing *storage.WriteTiming
			if *timedWrites && w.write {
				requestCtx, timing = storage.WithWriteTiming(ctx)
			}
			rate, n, index := *readRate, *readers, j
			if w.write {
				rate, n, index = *writeRate, *writers, j-*readers
			}
			ready.Done()
			<-gate
			for seq := 0; ; seq++ {
				if rate > 0 {
					due := start.Add(time.Duration(index+seq*n) * time.Second / time.Duration(rate))
					if !due.Before(end) {
						break
					}
					if wait := time.Until(due); wait > 0 {
						time.Sleep(wait)
					}
				}
				if !time.Now().Before(end) {
					break
				}
				var r request
				if w.write {
					r = w.moves[0]
					if w.back {
						r = w.moves[1]
					}
				} else {
					r = w.reads[seq%len(w.reads)]
				}
				if timing != nil {
					*timing = storage.WriteTiming{}
				}
				t := time.Now()
				res, err := s.Query(requestCtx, r.q)
				elapsed := time.Since(t).Nanoseconds()
				if err != nil {
					if w.write && status.Code(err) == codes.Aborted {
						w.failures++
						continue
					}
					panic(fmt.Sprintf("%s: %v", r.q.Text, err))
				}
				if w.write {
					w.back = !w.back
					if timing != nil {
						w.phases = append(w.phases, *timing)
					}
				} else if !r.check(res.GetRows().GetRows()) {
					panic("inconsistent read: " + r.q.Text)
				}
				w.times = append(w.times, elapsed)
			}
		}()
	}
	ready.Wait()
	start = time.Now()
	end = start.Add(d)
	close(gate)
	done.Wait()
	return max(d, time.Since(start))
}

type stats struct {
	Count, Aborted                  int
	QPS, P50us, P95us, P99us, Maxus float64
}

func summarize(ws []*worker, write bool, elapsed time.Duration) stats {
	var t []int64
	var v stats
	for _, w := range ws {
		if w.write == write {
			t = append(t, w.times...)
			v.Aborted += w.failures
		}
	}
	v.Count = len(t)
	if len(t) == 0 {
		return v
	}
	slices.Sort(t)
	p := func(percent int) float64 { return float64(t[(len(t)*percent+99)/100-1]) / 1000 }
	v.QPS = float64(len(t)) / elapsed.Seconds()
	v.P50us, v.P95us, v.P99us, v.Maxus = p(50), p(95), p(99), p(100)
	return v
}

type memory struct{ RSS, Heap uint64 }

func sample() memory {
	var m memory
	b, err := os.ReadFile("/proc/self/statm")
	must(err)
	var pages uint64
	_, err = fmt.Sscan(string(b), &pages, &m.RSS)
	must(err)
	m.RSS *= uint64(os.Getpagesize())
	ms := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(ms)
	m.Heap = ms[0].Value.Uint64()
	return m
}
func monitor(ready, stop chan struct{}, out chan memory) {
	peak := sample()
	close(ready)
	timer := time.NewTicker(10 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-stop:
			out <- peak
			return
		}
		v := sample()
		peak.RSS = max(peak.RSS, v.RSS)
		peak.Heap = max(peak.Heap, v.Heap)
	}
}
func main() {
	flag.Parse()
	if *path == "" || *roots < max(1, *writers) || *writers > fanout {
		panic("invalid path, tree or writer count")
	}
	if *mode == "seed" {
		seed(*path, *layout, *roots)
		return
	}
	db := openDB(*path, *layout)
	defer func() { must(db.Close()) }()
	s := &metadb.MetaDBService{Mdb: db}
	switch *mode {
	case "alloc":
		allocations(s)
		return
	case "check":
		checkSeed(s)
		return
	}
	ws := makeWorkers()
	run(s, ws, *warm)
	runtime.GC()
	baseline := sample()
	var a, b runtime.MemStats
	ready, stop, peak := make(chan struct{}), make(chan struct{}), make(chan memory, 1)
	go monitor(ready, stop, peak)
	<-ready
	schedBefore := scheduler()
	runtime.ReadMemStats(&a)
	elapsed := run(s, ws, *duration)
	runtime.ReadMemStats(&b)
	schedAfter := scheduler()
	close(stop)
	high := <-peak
	for _, w := range ws {
		if w.write {
			verify(s, w.i, w.k, w.back)
		}
	}
	read, write := summarize(ws, false, elapsed), summarize(ws, true, elapsed)
	row := map[string]any{
		"Mode": *mode, "Round": *round, "Roots": *roots, "Readers": *readers, "Writers": *writers, "ReadRate": *readRate, "WriteRate": *writeRate,
		"NewRead": *newRead, "NewWrite": *newWrite, "Elapsed": elapsed.Seconds(), "Read": read, "Write": write,
		"Base": baseline, "Peak": high, "Bytes": b.TotalAlloc - a.TotalAlloc, "Objects": b.Mallocs - a.Mallocs, "GC": b.NumGC - a.NumGC,
	}
	if *timedWrites {
		row["WriteStages"] = stages(ws)
		row["SchedulerP99UpperUs"] = schedulerP99(schedBefore, schedAfter)
	}
	must(json.NewEncoder(os.Stdout).Encode(row))
}
