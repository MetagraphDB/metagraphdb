package query_test

import (
	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"testing"
)

func TestParseConstraint(t *testing.T) {
	const prefix = "CREATE CONSTRAINT price ON NODE AS n "
	good := []string{
		"WHERE n.kind='order' REQUIRE n.cost IS NOT NULL",
		"REQUIRE n.cost UNIQUE",
		"REQUIRE n.cost IS TYPE decimal",
		"REQUIRE CHECK (n.cost IS NULL OR n.cost BETWEEN 0 AND 10)",
		"REQUIRE CHECK (COALESCE(n.cost,0) > -1)",
	}
	for _, text := range good {
		c, err := query.ParseConstraint(prefix+text, config.QueryLimits{})
		if err != nil || c.Name != "PRICE" || c.Kind != graphid.ENTITY_TYPE_NODE {
			t.Fatalf("%s: %+v, %v", text, c, err)
		}
	}
	for _, text := range []string{
		"REQUIRE n._id UNIQUE",
		"REQUIRE n.cost IS TYPE unknown",
		"REQUIRE n.cost NOT NULL; DELETE n",
		"REQUIRE CHECK (n.cost > $missing)",
		"REQUIRE CHECK (NODE('node-1:1').price > 0)",
		"REQUIRE CHECK (DEGREE(n)>0)",
		"WHERE EXISTS { MATCH (n)-->(b) } REQUIRE n.x UNIQUE",
		"REQUIRE n._fragment NOT NULL",
		"REQUIRE x.name UNIQUE",
	} {
		if _, err := query.ParseConstraint(prefix+text, config.QueryLimits{}); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}

func TestParseEntityType(t *testing.T) {
	const prefix = "CREATE TYPE sale ON NODE AS n WHERE n.kind='order' "
	rules, err := query.ParseEntityType(prefix+"(price decimal NOT NULL, due date);", config.QueryLimits{})
	if err != nil || len(rules) != 2 || rules[0].Name != "SALE" || !rules[0].NotNull || rules[0].Type != query.TYPE_DECIMAL || rules[1].NotNull || rules[1].Type != query.TYPE_DATE {
		t.Fatal(rules, err)
	}
	for _, input := range []string{"()", "(foo unknown)", "(foo int,foo int)", "(_id int)", "(foo int,)", "(a int); DROP TYPE sale"} {
		if _, err := query.ParseEntityType(prefix+input, config.QueryLimits{}); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestExplicitTypeDefinition(t *testing.T) {
	limits := config.QueryLimits{}
	const valid = "CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL, due date)"
	def, err := query.ParseEntityType(valid, limits)
	if err != nil || len(def) != 2 || !def[0].Explicit || !def[1].Explicit || def[0].Name != "ORDER" || def[0].Filter != nil {
		t.Fatal(def, err)
	}
	for _, text := range []string{
		"CREATE TYPE Order ON NODE EXPLICIT WHERE n.x=1 (x int)",
		"CREATE TYPE Order ON NODE AS n EXPLICIT (x int)",
		"CREATE TYPE Order ON FRAGMENT EXPLICIT (x int)",
		"CREATE TYPE Order ON NODE EXPLICIT ()",
		"CREATE TYPE Order ON NODE EXPLICIT (x int, x string)",
		"CREATE TYPE Order ON NODE AS n WHERE n IS TYPE Other (x int)",
	} {
		if _, err := query.ParseEntityType(text, limits); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}
