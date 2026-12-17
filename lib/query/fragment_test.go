package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestCompileFragmentQueries(t *testing.T) {
	params := map[string]string{"root": "fragment-1:1", "scope": "fragment-2:1", "node": "node-1:1", "edge": "edge-1:1"}
	for _, test := range []struct{ name, text, operator string }{
		{"lookup", "FROM FRAGMENT($root) AS f RETURN f._id AS fragment_id", "Seek"},
		{"lookup by expression", "FROM FRAGMENT('fragment-1:1') AS f RETURN FRAGMENT(f._id)._id AS fragment_id", "Seek"},
		{"members", "FROM FRAGMENT($root) AS f MATCH MEMBER m IN FRAGMENT f RETURN m._id AS member_id", "Members"},
		{"nested", "FROM FRAGMENT($root) AS root MATCH FRAGMENT f NESTED IN root RETURN f._id AS fragment_id", "UniqueNestedFragments"},
		{"occurrences", "FROM FRAGMENT($root) AS root MATCH OCCURRENCE v IN HIERARCHY OF root WITH DEPTH AS depth RETURN v.'fragment'._id AS fragment_id, depth", "NestedFragments"},
		{"direct containing", "FROM EDGE($edge) AS x MATCH FRAGMENT f CONTAINING x DIRECTLY RETURN f._id AS fragment_id", "ReverseFragmentIndex(DIRECTLY"},
		{"transitive containing", "FROM NODE($node) AS x MATCH FRAGMENT f CONTAINING x TRANSITIVELY WITH DEPTH AS depth RETURN f._id AS fragment_id, depth", "ReverseFragmentIndex(TRANSITIVELY"},
		{"counts", "FROM FRAGMENT($root) AS root RETURN COUNT { MATCH MEMBER m IN FRAGMENT root } AS direct_members, COUNT { MATCH OCCURRENCE v IN HIERARCHY OF root } AS occurrences", "Size"},
		{"summary", "FROM FRAGMENT($root) AS root MATCH OCCURRENCE v IN HIERARCHY OF root WITH DEPTH AS depth RETURN SUM(COUNT { MATCH MEMBER m IN FRAGMENT v.'fragment' }) AS member_count, MAX(depth) AS max_depth", "Aggregate"},
		{"scope", "FROM NODE($node) AS a IN FRAGMENT($scope) { MATCH p = ACYCLIC (a)-->{1,4}(b) } RETURN p", "CheckFragmentMembership"},
		{"literal scope", "FROM NODE($node) AS a IN FRAGMENT('fragment-2:1') { MATCH p = ACYCLIC (a)-->{1,4}(b) } RETURN p", "CheckFragmentMembership"},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := query.CompileWithTextIDs("EXPLAIN "+test.text, nil, params)
			if err != nil {
				t.Fatal(err)
			}
			if got := plan.Explain().Physical; !strings.Contains(got, test.operator) {
				t.Fatalf("physical plan = %q, expected %q", got, test.operator)
			}
		})
	}
	for _, text := range []string{
		"FROM FRAGMENT $root AS f RETURN f._id",
		"FROM NODE($node) AS a IN FRAGMENT $scope { MATCH (a)-->(b) } RETURN b._id",
		"FROM FRAGMENT($node) AS f RETURN f._id",
		"FROM FRAGMENT($root) AS f MATCH MEMBER m IN FRAGMENT x RETURN m._id",
		"FROM NODE($node) AS a MATCH FRAGMENT f CONTAINING a RETURN f._id",
		"FROM NODE($node) AS a MATCH FRAGMENT a CONTAINING a DIRECTLY RETURN a._id",
		"FROM NODE($node) AS a MATCH FRAGMENT f CONTAINING a DIRECTLY WITH DEPTH AS f RETURN f._id",
		"FROM FRAGMENT($root) AS f MATCH FRAGMENT x CONTAINING f DIRECTLY RETURN x._id",
		"FROM FRAGMENT($root) AS f RETURN COUNT { MATCH MEMBER f IN FRAGMENT f } AS n",
		"FROM NODE($node) AS a RETURN COUNT { MATCH MEMBER m IN FRAGMENT a } AS n",
		"FROM NODE($node) AS a IN FRAGMENT($node) { MATCH (a)-->(b) } RETURN b._id",
	} {
		if plan, err := query.CompileWithTextIDs(text, nil, params); err == nil || plan != nil {
			t.Errorf("accepted invalid query %q", text)
		}
	}
}

func TestFragmentOperationCompilation(t *testing.T) {
	const root = "FROM FRAGMENT AS f "
	for _, tc := range []struct{ text, op string }{
		{root + "RETURN f._id", "ScanFragments"},
		{root + "WHERE f._id = 'fragment-1:1' RETURN f._id", "Seek"},
		{root + "MATCH MEMBER node IN FRAGMENT f RETURN node._id", "Members"},
		{root + "MATCH MEMBER EDGE x IN FRAGMENT f RETURN x._from", "EdgeMembers"},
		{root + "MATCH OCCURRENCE x IN HIERARCHY OF f MAX DEPTH 2 RETURN FRAGMENT_CHAIN(x) AS chain", "maxDepth=2"},
		{"FROM NODE AS n IN FRAGMENT('fragment-1:1') TRANSITIVELY MAX DEPTH 3 { MATCH (n)-->(b) } RETURN b", "CheckFragmentMembershipTransitively[maxDepth=3]"},
	} {
		plan, err := query.Compile("EXPLAIN "+tc.text, nil)
		if err != nil {
			t.Errorf("%s: %v", tc.text, err)
			continue
		}
		if !strings.Contains(plan.Explain().Physical, tc.op) {
			t.Errorf("%s: %+v", tc.text, plan.Explain())
		}
	}
	for _, text := range []string{
		root + "MATCH MEMBER NODE n IN FRAGMENT f WITH DEPTH AS d RETURN d",
		root + "MATCH FRAGMENT x NESTED IN f MAX DEPTH 0 RETURN x",
		root + "MATCH OCCURRENCE x IN HIERARCHY OF f MAX DEPTH 65 RETURN x",
		root + "RETURN MEMBER_UNION(f,f) AS both",
		root + "RETURN FRAGMENT_CHAIN(f) AS chain",
		root + "RETURN IS_SUBSET(f, f._id) AS sub",
		root + "RETURN TYPEOF(f._id) AS kind",
		"FROM NODE AS n RETURN SUBGRAPH(n) AS part",
		"FROM FRAGMENT_CYCLE(FRAGMENT('fragment-1:1')) AS x RETURN x",
		"FROM NODE AS n IN FRAGMENT('fragment-1:1') MAX DEPTH 3 { MATCH (n)-->(b) } RETURN b",
	} {
		if plan, err := query.Compile(text, nil); err == nil || plan != nil {
			t.Errorf("accepted %s", text)
		}
	}
}
