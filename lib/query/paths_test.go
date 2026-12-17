package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestPathTraversalValidation(t *testing.T) {
	const start = "FROM NODE('node-1:1') AS a "
	for _, q := range []string{
		"MATCH p = ALL SHORTEST PATHS (a)-[e]->{1,3}(b) WEIGHT BY unknown.cost RETURN p",
		"MATCH p = SHORTEST PATH (a)-->(b) WEIGHT BY _id RETURN p",
		"MATCH p = TRAIL (a)-->(b) WEIGHT BY cost RETURN p",
		"MATCH p = WALK (a)-->{0,2}(b) RETURN p",
		"MATCH p = CYCLE (a)-[e]->(b) EACH WHERE p._id IS NULL RETURN p",
		"MATCH p = ACYCLIC (a)-[e]->(b) EACH WHERE e.open=true RETURN e",
		"MATCH p = ACYCLIC (a)-[a]->(b) RETURN p",
		"MATCH p = TRAIL (a)-[e {cost:1,cost:2}]->(b) RETURN p",
		"MATCH p = TRAIL (a)--(b) RETURN IN_DEGREE(p) AS n",
		"MATCH p = TRAIL (a)--(b) RETURN EDGES(b) AS n",
		"OPTIONAL MATCH p = SHORTEST (x)-->(b) RETURN p",
		"WITH a AS x MATCH p = TRAIL (x)-->(b) MATCH p = TRAIL (b)-->(c) RETURN p",
	} {
		if plan, err := query.Compile(start+q, nil); err == nil || plan != nil {
			t.Errorf("unexpected plan for %s: %v, %v", q, plan, err)
		}
	}
	for _, q := range []string{
		"MATCH p = TRAIL (a)<-[e {road:true}]-{1,3}(b) EACH WHERE e.open=true RETURN p",
		"OPTIONAL MATCH p = CYCLE (a)-->{1,4}(a) RETURN a,p",
		"MATCH p = ALL SHORTEST (a)-[e]-{0,3}(b) WEIGHT BY e.cost RETURN p",
		"MATCH (a)-[e {source:$id}]->(b {age:7,label:'A'}) RETURN b",
	} {
		plan, err := query.CompileWithTextIDs("EXPLAIN "+start+q, nil, map[string]string{"id": "node-1:1"})
		if err != nil {
			t.Errorf("%s: %v", q, err)
			continue
		}
		if strings.Contains(plan.Explain().Physical, "node-1:1") {
			t.Error(plan.Explain())
		}
	}
}
