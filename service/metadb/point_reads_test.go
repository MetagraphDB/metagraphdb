package metadb

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestPublishedPointPlan(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	s := &MetaDBService{Mdb: db}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run := func(q string) *pb.QueryResponse {
		t.Helper()
		res, err := s.Query(ctx, &pb.QueryRequest{Text: q})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	run("WRITE {CREATE NODE AS n SET a=0,b=0;}")
	const text = "FROM NODE('node-1:1') AS n RETURN n.a,n.b"
	run(text)
	limits := s.queryLimits()
	if s.points.lookup(text, limits) == nil {
		t.Fatal("point plan was not reused")
	}
	limits.WorkBudget++
	if s.points.lookup(text, limits) != nil {
		t.Fatal("changed limits reused plan")
	}
	// Every read uses the current generation. A cached plan may be shared
	// concurrently, but the projected values must come from the same WRITE.
	var readers sync.WaitGroup
	for range 12 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			var last int64
			for range 80 {
				res, err := s.Query(ctx, &pb.QueryRequest{Text: text})
				if err != nil {
					t.Error(err)
					return
				}
				v := res.GetRows().Rows[0].Values
				if a, b := v[0].GetInteger(), v[1].GetInteger(); a < last || a != b {
					t.Errorf("last %d, read %d %d", last, a, b)
					return
				}
				last = v[0].GetInteger()
			}
		}()
	}
	defer readers.Wait()
	for i := 1; i <= 20; i++ {
		run(fmt.Sprintf("WRITE {UPDATE NODE('node-1:1') SET a=%d,b=%d;}", i, i))
		if got := run(text).GetRows().Rows[0].Values[0].GetInteger(); got != int64(i) {
			t.Fatalf("after ACK %d got %d", i, got)
		}
	}
	for _, q := range []string{"FROM NODE AS n RETURN n.a", "EXPLAIN " + text, "PROFILE " + text} {
		run(q)
		if s.points.lookup(q, s.queryLimits()) != nil {
			t.Fatal("cached non-point plan", q)
		}
	}
}

func TestPointSlotCancellation(t *testing.T) {
	r := new(pointReads)
	ctx := context.Background()
	if err := r.acquire(ctx); err != nil {
		t.Fatal(err)
	}
	for len(r.slots) < cap(r.slots) {
		if err := r.acquire(ctx); err != nil {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.acquire(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for len(r.slots) > 0 {
		r.release()
	}
}

func TestPublishedPointPlanMinimumPosition(t *testing.T) {
	mc, sc := replicationFixture(t, "blocks")
	m, s := matrixDB(t, mc), matrixDB(t, sc)
	writer, reader := &MetaDBService{Mdb: m}, &MetaDBService{Mdb: s}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	write := func(q string) {
		t.Helper()
		if _, err := writer.Query(ctx, &pb.QueryRequest{Text: q}); err != nil {
			t.Fatal(err)
		}
	}
	write("WRITE {CREATE NODE AS n SET a=1;}")
	deliverPosition(t, m.Replication(), s.Replication())
	q := &pb.QueryRequest{Text: "FROM NODE('node-1:1') AS n RETURN n.a"}
	read := func(c context.Context, want int64) {
		t.Helper()
		res, err := reader.Query(c, q)
		if err != nil || res.GetRows().Rows[0].Values[0].GetInteger() != want {
			t.Fatalf("want %d got %v, %v", want, res, err)
		}
	}
	read(ctx, 1)
	if reader.points.lookup(q.Text, reader.queryLimits()) == nil {
		t.Fatal("expected reusable plan")
	}
	write("WRITE {UPDATE NODE('node-1:1') SET a=2;}")
	wait := metadata.NewIncomingContext(ctx, metadata.Pairs("metagraph-min-position", m.Replication().Position().Token()))
	short, stop := context.WithTimeout(wait, 30*time.Millisecond)
	defer stop()
	if _, err := reader.Query(short, q); status.Code(err) != codes.DeadlineExceeded {
		t.Fatal("plan bypassed position", err)
	}
	read(ctx, 1)
	deliverPosition(t, m.Replication(), s.Replication())
	read(wait, 2)
}
