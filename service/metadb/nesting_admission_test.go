package metadb

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/service/metadb/pb"
)

func TestNestingReadAdmission(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	s := &MetaDBService{Mdb: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := func(text string) int {
		t.Helper()
		res, err := s.Query(ctx, &pb.QueryRequest{Text: text})
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return len(res.GetRows().GetRows())
	}
	run(nestedEdges)
	const down = "FROM NODE('node-1:1') AS a MATCH (a) >>{3} (x) RETURN x.name"
	if run(down) != 1 || s.members.slots != nil {
		t.Fatal("uncontended reads should bypass admission")
	}
	// Fill every expansion slot while simulating an outstanding writer.
	s.writers.Add(1)
	for s.members.slots == nil || len(s.members.slots) < cap(s.members.slots) {
		if err := s.members.acquire(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	short, stop := context.WithTimeout(ctx, 40*time.Millisecond)
	_, err := s.Query(short, &pb.QueryRequest{Text: down})
	stop()
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("queued request: %v", err)
	}
	// Independent reads and writes must not require the occupied slots.
	if run(down+" LIMIT 1") != 1 || run("FROM NODE('node-3:1') AS n RETURN n.name") != 1 ||
		run("FROM NODE('node-3:1') AS n MATCH (n) <<{3} (a) RETURN a._id") != 1 {
		t.Fatal("short read lost result")
	}
	if s.shortMembers.slots == nil || len(s.shortMembers.slots) != 0 {
		t.Fatal("short expansion did not use and release its own slot")
	}
	for len(s.shortMembers.slots) < cap(s.shortMembers.slots) {
		if err := s.shortMembers.acquire(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	// A write can complete with both queues occupied.
	run("WRITE { LET p=EDGE('edge-1:1'); LET r=EDGE('edge-2:1'); LET b=NODE('node-2:1'); MOVE [p] >> [r] TO (b); }")
	if s.writers.Load() != 1 {
		t.Fatal("unbalanced writer counter")
	}
	// Leave exactly one slot. All steps within a request share its admission.
	s.members.release()
	if run(down) != 0 || run("FROM NODE('node-2:1') AS b MATCH (b) >> [r] >> (x) RETURN x.name") != 1 {
		t.Fatal("read after acknowledged MOVE used stale membership")
	}
	if len(s.members.slots) != cap(s.members.slots)-1 {
		t.Fatal("leaked read slot")
	}
	s.writers.Add(-1)
	if run(down+" LIMIT 1") != 0 {
		t.Fatal("uncontended short read used stale snapshot")
	}
	for len(s.shortMembers.slots) > 0 {
		s.shortMembers.release()
	}
	for len(s.members.slots) > 0 {
		s.members.release()
	}
}

func TestNestingReadAdmissionConcurrentMove(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	s := &MetaDBService{Mdb: db}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := func(text string) *pb.QueryResponse {
		res, err := s.Query(ctx, &pb.QueryRequest{Text: text})
		if err != nil {
			t.Errorf("%s: %v", text, err)
		}
		return res
	}
	run("WRITE { CREATE NODE AS a; CREATE NODE IN a AS b; CREATE NODE IN a AS c; CREATE NODE IN b AS x SET name='one'; }")
	const read = "FROM NODE('node-1:1') AS a MATCH (a) >> (p) >> (x) RETURN x.name"
	const prefix = "WRITE { LET b=NODE('node-2:1'); LET c=NODE('node-3:1'); LET x=NODE('node-4:1'); "
	// A mixed snapshot could report zero or two rows. A two-step pattern
	// retains both paths, unlike a deduplicated recursive target.
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for range 30 {
				rows := run(read).GetRows().GetRows()
				if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "one" {
					t.Errorf("inconsistent read: %v", rows)
					return
				}
			}
		}()
	}
	close(start)
	for range 12 {
		run(prefix + "MOVE (b) >> (x) TO (c); }")
		run(prefix + "MOVE (c) >> (x) TO (b); }")
	}
	wg.Wait()
	if s.writers.Load() != 0 || len(s.members.slots) != 0 {
		t.Fatal("unbalanced admission after concurrent reads")
	}
}
