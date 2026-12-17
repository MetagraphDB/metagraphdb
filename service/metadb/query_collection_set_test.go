package metadb

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestCollectionSetOperators(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, client, "WRITE { CREATE NODE AS a SET title='London'; }", nil)
	for _, test := range []struct {
		condition string
		want      string
	}{
		{"[1, 1, 2] CONTAINS ALL [1, 1]", "yes"},
		{"[1, 2] CONTAINS ALL [2, 3]", "no"},
		{"[1, 2] CONTAINS ANY [3, 2]", "yes"},
		{"[1, 2] CONTAINS NONE [3, 4]", "yes"},
		{"[1, 1, 2] CONTAINS EXACTLY [2, 1]", "yes"},
		{"[1, 2] CONTAINS EXACTLY [2, 3]", "no"},
		{"[1] SUBSET OF [2, 1]", "yes"},
		{"[1] NOT SUBSET OF [2, 1]", "no"},
		{"[1] NOT INTERSECTS [2, 3]", "yes"},
		{"([1]) INTERSECTS ['1']", "no"},
		{"[{x:1, y:[2,3]}] INTERSECTS [{y:[2,3], x:1}]", "yes"},
		{"[] CONTAINS ALL []", "yes"},
		{"[] CONTAINS EXACTLY []", "yes"},
		{"[1] CONTAINS ANY []", "no"},
		{"[1] CONTAINS NONE []", "yes"},
		{"[] SUBSET OF [NULL]", "yes"},
		{"[NULL] SUBSET OF []", "no"},
		{"[NULL] CONTAINS ALL [1]", "unknown"},
		{"[1, NULL] CONTAINS ANY [1]", "yes"},
		{"[1] CONTAINS ALL [2, NULL]", "no"},
		{"[1] CONTAINS NONE [2, NULL]", "unknown"},
		{"[1, NULL] CONTAINS EXACTLY [1, NULL]", "unknown"},
		{"[1, NULL] CONTAINS EXACTLY [2]", "no"},
		{"NULL NOT CONTAINS ANY []", "unknown"},
		{"[] CONTAINS ANY NULL", "unknown"},
		{"[NULL] NOT INTERSECTS [1]", "unknown"},
		{"any.title CONTAINS any.title", "yes"},
	} {
		t.Run(test.condition, func(t *testing.T) {
			// Distinguish false from unknown by checking the negation too.
			q := "FROM NODE AS any RETURN CASE WHEN " + test.condition + " THEN 'yes' WHEN NOT (" + test.condition + ") THEN 'no' ELSE 'unknown' END AS result"
			rows := scalarQuery(t, client, q, nil)
			if len(rows) != 1 || rows[0].Values[0].GetStringValue() != test.want {
				t.Errorf("%s: got %v, want %s", q, rows, test.want)
			}
		})
	}
	for _, bad := range []string{
		"1 CONTAINS ALL [1]", "[1] CONTAINS 'x'", "[] INTERSECTS 2", "[] SUBSET []", "[] = []",
		"[] TRANSITIVELY CONTAINS ANY []", "[] CONTAINS ALL", "1 IN MEMBERS(FRAGMENT('fragment-1:1'))",
		"1 IN (FROM NODE AS x RETURN x)", "'bad' IN (FROM NODE AS x RETURN x._id)",
		"1 NOT IN (FROM NODE AS x RETURN x._id)",
		"FRAGMENT('fragment-1:1') CONTAINS NONE ['bad']", "FRAGMENT('fragment-1:1') CONTAINS EXACTLY [1]",
		"'bad' IN MEMBERS(FRAGMENT('fragment-1:1'))", "FRAGMENT('fragment-1:1') TRANSITIVELY MAX DEPTH 0 CONTAINS ALL []",
	} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n WHERE " + bad + " RETURN n._id"})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("expected invalid argument for %s, got %v", bad, err)
		}
	}
}

