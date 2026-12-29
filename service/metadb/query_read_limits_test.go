package metadb

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestReadPagesWithinBudget(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		t.Run(fmt.Sprintf("ordered-%v", ordered), func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: "blocks", PebbleEntityIDKeys: ordered}}
			svc := &MetaDBService{Mdb: openQueryContractDatabase(t, conf)}
			ctx := context.Background()
			run := func(q string) *pb.QueryRows {
				t.Helper()
				r, err := svc.Query(ctx, &pb.QueryRequest{Text: q, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
					TypedParameters: map[string]*pb.QueryParameter{
						"target": {Value: &pb.QueryParameter_GraphId{GraphId: "node-251:1"}},
					},
				})
				if err != nil {
					t.Fatalf("%s: %v", q, err)
				}
				return r.GetRows()
			}
			check := func(q string, want ...string) {
				t.Helper()
				if got := fragmentRowStrings(t, run(q)); !slices.Equal(got, want) {
					t.Errorf("%s: got %v, want %v", q, got, want)
				}
			}
			check("FROM NODE AS n RETURN COUNT(*) AS c", "0")
			var setup strings.Builder
			setup.WriteString("WRITE {")
			for i := 1; i <= 256; i++ {
				fmt.Fprintf(&setup, " CREATE NODE AS n%d;", i)
			}
			setup.WriteString(" CREATE EDGE FROM n1 TO n2 AS a; CREATE EDGE FROM n1 TO n2 AS b; }")
			run(setup.String())
			run("WRITE { DELETE NODE('node-249:1'); DELETE NODE('node-254:1'); }")
			run("CREATE VIEW all_nodes AS FROM NODE AS n RETURN n._id AS ident")
			run("CREATE VIEW two_nodes AS FROM NODE AS n RETURN n._id AS ident LIMIT 2")
			first := "FROM NODE AS n RETURN DISTINCT n._id ORDER BY n._id DESC LIMIT 3"
			next := "FROM NODE AS n WHERE n._id < 'node-253:1' RETURN DISTINCT n._id ORDER BY n._id DESC LIMIT 3"
			conf.Query.SortMaxBytes = 64 << 10
			if ordered {
				conf.Query.WorkBudget = 6
				conf.Query.SortMaxBytes = 1
			}
			check(first, "node-256:1", "node-255:1", "node-253:1")
			check(next, "node-252:1", "node-251:1", "node-250:1")
			check("FROM NODE AS n WHERE 'node-250:1' > n._id RETURN n._id ORDER BY n._id DESC LIMIT 2", "node-248:1", "node-247:1")
			check("FROM NODE AS n WHERE n._id < 'node-1:1' RETURN n._id ORDER BY n._id DESC LIMIT 2")
			check("FROM EDGE AS e RETURN DISTINCT e._id ORDER BY e._id DESC LIMIT 2", "edge-2:1", "edge-1:1")
			conf.Query = config.QueryLimits{}
			// MATCH duplicates the target. The direct-ID simplification cannot apply.
			check("FROM NODE AS n MATCH (n)-->(m) RETURN DISTINCT m._id ORDER BY m._id DESC", "node-2:1")
			check("FROM NODE AS n RETURN COUNT(*) AS c", "254")
			check("FROM NODE AS n WHERE n._id > 'node-250:1' RETURN COUNT(*) AS c", "5")
			check("FROM EDGE AS e RETURN COUNT(*) AS c", "2")
			// The wire cap must win long before the scan exhausts a budget
			// of 64 visits. A check only at the end would return WORK_BUDGET.
			conf.Query.WorkBudget = 64
			conf.System.QueryResultMaxBytes = 128
			for _, format := range []pb.QueryGraphIdFormat{pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_UNSPECIFIED, pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT} {
				out, err := svc.Query(ctx, &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id", GraphIdFormat: format})
				if out != nil || status.Code(err) != codes.ResourceExhausted {
					t.Fatal("expected an early wire budget rejection", out, err)
				}
				var reason string
				for _, detail := range status.Convert(err).Details() {
					if info, ok := detail.(*errdetails.ErrorInfo); ok {
						reason = info.GetReason()
					}
				}
				if reason != "RESPONSE_WIRE_BYTES" {
					t.Fatalf("unexpected rejection %q", reason)
				}
			}
			conf.System.QueryResultMaxBytes = 0
			conf.Query.WorkBudget = 10
			if out, err := svc.Query(ctx, &pb.QueryRequest{Text: "FROM NODE AS n RETURN COUNT(*) AS c"}); out != nil || status.Code(err) != codes.ResourceExhausted {
				t.Fatal("count skipped work charges", out, err)
			}
			want := fragmentRowStrings(t, run("FROM NODE AS n RETURN n._id LIMIT 2"))
			check("FROM VIEW(all_nodes) AS v RETURN v.ident LIMIT 1", want[0])
			check("FROM VIEW(two_nodes) AS v RETURN v.ident LIMIT 1", want[0])
			check("FROM VIEW(two_nodes) AS v RETURN v.ident LIMIT 3", want...)
			conf.Query.WorkBudget = 0
			check("FROM VIEW(all_nodes) AS v WHERE v.ident = $target RETURN v.ident LIMIT 1", "node-251:1")
			check("FROM VIEW(all_nodes) AS v RETURN v.ident ORDER BY v.ident DESC LIMIT 1", "node-256:1")
		})
	}
}

func TestCompactOffsetOnOrdinaryKeys(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	c := newQueryTestClient(t, &MetaDBService{Mdb: db})
	matrixQuery(t, c, repeatedMerge, mergeKeys(513), codes.OK)
	db.Config.Query.SortMaxBytes = 8192
	for _, tc := range []struct{ order, want string }{{"ASC", "node-501:1"}, {"DESC", "node-13:1"}} {
		rows := matrixQuery(t, c, "FROM NODE AS n RETURN n._id ORDER BY n._id "+tc.order+" OFFSET 500 LIMIT 5", nil, codes.OK)
		if len(rows) != 5 || rows[0].Values[0].GetGraphIdText() != tc.want {
			t.Fatal(rows)
		}
	}
}
