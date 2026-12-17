package query_test

import (
	"errors"
	"strings"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/query"
)

func TestCompileSetList(t *testing.T) {
	p, err := query.Compile(`EXPLAIN WRITE {
 CREATE NODE AS n SET n.qwe=10, n.foo='bar';
 CREATE NODE AS m;
 CREATE EDGE FROM n TO m AS e SET e.'two words'=n.foo, weight=12;
 UPDATE n SET qwe=20, n.foo='baz';
 UPDATE EDGE('edge-1:1') SET x=1, y=2;
 }`, nil)
	if err != nil {
		t.Fatal(err)
	}
	steps := p.Write().Steps()
	if len(steps) != 11 || steps[1].Target.Slot != 0 || steps[5].Target.Slot != 2 || steps[5].Attribute != "two words" || steps[10].Target.Slot != -1 {
		t.Fatalf("steps: %+v", steps)
	}
	if got := p.Explain().Physical; strings.Count(got, "SetAttribute") != 8 || strings.Contains(got, "bar") {
		t.Fatal(got)
	}
}

func TestSetListRejectsInvalidTargetsAndNames(t *testing.T) {
	for _, cmd := range []string{
		"CREATE NODE AS n SET", "CREATE NODE AS n SET n.x=1,",
		"CREATE NODE AS n SET other.x=1", "CREATE NODE AS n SET n._id=1",
		"CREATE NODE AS n SET n.x=1,'x'=2", "CREATE NODE AS n SET n.'x'=1,n.x=2",
		"CREATE NODE AS n SET n.x=1 n.y=2", "CREATE NODE AS n SET n.x=",
		"CREATE NODE AS n; CREATE EDGE FROM a TO n AS e SET a.x=1",
		"CREATE FRAGMENT FOR a AS f SET f.x=1", "UPDATE a SET a.x=1, x=2",
		"UPDATE a SET a.x=1,b.y=2", "UPDATE a SET x=1,a.'_id'=2",
		"UPDATE NODE('node-1:1') SET a.x=1",
	} {
		_, err := query.Compile("WRITE { CREATE NODE AS a; CREATE NODE AS b; "+cmd+"; }", nil)
		var ce *query.CompileError
		if !errors.As(err, &ce) || ce.Limit {
			t.Errorf("%s: %v", cmd, err)
		}
	}
}

func TestSetListWriteLimit(t *testing.T) {
	const text = "WRITE FOR r IN $rows { CREATE NODE AS n SET n.a=1,b=2; UPDATE n SET c=3, n.d=4; }"
	inputs := query.Inputs{Limits: config.QueryLimits{WriteMaxSteps: 10}, Batches: map[string]query.InputBatch{"rows": {Rows: [][]query.InputValue{nil, nil}}}}
	if _, err := query.CompileRequest(text, inputs); err != nil {
		t.Fatal(err)
	}
	inputs.Limits.WriteMaxSteps--
	_, err := query.CompileRequest(text, inputs)
	var ce *query.CompileError
	if !errors.As(err, &ce) || !ce.Limit {
		t.Fatalf("missing limit: %v", err)
	}
}
