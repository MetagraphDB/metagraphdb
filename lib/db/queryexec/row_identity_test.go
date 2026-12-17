package queryexec

import (
	"math"
	"testing"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestRowIdentity(t *testing.T) {
	id := graphid.GraphID{EntityId: 7, MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE}
	str := func(s string) Cell { return Cell{Type: query.TYPE_STRING, String: s} }
	bag := func(x, y Cell) Cell {
		return Cell{Type: query.TYPE_PROPERTIES, Properties: &Properties{Values: map[string]Cell{"x": x, "y": y}}}
	}
	list := func(items ...Cell) Cell { return Cell{Type: query.TYPE_LIST, List: items} }
	a, b := str("a"), str("b")
	for _, tc := range []struct {
		left, right []Cell
		same        bool
	}{
		{[]Cell{a, b}, []Cell{str("ab")}, false},
		{[]Cell{str("a\x00"), b}, []Cell{a, str("\x00b")}, false},
		{[]Cell{{Type: query.TYPE_INTEGER, Null: true}}, []Cell{{Type: query.TYPE_NULL, Null: true}}, true},
		{[]Cell{{Type: query.TYPE_NODE, GraphID: id}}, []Cell{{Type: query.TYPE_MEMBER, GraphID: id}}, true},
		{[]Cell{{Type: query.TYPE_NODE, GraphID: id}}, []Cell{{Type: query.TYPE_GRAPH_ID, GraphID: id}}, false},
		{[]Cell{{Type: query.TYPE_FLOAT, Float64: math.Copysign(0, -1)}}, []Cell{{Type: query.TYPE_FLOAT}}, true},
		{[]Cell{list(a, b)}, []Cell{list(b, a)}, false},
		{[]Cell{list(a), b}, []Cell{list(a, b)}, false},
		{[]Cell{bag(a, b)}, []Cell{bag(a, b)}, true},
		{[]Cell{bag(a, b)}, []Cell{bag(b, a)}, false},
	} {
		if (rowIdentity(tc.left) == rowIdentity(tc.right)) != tc.same {
			t.Fatalf("incorrect identity: %v vs %v", tc.left, tc.right)
		}
	}
}
