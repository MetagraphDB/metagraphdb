package metadb

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb/pb"
)

func TestQueryPagination(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			testQueryPagination(t, layout, false)
		})
		t.Run(layout+"/entity_id", func(t *testing.T) {
			testQueryPagination(t, layout, true)
		})
	}
}

func testQueryPagination(t *testing.T, layout string, orderedKeys bool) {
	t.Helper()
	ctx := context.Background()
	conf := &config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1, PebbleEntityIDKeys: orderedKeys,
	}}
	db, err := database.NewMetagraphDB(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, id := range []graphid.EntityId{1, 2, 256, 257} {
			node := entities.NewNode()
			node.Id = graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: id, MachineId: 1}
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	server := &MetaDBService{Mdb: db}
	run := func(text string) (*pb.QueryResponse, error) {
		return server.Query(ctx, &pb.QueryRequest{
			Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
			TypedParameters: map[string]*pb.QueryParameter{
				"after": {Value: &pb.QueryParameter_GraphId{GraphId: "node-2:1"}},
				"one":   {Value: &pb.QueryParameter_IntegerValue{IntegerValue: 1}},
			},
		})
	}
	if _, err := run(`WRITE {
		LET a = NODE('node-1:1'); LET b = NODE('node-2:1'); LET c = NODE('node-256:1');
		UPDATE a SET score = 10; UPDATE b SET score = -1; UPDATE c SET score = 10;
		CREATE EDGE FROM a TO b AS e; CREATE EDGE FROM a TO c AS f;
		UPDATE e SET score = 10; UPDATE f SET score = 11;
	}`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, text string
		want       []string
	}{
		{"numeric order", "FROM NODE AS n RETURN n._id ORDER BY n._id", []string{"node-1:1", "node-2:1", "node-256:1", "node-257:1"}},
		{"seek after ID", "FROM NODE AS n WHERE n._id > $after RETURN n._id ORDER BY n._id LIMIT 1", []string{"node-256:1"}},
		{"previous IDs", "FROM NODE AS n WHERE n._id <= $after RETURN n._id ORDER BY n._id DESC LIMIT 2", []string{"node-2:1", "node-1:1"}},
		{"between IDs", "FROM NODE AS n WHERE n._id >= $after AND n._id < 'node-257:1' RETURN n._id ORDER BY n._id", []string{"node-2:1", "node-256:1"}},
		{"alias and offset", "FROM NODE AS n RETURN n._id AS id ORDER BY id DESC LIMIT $one OFFSET $one", []string{"node-256:1"}},
		{"ties and nulls", "FROM NODE AS n RETURN n._id ORDER BY n.score DESC, n._id DESC OFFSET 1 LIMIT 3", []string{"node-1:1", "node-2:1", "node-257:1"}},
		{"attribute scan", "FROM NODE AS n WHERE n.score = 10 RETURN n._id ORDER BY n._id LIMIT 1", []string{"node-1:1"}},
		{"attribute scan with page boundary", "FROM NODE AS n WHERE n.score = 10 AND n._id > $after RETURN n._id ORDER BY n._id LIMIT 1", []string{"node-256:1"}},
		{"offset without limit", "FROM NODE AS n RETURN n._id ORDER BY n._id OFFSET 2", []string{"node-256:1", "node-257:1"}},
		{"offset without order", "FROM NODE AS n WHERE n._id = $after RETURN n._id OFFSET 1", nil},
		{"offset after aggregation", "FROM FRAGMENT('fragment-1:1') AS f RETURN MAX(SIZE(MEMBERS(f))) AS amount ORDER BY amount OFFSET 1", nil},
		{"limit and offset overflow", "FROM NODE AS n RETURN n._id ORDER BY n._id LIMIT 9223372036854775807 OFFSET 9223372036854775807", nil},
		{"zero limit", "FROM NODE AS n RETURN n._id ORDER BY n._id LIMIT 0 OFFSET 1", nil},
		{"ordered distinct", "FROM NODE AS n MATCH (n)-->(m) RETURN DISTINCT m._id ORDER BY m._id DESC LIMIT 1", []string{"node-256:1"}},
		{"ordered paths", "FROM NODE('node-1:1') AS n MATCH p = ACYCLIC (n)-->{1}(m) RETURN p ORDER BY m._id DESC", []string{"node-1:1,node-256:1 edge-2:1", "node-1:1,node-2:1 edge-1:1"}},
		{"seek with residual", "FROM NODE AS n WHERE n.score < 0 AND ($after = n._id AND TRUE) RETURN n._id", []string{"node-2:1"}},
		{"seek rejects residual", "FROM NODE AS n WHERE n._id = $after AND n.score > 0 RETURN n._id", nil},
		{"seek before match", "FROM NODE AS n WHERE n._id = 'node-1:1' MATCH (n)-->(m) RETURN m._id ORDER BY m._id", []string{"node-2:1", "node-256:1"}},
		{"absent point", "FROM NODE AS n WHERE n._id = 'node-2:2' RETURN n._id", nil},
		{"preserve OR", "FROM NODE AS n WHERE n._id = $after OR n.score = 10 RETURN n._id ORDER BY n._id", []string{"node-1:1", "node-2:1", "node-256:1"}},
		{"wrong GraphID kind is a miss", "FROM EDGE AS e WHERE e._id = $after RETURN e._id", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			response, err := run(test.text)
			if err != nil {
				t.Fatal(err)
			}
			if got := fragmentRowStrings(t, response.GetRows()); !slices.Equal(got, test.want) || len(response.GetRows().GetColumns()) == 0 {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
	for _, text := range []string{
		"FROM NODE AS n RETURN n._id ORDER n._id",
		"FROM NODE AS n RETURN n._id ORDER BY n._properties",
		"FROM NODE AS n RETURN n._id OFFSET -1",
		"FROM NODE AS n RETURN n._id OFFSET $after",
		"FROM NODE AS n RETURN n._id OFFSET 0 OFFSET 0",
		"FROM NODE AS n MATCH (n)-->(m) RETURN DISTINCT m._id ORDER BY n._id",
	} {
		if _, err := run(text); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: expected InvalidArgument, got %v", text, err)
		}
	}
	const seek = "FROM NODE AS n WHERE n._id = $after RETURN n._id"
	conf.Query.WorkBudget = 1
	response, err := run(seek)
	if err != nil || len(response.GetRows().GetRows()) != 1 {
		t.Fatalf("expected point read within one unit of work: %v, %v", response, err)
	}
	response, err = run("FROM EDGE AS e WHERE e._id = 'edge-1:1' RETURN e._id")
	if err != nil || len(response.GetRows().GetRows()) != 1 {
		t.Fatalf("expected edge point read within one unit of work: %v, %v", response, err)
	}
	explain, err := run("EXPLAIN " + seek)
	if err != nil || !strings.Contains(explain.GetExplanation().GetLogical(), "ScanNodes") ||
		!strings.Contains(explain.GetExplanation().GetPhysical(), "SeekNode") ||
		strings.Contains(explain.GetExplanation().GetPhysical(), "ScanNodes") {
		t.Fatalf("expected a physical seek: %v, %v", explain, err)
	}
	conf.Query.WorkBudget = 0
	for _, tc := range []struct {
		query, source string
		want          []string
	}{
		{"FROM NODE AS n WHERE n.score = 10 RETURN n._id ORDER BY n._id LIMIT 1", "NODE", []string{"node-1:1"}},
		{"FROM NODE AS n WHERE n.score = 10 AND n._id > $after RETURN n._id ORDER BY n._id LIMIT 1", "NODE", []string{"node-256:1"}},
		{"FROM EDGE AS e WHERE e.score = 99 RETURN e._id ORDER BY e._id LIMIT 1", "EDGE", nil},
		{"FROM EDGE AS e WHERE e.score >= 10 AND e.score <= 11 AND e._id > 'edge-1:1' RETURN e._id ORDER BY e._id LIMIT 1", "EDGE", []string{"edge-2:1"}},
		{"FROM EDGE AS e WHERE e.score >= 10 AND e._id > 'edge-1:1' AND e.score <= 10 RETURN e._id ORDER BY e._id LIMIT 1", "EDGE", nil},
	} {
		explain, err = run("EXPLAIN " + tc.query)
		physical := explain.GetExplanation().GetPhysical()
		if err != nil || !strings.Contains(physical, "ScanAttributes("+tc.source+")") ||
			!strings.Contains(physical, "TopK") || strings.Contains(physical, "OrderedEntityScan") {
			t.Fatalf("expected attribute scan with bounded sort for %q: %v, %v", tc.query, explain, err)
		}
		response, err = run(tc.query)
		if err != nil || !slices.Equal(fragmentRowStrings(t, response.GetRows()), tc.want) {
			t.Fatalf("unexpected page for %q: %v, %v", tc.query, response, err)
		}
	}
	if orderedKeys {
		const continuation = "FROM NODE AS n WHERE n._id > $after RETURN n._id ORDER BY n._id LIMIT 1"
		explain, err = run("EXPLAIN " + continuation)
		if err != nil || !strings.Contains(explain.GetExplanation().GetPhysical(), "OrderedEntityScan(NODE, after $after)") ||
			strings.Contains(explain.GetExplanation().GetPhysical(), "TopK") {
			t.Fatalf("expected a direct seek past the cursor: %v, %v", explain, err)
		}
		conf.Query.WorkBudget = 2
		conf.Query.SortMaxBytes = 1
		response, err = run(continuation)
		if err != nil || !slices.Equal(fragmentRowStrings(t, response.GetRows()), []string{"node-256:1"}) {
			t.Fatalf("ordered seek should read a single matching entity: %v, %v", response, err)
		}
		return
	}
	page := "FROM NODE AS n RETURN n._id ORDER BY n._id"
	conf.Query.SortMaxBytes = 512
	if _, err := run(page + " LIMIT 1"); err != nil {
		t.Fatalf("expected TopK to fit within the sort budget: %v", err)
	}
	response, err = run(page)
	if response != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected sort budget rejection: %v, %v", response, err)
	}
	for _, detail := range status.Convert(err).Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.GetReason() == "SORT_MEMORY_BYTES" {
			return
		}
	}
	t.Fatalf("expected sort budget details: %v", err)
}