func TestCollectionSetFragments(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			scalarQuery(t, client, `WRITE {
				CREATE NODE AS a;
				CREATE NODE AS b;
				CREATE NODE AS c;
				CREATE EDGE FROM a TO c AS e;
				CREATE FRAGMENT FOR a AS f;
				CREATE FRAGMENT FOR b AS g;
				CREATE FRAGMENT FOR c AS h;
				ADD b TO f;
				ADD e TO f;
				ADD a TO g;
				ADD b TO g;
			}`, nil)
			params := map[string]*pb.QueryParameter{
				"ids": {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: []string{"node-2:1", "edge-1:1", "node-2:1"}}}},
				"typed": {Value: &pb.QueryParameter_List{List: &pb.QueryInputRow{Values: []*pb.QueryInputValue{
					{Value: &pb.QueryInputValue_GraphId{GraphId: "node-2:1"}},
					{Value: &pb.QueryInputValue_GraphId{GraphId: "edge-1:1"}},
				}}}},
			}
			const first, second, third = "fragment-1:1", "fragment-2:1", "fragment-3:1"
			for _, test := range []struct {
				condition string
				want      []string
			}{
				{"f CONTAINS ALL $ids", []string{first}},
				{"f CONTAINS EXACTLY $typed", []string{first}},
				{"f CONTAINS EXACTLY $ids", []string{first}},
				{"f NOT CONTAINS ANY $ids", []string{third}},
				{"MEMBERS(f) INTERSECTS ['node-2:1']", []string{first, second}},
				{"['edge-1:1'] SUBSET OF MEMBERS(f)", []string{first}},
				{"f CONTAINS ANY [EDGE('edge-1:1')]", []string{first}},
				{"f CONTAINS ALL FRAGMENT('fragment-1:1')", []string{first}},
				{"f CONTAINS NONE ['node-3:1']", []string{first, second, third}},
				{"f CONTAINS EXACTLY []", []string{third}},
				{"f CONTAINS ALL []", []string{first, second, third}},
				{"'node-2:1' IN MEMBERS(f)", []string{first, second}},
				{"'edge-1:1' NOT IN MEMBERS(f)", []string{second, third}},
				{"NULL NOT IN MEMBERS(f)", []string{third}},
				{"'node-2:1' NOT IN MEMBERS(FRAGMENT('fragment-99:1'))", nil},
				{"'node-2:1' IN (FROM MEMBERS(f) AS m RETURN m._id)", []string{first, second}},
				{"f NOT CONTAINS ALL FRAGMENT('fragment-99:1')", nil},
				{"f TRANSITIVELY CONTAINS EXACTLY ['node-1:1', 'node-2:1', 'edge-1:1']", []string{first, second}},
				{"f TRANSITIVELY MAX DEPTH 1 CONTAINS ALL $ids", []string{first}},
				{"f TRANSITIVELY MAX DEPTH 2 CONTAINS ALL $ids", []string{first, second}},
				{"f TRANSITIVELY CONTAINS NONE ['node-3:1']", []string{first, second, third}},
				{"ALL(id IN $ids WHERE id IN MEMBERS(f))", []string{first}},
				{"f CONTAINS ALL COLLECT { FROM NODE AS n WHERE n._id='node-2:1' RETURN n._id }", []string{first, second}},
				{"f._id IN (FROM FRAGMENT AS other WHERE other CONTAINS ANY ['node-1:1'] RETURN other._id)", []string{second}},
			} {
				t.Run(test.condition, func(t *testing.T) {
					var got []string
					for _, row := range scalarQuery(t, client, "FROM FRAGMENT AS f WHERE "+test.condition+" RETURN f._id", params) {
						got = append(got, row.Values[0].GetGraphIdText())
					}
					slices.Sort(got)
					if !slices.Equal(got, test.want) {
						t.Errorf("got %v, want %v", got, test.want)
					}
				})
			}
			rows := scalarQuery(t, client, `WRITE {
				LET owner = NODE('node-3:1');
				LET child = NODE('node-2:1');
				CREATE FRAGMENT IF NOT EXISTS FOR owner AS f;
				ADD child TO f;
				UPDATE owner SET seen = CASE WHEN child._id IN MEMBERS(f) AND f CONTAINS ALL [child._id] THEN 1 ELSE 0 END;
				REMOVE child FROM f;
				UPDATE owner SET gone = CASE WHEN child._id NOT IN MEMBERS(f) AND f CONTAINS EXACTLY [] THEN 1 ELSE 0 END;
				RETURN owner.seen, owner.gone
			}`, nil)
			if len(rows) != 1 || rows[0].Values[0].GetInteger() != 1 || rows[0].Values[1].GetInteger() != 1 {
				t.Errorf("stale membership during WRITE: %v", rows)
			}
			plan, err := client.Query(context.Background(), &pb.QueryRequest{Text: "EXPLAIN FROM FRAGMENT AS f WHERE f TRANSITIVELY MAX DEPTH 2 CONTAINS ALL [] RETURN f._id"})
			if err != nil || !strings.Contains(plan.GetExplanation().GetPhysical(), "TRANSITIVELY MAX DEPTH 2 CONTAINS ALL") {
				t.Errorf("unexpected plan %v, %v", plan, err)
			}
		})
	}
}

func TestCollectionSetBudget(t *testing.T) {
	for _, limits := range []config.QueryLimits{{SortMaxBytes: 1}, {WorkBudget: 2}} {
		db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "keys", MachineID: 1}})
		client := newQueryTestClient(t, &MetaDBService{Mdb: db})
		scalarQuery(t, client, "WRITE { CREATE NODE AS a; }", nil)
		db.Config.Query = limits
		res, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n WHERE [1,2] INTERSECTS [1,2] RETURN n._id"})
		if status.Code(err) != codes.ResourceExhausted || res != nil {
			t.Errorf("limits %+v, got %v %v", limits, res, err)
		}
	}
}
