package metadb

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestProtectedWriteProjection(t *testing.T) {
	for _, layout := range []string{"blocks", "keys"} {
		for _, ordered := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-%v", layout, ordered), func(t *testing.T) {
				_, a := secured(t, layout, ordered)
				check := func(text, name string, hits int64) {
					t.Helper()
					rows := a.run(text)
					if len(rows) != 1 || rows[0].Values[0].GetStringValue() != name || rows[0].Values[1].GetInteger() != hits {
						t.Fatalf("%s: %v", text, rows)
					}
				}
				check("WRITE { CREATE NODE AS a SET name='A'; CREATE NODE AS b SET name='B'; CREATE EDGE FROM a TO b AS e; MATCH (x)-->(y) UPDATE y SET hits=1; RETURN y.name,y.hits }", "B", 1)
				check("FROM NODE AS x MATCH (x)-->(y) RETURN y.name,y.hits", "B", 1)
				check("WRITE { LET a=NODE('node-1:1'); LET b=NODE('node-2:1'); REWIRE EDGE('edge-1:1') FROM b TO a; MATCH (x)-->(y) UPDATE y SET hits=2; RETURN y.name,y.hits }", "A", 2)
				check("FROM NODE AS x MATCH (x)-->(y) RETURN y.name,y.hits", "A", 2)
				check("WRITE { LET a=NODE('node-1:1'); LET b=NODE('node-2:1'); CREATE FRAGMENT FOR a AS f; ADD b TO f; ADD EDGE('edge-1:1') TO f; MATCH NODE AS n WHERE SIZE(MEMBERS(FRAGMENT(n._fragment)))=2 UPDATE n SET hits=3; RETURN n.name,n.hits }", "A", 3)
				check("WRITE { LET f=FRAGMENT('fragment-1:1'); REMOVE NODE('node-2:1') FROM f; MATCH NODE AS n WHERE SIZE(MEMBERS(FRAGMENT(n._fragment)))=1 UPDATE n SET hits=4; RETURN n.name,n.hits }", "A", 4)
				a.run("WRITE { LET f=FRAGMENT('fragment-1:1'); ADD NODE('node-1:1') TO f; }")
				a.call("WRITE { UPDATE NODE('node-1:1') SET hits=7; DELETE FRAGMENT('fragment-1:1') CASCADE; }", codes.FailedPrecondition)
				check("FROM NODE AS x MATCH (x)-->(y) RETURN y.name,y.hits", "A", 4)
			})
		}
	}
}

func TestProtectedPointBudget(t *testing.T) {
	svc, a := secured(t, "blocks", true)
	var setup strings.Builder
	setup.WriteString("WRITE {")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&setup, "CREATE NODE AS n%d SET name='N',phone='P';", i)
	}
	setup.WriteString("CREATE EDGE FROM n0 TO n1 AS e SET weight=42;}")
	a.run(setup.String())
	for _, q := range []string{"FROM NODE('node-1:1') AS n RETURN n.name", "FROM NODE AS n WHERE n._id='node-1:1' RETURN n.name", "FROM EDGE('edge-1:1') AS e RETURN e._id,e.weight"} {
		for _, prefix := range []string{"PROFILE ", "EXPLAIN ANALYZE "} {
			stats := map[string][]*pb.QueryValue{}
			for _, row := range a.run(prefix + q) {
				stats[row.Values[0].GetStringValue()] = row.Values
			}
			if len(stats["Prepare"]) == 0 || len(stats["Query"]) == 0 {
				t.Fatal(stats)
			}
			work := int(stats["Query"][3].GetInteger())
			if prepare := int(stats["Prepare"][3].GetInteger()); prepare == 0 || prepare >= work || work >= 100 || stats["Prepare"][4].GetInteger() > stats["Query"][4].GetInteger() {
				t.Fatal(stats)
			}
			svc.Mdb.Config.Query.WorkBudget = work
			a.count(1, q)
			svc.Mdb.Config.Query.WorkBudget = work - 1
			a.call(q, codes.ResourceExhausted)
			svc.Mdb.Config.Query.WorkBudget = 0
		}
	}
}

func TestAccessUpdateAndImplicitDelete(t *testing.T) {
	_, a := secured(t, "blocks", false)
	a.run("CREATE ROLE editor")
	a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
	a.run("GRANT editor TO worker")
	a.run("GRANT USAGE ON DOMAIN public TO editor")
	a.run("GRANT READ, UPDATE(name), DELETE ON OWNED NODE TO editor")
	a.run("WRITE { CREATE NODE AS a SET name='A'; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e; CREATE FRAGMENT FOR a AS f; ADD b TO f; }")
	b := a
	b.name = "worker"
	const explain = "EXPLAIN ACCESS FOR worker UPDATE (name) ON NODE 'node-1:1'"
	const update = "WRITE {UPDATE NODE('node-1:1') SET name='B';}"
	assertAllowed := func(want bool) {
		t.Helper()
		if s := a.run(explain)[0].Values[0].GetStringValue(); !strings.Contains(s, fmt.Sprintf("allowed=%t ", want)) {
			t.Fatal(s)
		}
	}
	assertAllowed(false)
	b.call(update, codes.PermissionDenied)
	if got := b.run("FROM NODE('node-1:1') AS a RETURN a.name"); len(got) != 1 || !got[0].Values[0].GetNull() {
		t.Fatal(got)
	}
	a.run("GRANT READ(name) ON OWNED NODE TO editor")
	assertAllowed(true)
	b.run(update)
	const remove = "WRITE { DELETE NODE('node-2:1'); }"
	b.call(remove, codes.PermissionDenied)
	a.run("GRANT EXPAND, EXCLUDE ON OWNED NODE TO editor")
	b.call(remove, codes.PermissionDenied)
	a.count(1, "FROM NODE AS a MATCH (a)-->(b) RETURN b._id")
	a.run("GRANT READ, DELETE ON OWNED EDGE TO editor")
	b.run(remove)
	a.count(1, "FROM NODE AS n RETURN n._id")
	a.count(0, "FROM EDGE AS e RETURN e._id")
}

func TestProtectedBatchDeleteBudget(t *testing.T) {
	svc, a := secured(t, "keys", true)
	var setup strings.Builder
	setup.WriteString("WRITE {")
	for i := 0; i < 320; i++ {
		fmt.Fprintf(&setup, "CREATE NODE AS n%d;", i)
	}
	setup.WriteString("}")
	a.run(setup.String())
	// Below the 51,360 visits required by a complete pre-scan per victim,
	// including room for the physical storage charges of the actual delete.
	svc.Mdb.Config.Query.WorkBudget = 32_000
	a.run("WRITE { MATCH NODE AS n DELETE n; }")
	a.count(0, "FROM NODE AS n RETURN n._id")
}

func (g accessGate) TryLock() bool {
	select {
	case g <- struct{}{}:
		return true
	default:
		return false
	}
}

func TestProtectedRequestCancelsWhileQueued(t *testing.T) {
	svc, a := secured(t, "blocks", true)
	if !svc.access.mu.TryLock() {
		t.Fatal("gate unavailable")
	}
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := svc.Query(ctx, &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id"})
		done <- err
	}()
	select {
	case err := <-done:
		svc.access.mu.Unlock()
		if status.Code(err) != codes.DeadlineExceeded {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		svc.access.mu.Unlock()
		t.Fatal("handler remained blocked after cancellation")
	}
	a.count(0, "FROM NODE AS n RETURN n._id")
}
