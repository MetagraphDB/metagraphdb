package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestNestingCompiler(t *testing.T) {
	var inputs query.Inputs
	inputs.Limits.MatchMaxDepth = 4
	for _, text := range []string{
		"FROM EDGE AS p MATCH (p) >> (x) RETURN x",
		"FROM NODE AS a MATCH [a] << (x) RETURN x",
		"FROM EDGE AS p MATCH [p]-->(x) RETURN x",
		"FROM NODE AS a MATCH (a) >> [] RETURN a",
		"FROM NODE AS a MATCH (a) >> [a] RETURN a",
		"FROM NODE AS a MATCH (a) >>* (x) RETURN x",
		"FROM NODE AS a MATCH (a) >>{2,} (x) RETURN x",
		"FROM NODE AS a MATCH (a) >>{2,1} (x) RETURN x",
		"FROM NODE AS a MATCH (a) >>{5} (x) RETURN x",
		"FROM NODE AS a MATCH (a) >>{4} (x)-->(b) RETURN x",
		"FROM NODE AS a MATCH (a) > > (x) RETURN x",
		"FROM NODE AS a MATCH (a) >> (x) WITH DEPTH AS x RETURN x",
		"FROM NODE AS a MATCH (a) >> (x), (a) >> (b) WITH DEPTH AS d RETURN d",
		"FROM NODE AS a MATCH (a) >> (x)-->(b) WITH DEPTH AS d RETURN d",
		"FROM NODE AS a IN FRAGMENT FRAGMENT(a._fragment) {MATCH (a) >> (b)} RETURN b",
		"FROM NODE AS a WHERE EXISTS {MATCH (a) >> (x) WITH DEPTH AS d} RETURN a",
		"WRITE {CREATE NODE AS a; ADD (a) >>{1} (a);}",
		"WRITE {CREATE NODE AS a; ADD (a) >> (x);}",
		"WRITE {CREATE NODE AS a; ADD (a) >> [a];}",
		"WRITE {CREATE NODE AS a; REMOVE (a) >> (a) >> (a);}",
		"WRITE {CREATE NODE AS a; MATCH (a) >> (x) WITH DEPTH AS d UPDATE x SET q=1;}",
	} {
		if _, err := query.CompileRequest(text, inputs); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
	for _, q := range []string{
		"FROM NODE AS n MATCH (n)>>{4}(x),(n)>>{4}[y] RETURN x,y",
		"FROM NODE AS n MATCH (n)>>[e] WITH e AS rel MATCH [rel] << (a) RETURN a",
		"FROM EDGE AS e MATCH (src)-[e]->(dst) RETURN src,dst",
		"FROM NODE AS n WHERE n.x<=1 AND n.y>=2 AND n.a<>n.b AND n.label='<< >>' MATCH (n)<--(s) RETURN s",
	} {
		if _, err := query.CompileRequest(q, inputs); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	rules, err := query.ParseEntityType("CREATE TYPE Payment ON EDGE EXPLICIT (weight int)", inputs.Limits)
	if err != nil {
		t.Fatal(err)
	}
	inputs.EntityTypes = map[string]*query.Constraint{rules[0].Name: rules[0]}
	p, err := query.CompileRequest("EXPLAIN MATCH [p:Payment] >>{1,2} [s:Payment] << [p] WITH DEPTH AS d RETURN s,d", inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"ExpandHierarchy", "CheckMembership", "WithDepth", "FilterEdgeType"} {
		if !strings.Contains(p.Explain().Physical, label) {
			t.Fatal(p.Explain())
		}
	}
}
