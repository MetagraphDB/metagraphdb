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

func TestNestingScanHint(t *testing.T) {
	const source = "FROM NODE('node-1:1') AS a "
	const scan = source + "MATCH (a) >> (n) RETURN n._id AS id"
	for _, tc := range []struct {
		text string
		kind query.MemberRead
	}{
		{scan, query.FullMemberRead},
		{scan + " LIMIT 1", query.ShortMemberRead},
		{scan + " ORDER BY id LIMIT 1", query.FullMemberRead},
		{source + "MATCH (a) >>{1,3} (n) RETURN COUNT(*) AS c LIMIT 1", query.FullMemberRead},
		{source + "OPTIONAL MATCH (a) >> [e] RETURN e._id", query.FullMemberRead},
		{source + "MATCH (a) << [e] MATCH [e] >> (n) RETURN n._id", query.FullMemberRead},
		{source + "MATCH (a) <<{1,3} (n) RETURN n._id", query.NoMemberRead},
		{source + "MATCH (a) >>{0} (n) RETURN n._id", query.NoMemberRead},
		{source + "MATCH (a)-[e]->(n), (a) >> (n) RETURN n._id", query.NoMemberRead},
		{source + "WHERE EXISTS { MATCH (a) >> (x) } RETURN a._id", query.NoMemberRead},
		{source + "CALL { FROM NODE AS b MATCH (b) >> (n) RETURN COUNT(*) AS c } RETURN c LIMIT 1", query.FullMemberRead},
		{source + "RETURN a._id AS id UNION ALL " + scan, query.FullMemberRead},
		{"EXPLAIN " + scan, query.NoMemberRead},
		{"WRITE { LET a=NODE('node-1:1'); MATCH (a) >> (x) UPDATE x SET hits=1; }", query.NoMemberRead},
	} {
		p, err := query.Compile(tc.text, nil)
		if err != nil {
			t.Errorf("%s: %v", tc.text, err)
			continue
		}
		if p.MemberRead() != tc.kind {
			t.Errorf("%s: got %d, want %d", tc.text, p.MemberRead(), tc.kind)
		}
	}
}
