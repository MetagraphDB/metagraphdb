package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestCompileGroupsAndDistinct(t *testing.T) {
	const source = "FROM NODE AS n "
	for _, q := range []string{
		"RETURN n.kind AS k GROUP BY n.kind",
		"RETURN n.kind AS k, COUNT(*) AS total GROUP BY k HAVING total > 1 ORDER BY COUNT(*) DESC",
		"RETURN n.kind AS k GROUP BY k HAVING COUNT(*) > 1",
		"RETURN COUNT(*) AS total, COUNT(DISTINCT n._id) AS ids",
		"RETURN COUNT { MATCH (n)-->(b) WHERE b.score > 9 } AS high",
		"MATCH (n)-[e]->(b) RETURN b.kind, SUM(e.cost) AS total GROUP BY b.kind",
		"MATCH (n)-->(b) RETURN DISTINCT n._id",
		"MATCH WALK (n)-->{0,2}(b) RETURN DISTINCT n._id,b._id",
		"MATCH p = ACYCLIC (n)-->{1,5}(b) RETURN DISTINCT p",
		"MATCH (n)-[e]->(b), (n)-->(c) RETURN DISTINCT b.kind, c.kind",
	} {
		p, err := query.Compile("EXPLAIN "+source+q, nil)
		if err != nil {
			t.Errorf("%s: %v", q, err)
			continue
		}
		if plan := p.Explain(); plan.Physical == "" || p.Aggregate() && !strings.Contains(plan.Physical, "Aggregate") {
			t.Errorf("plan %s: %v", q, plan)
		}
	}
	for _, q := range []string{
		"RETURN COUNT(DISTINCT *) AS n",
		"RETURN MIN(n) AS total",
		"RETURN SUM(string(n.qty)) AS amount",
		"RETURN COUNT(SUM(n.qty)) AS amount",
		"RETURN n.kind AS k, COUNT(*) AS total GROUP BY n.other",
		"RETURN n.kind AS k HAVING k > 1",
		"RETURN n.kind AS k GROUP BY k HAVING other > 1",
		"RETURN DISTINCT n.kind ORDER BY n._id",
		"RETURN n.kind AS k GROUP BY COUNT(*)",
		"RETURN COUNT { MATCH (n)-->(b) } AS total, b",
		"WHERE COUNT(*) > 0 RETURN n",
	} {
		if _, err := query.Compile(source+q, nil); err == nil {
			t.Errorf("accepted %q", q)
		}
	}
}
