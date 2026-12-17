package query_test

import (
	"strings"
	"testing"

	"metagraph-db/lib/query"
)

func TestExplainFragmentPattern(t *testing.T) {
	const pattern = "(a {kind:'API'})-[e]->(b) WHERE e.active=TRUE"
	for _, condition := range []string{
		"f TRANSITIVELY MAX DEPTH 2 CONTAINS PATTERN { " + pattern + " }",
		"EXISTS { IN FRAGMENT f TRANSITIVELY MAX DEPTH 2 { MATCH " + pattern + " } }",
	} {
		plan, err := query.Compile("EXPLAIN FROM FRAGMENT AS f WHERE "+condition+" RETURN f._id", nil)
		if err != nil {
			t.Fatal(err)
		}
		explain := plan.Explain()
		if !strings.Contains(explain.Logical, "ContainsPatternTransitively[maxDepth=2]") ||
			!strings.Contains(explain.Physical, "FragmentSemiJoinTransitively[maxDepth=2]") ||
			!strings.Contains(explain.Physical, "FilterStartProperty") {
			t.Errorf("%s: %+v", condition, explain)
		}
	}
}
