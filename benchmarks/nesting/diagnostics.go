package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"metagraph-db/service/metadb"
	"metagraph-db/service/metadb/pb"
)

// No concurrent workload or memory sampler here. Account for one operation
// type at a time, including Query compilation and response construction.
func allocations(s *metadb.MetaDBService) {
	out := json.NewEncoder(os.Stdout)
	all := append(append([]string{}, kinds...), "move")
	for rep := 1; rep <= 3; rep++ {
		for ix, kind := range all {
			for v := 0; v < 2; v++ {
				modern := (rep+ix+v)%2 == 0
				var requests []request
				count := 128
				switch kind {
				case "move":
					requests = []request{moveQuery(0, 0, modern, false), moveQuery(0, 0, modern, true)}
					count = 256
				default:
					for i := 0; i < 8; i++ {
						requests = append(requests, readQuery(kind, i%*roots, 0, modern))
					}
					if kind == "direct" || kind == "first" || kind == "up" {
						count = 1024
					}
				}
				run := func(n int) {
					for j := 0; j < n; j++ {
						must(requests[j%len(requests)].run(s))
					}
				}
				run(16)
				runtime.GC()
				var a, b runtime.MemStats
				runtime.ReadMemStats(&a)
				run(count)
				runtime.ReadMemStats(&b)
				var work int64
				var plan string
				if kind != "move" {
					res, err := s.Query(ctx, &pb.QueryRequest{Text: "PROFILE " + requests[0].q.Text})
					must(err)
					row := res.GetRows().Rows[0]
					work = row.Values[3].GetInteger()
					plan = row.Values[6].GetStringValue()
				} else {
					verify(s, 0, 0, false)
				}
				must(out.Encode(map[string]any{"Case": kind, "Round": rep, "New": modern, "Count": count,
					"BytesPerOp":   float64(b.TotalAlloc-a.TotalAlloc) / float64(count),
					"ObjectsPerOp": float64(b.Mallocs-a.Mallocs) / float64(count),
					"Work":         work, "Plan": plan, "Example": requests[0].q.Text}))
			}
		}
	}
}

// In addition to the timed checks, verify every descendant's full ID on
// the pristine database. Both syntax variants must enumerate the same set.
func checkSeed(s *metadb.MetaDBService) {
	for i := 0; i < *roots; i++ {
		for _, kind := range kinds {
			for _, modern := range []bool{false, true} {
				r := readQuery(kind, i, 0, modern)
				must(r.run(s))
				if kind != "tree" {
					continue
				}
				r.q.Text = strings.Replace(r.q.Text, "COUNT(*) AS total", "n._id", 1)
				res, err := s.Query(ctx, r.q)
				must(err)
				seen := make(map[uint64]bool)
				for _, row := range res.GetRows().Rows {
					if seen[id(row)] {
						panic("duplicate descendant")
					}
					seen[id(row)] = true
				}
				if len(seen) != 2*width {
					panic("wrong descendant count")
				}
				for j := 1; j <= 2*width; j++ {
					if !seen[nodeID(root(i)+j)] {
						panic(fmt.Sprintf("root %d missing descendant %d", i, j))
					}
				}
			}
		}
	}
}
