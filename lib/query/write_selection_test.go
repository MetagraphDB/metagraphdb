package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestWriteSelectionPlan(t *testing.T) {
	cases := []struct{ stmt, op string }{
		{"MATCH (n)-[r]->(m) WHERE m.status='secret' DELETE r", "DistinctTargets"},
		{"MATCH EDGE AS r UPDATE r SET score=0", "MatchTargets"},
		{"MATCH FRAGMENT AS f DELETE f CASCADE", "DeleteEntity"},
		{"CREATE FRAGMENT FOR NODE('node-1:1') WITH MEMBERS { MATCH (n) WHERE n.enabled=TRUE RETURN n } AS f", "DistinctTargets"},
		{"MERGE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') KEY name='secret' AS e", "MergeEdge"},
		{"UPDATE IF EXISTS NODE('node-1:1') SET {label:'secret'}", "Conditional(SetAttribute)"},
		{"REWIRE EDGE('edge-1:1') FROM NODE('node-1:1') TO NODE('node-2:1')", "RewireEdge"},
		{"COPY EDGE('edge-1:1') AS e", "CopyEntity"},
	}
	for _, tc := range cases {
		plan, err := query.Compile("EXPLAIN WRITE { "+tc.stmt+"; }", nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.stmt, err)
		}
		if got := plan.Explain().Physical; !strings.Contains(got, tc.op) || strings.Contains(got, "secret") {
			t.Fatalf("%s: %s", tc.stmt, got)
		}
	}
}

func TestWriteSelectionRejectsInvalidStatements(t *testing.T) {
	for _, text := range []string{
		"MATCH (n) UPDATE x SET v=0",
		"MATCH FRAGMENT AS f UPDATE f SET v=1",
		"MATCH (n)-->(m) UPDATE n SET v=m.x",
		"MATCH (n) DELETE n; RETURN x",
		"MERGE NODE KEY name=NULL AS n",
		"MERGE NODE KEY name='a' AS n SET {name:'b'}",
		"COPY FRAGMENT('fragment-1:1') AS f",
		"CREATE FRAGMENT FOR NODE('node-1:1') WITH MEMBERS { MATCH FRAGMENT AS f RETURN f } AS g",
		"REWIRE NODE('node-1:1') FROM NODE('node-1:1') TO NODE('node-2:1')",
		"MOVE NODE('node-1:1') FROM FRAGMENT('fragment-1:1') TO NODE('node-2:1')",
		"CREATE NODE AS n SET {}",
		"CREATE NODE AS n SET {a:1,a:2}",
		"CREATE NODE AS n SET {a:[1]}",
		"CREATE NODE AS n SET {_id:1}",
	} {
		if _, err := query.Compile("WRITE { "+text+"; }", nil); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}
