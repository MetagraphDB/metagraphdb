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
	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb/pb"
)

func TestQueryGeneralSearchOverTCP(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			testQueryGeneralSearch(t, layout)
		})
	}
}

func TestAttributeScanUsesSnapshotAndConfiguredBudget(t *testing.T) {
	conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}}
	db, err := database.NewMetagraphDB(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	service := &MetaDBService{Mdb: db}
	run := func(text string) (*pb.QueryResponse, error) {
		return service.Query(context.Background(), &pb.QueryRequest{
			Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
		})
	}
	if _, err := run(`WRITE {
		CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c;
		UPDATE a SET score = -2; UPDATE b SET score = 0; UPDATE c SET other = 0;
		CREATE EDGE FROM a TO b AS e; UPDATE e SET score = 0;
	}`); err != nil {
		t.Fatal(err)
	}
	const condition = "n.score >= -2 AND n.score <= 0"
	const scan = "FROM NODE AS n WHERE " + condition + " RETURN n._id"
	explain, err := run("EXPLAIN " + scan)
	if err != nil || !strings.Contains(explain.GetExplanation().GetPhysical(), "ScanAttributes(NODE)") {
		t.Fatalf("physical plan: %v, %v", explain, err)
	}
	optimized, err := run(scan)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := run("FROM NODE AS n WHERE (" + condition + ") AND TRUE RETURN n._id")
	if err != nil || !slices.Equal(fragmentRowStrings(t, optimized.GetRows()), fragmentRowStrings(t, raw.GetRows())) ||
		len(optimized.GetRows().GetRows()) != 2 {
		t.Fatalf("attribute scan %v, owner scan %v, error %v", optimized, raw, err)
	}
	if _, err := run("WRITE { LET n = NODE('node-2:1'); UPDATE n SET score = 1; }"); err != nil {
		t.Fatal(err)
	}
	afterUpdate, err := run(scan)
	if err != nil || !slices.Equal(fragmentRowStrings(t, afterUpdate.GetRows()), []string{"node-1:1"}) {
		t.Fatalf("attribute scan after update: %v, %v", afterUpdate, err)
	}
	conf.Query.WorkBudget = 2
	_, err = run(scan)
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected work limit, got %v", err)
	}
	for _, detail := range status.Convert(err).Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.GetReason() == "WORK_BUDGET" && info.GetMetadata()["limit"] == "2" {
			return
		}
	}
	t.Fatalf("configured budget missing from RPC details: %v", status.Convert(err).Details())
}

func testQueryGeneralSearch(t *testing.T, layout string) {
	t.Helper()
	ctx := context.Background()
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	client := fragmentTCPClient(t, &MetaDBService{Mdb: db})
	params := map[string]*pb.QueryParameter{
		"role":    {Value: &pb.QueryParameter_StringValue{StringValue: "start"}},
		"minimum": {Value: &pb.QueryParameter_IntegerValue{IntegerValue: 0}},
		"cap":     {Value: &pb.QueryParameter_IntegerValue{IntegerValue: 1}},
	}
	run := func(sql string) (*pb.QueryResponse, error) {
		return client.Query(ctx, &pb.QueryRequest{
			Text: sql, TypedParameters: params,
			GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
		})
	}
	_, err = run(`WRITE {
	  CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c; CREATE NODE AS d; CREATE NODE AS e;
	  UPDATE a SET role = 'start'; UPDATE b SET role = 'start'; UPDATE c SET role = 'target';
	  UPDATE d SET role = 0; UPDATE e SET role = 'target';
	  UPDATE c SET score = 0; UPDATE e SET score = -2;
	  CREATE EDGE FROM a TO c AS ac; CREATE EDGE FROM b TO c AS bc;
	  CREATE EDGE FROM b TO e AS be; UPDATE be SET weight = -1;
	  CREATE FRAGMENT FOR e AS f; ADD a TO f; ADD b TO f; ADD c TO f; ADD ac TO f;
	  UPDATE ac SET score = 7; UPDATE be SET score = -3;
	  CREATE FRAGMENT FOR a AS g; ADD c TO g; ADD ac TO g;
	  CREATE FRAGMENT FOR b AS h; ADD ac TO h; ADD be TO h;
	}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, sql string
		want      []string
	}{
		{"scan", "FROM NODE AS n WHERE n.role = $role RETURN n._id", []string{"node-1:1", "node-2:1"}},
		{"edge scan", "FROM EDGE AS r WHERE r.weight <= -1 RETURN r._id", []string{"edge-3:1"}},
		{"pre and post match", "FROM NODE AS n WHERE n.role = $role MATCH (n)-[r]->(m) WHERE r.weight < 0 AND m.score >= -2 RETURN n._id, m._id", []string{"node-2:1 node-5:1"}},
		{"precedence", "FROM NODE AS n WHERE n.role = 'missing' OR n.score >= $minimum AND NOT (n.score > 0) RETURN n._id", []string{"node-3:1"}},
		{"null", "FROM NODE AS n WHERE n.score IS NOT NULL AND n.role <> 0 OR n._id = 'node-4:1' RETURN n._id", []string{"node-4:1"}},
		{"unknown propagation", "FROM NODE AS n WHERE NOT (n.score = 0) RETURN n._id", []string{"node-5:1"}},
		{"negative literal without spaces", "FROM NODE AS n WHERE n.score<-1 RETURN n._id", []string{"node-5:1"}},
		{"ignored graphid cast in dynamic property", "FROM NODE AS n WHERE n.role = 'node-4:1' RETURN n._id", nil},
		{"exists anchored on matched node", "FROM NODE AS n WHERE n.role = $role MATCH (n)-->(m) WHERE EXISTS { MATCH (m)<--(n) WHERE m.score = 0 } RETURN n._id, m._id", []string{"node-1:1 node-3:1", "node-2:1 node-3:1"}},
		{"not exists", "FROM NODE AS n WHERE n.role = $role AND NOT EXISTS { MATCH (n)-->(m) WHERE m.score < 0 } RETURN n._id", []string{"node-1:1"}},
		{"nested exists uses outer aliases", "FROM NODE AS n WHERE n.role = $role AND EXISTS { MATCH (n)-->(m) WHERE EXISTS { MATCH (m)<--(other) WHERE other._id <> n._id } } RETURN n._id", []string{"node-1:1", "node-2:1"}},
		{"fragment exists", "FROM FRAGMENT('fragment-1:1') AS f WHERE EXISTS { MATCH MEMBER m IN FRAGMENT f WHERE m._id = 'node-3:1' } RETURN f._id", []string{"fragment-1:1"}},
		{"member node property", "FROM FRAGMENT('fragment-1:1') AS f MATCH MEMBER m IN FRAGMENT f WHERE m.role = 'target' RETURN m._id", []string{"node-3:1"}},
		{"member property projection", "FROM FRAGMENT('fragment-2:1') AS f MATCH MEMBER m IN FRAGMENT f RETURN m._id, m.score", []string{"edge-1:1 7", "node-3:1 0"}},
		{"missing member property", "FROM FRAGMENT('fragment-1:1') AS f MATCH MEMBER m IN FRAGMENT f WHERE m.score IS NULL RETURN m._id", []string{"node-1:1", "node-2:1"}},
		{"nested filters on member properties", "FROM FRAGMENT('fragment-1:1') AS f MATCH FRAGMENT g NESTED IN f WHERE EXISTS { MATCH MEMBER m IN FRAGMENT g WHERE m.score >= 7 } AND NOT EXISTS { MATCH MEMBER m IN FRAGMENT g WHERE m.score < 0 } RETURN g._id LIMIT 1", []string{"fragment-2:1"}},
		{"exists inherits fragment scope", "FROM NODE('node-1:1') AS n IN FRAGMENT('fragment-1:1') { MATCH (n)-->(m) WHERE NOT EXISTS { MATCH (m)<--(q) WHERE q._id = 'node-2:1' } } RETURN m._id", []string{"node-3:1"}},
		{"distinct across starts", "FROM NODE AS n WHERE n.role = $role MATCH (n)-->(m) WHERE m.score = 0 RETURN DISTINCT m._id", []string{"node-3:1"}},
		{"limit after filter", "FROM NODE AS n WHERE n.score = 0 RETURN n._id LIMIT $cap", []string{"node-3:1"}},
		{"zero limit", "FROM NODE AS n WHERE n.score = 0 RETURN n._id LIMIT 0", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(tc.sql)
			if err != nil {
				t.Fatal(err)
			}
			rows := fragmentRowStrings(t, got.GetRows())
			slices.Sort(rows)
			if !slices.Equal(rows, tc.want) || len(got.GetRows().GetColumns()) == 0 {
				t.Fatalf("rows %v, want %v; columns %v", rows, tc.want, got.GetRows().GetColumns())
			}
		})
	}
	for _, sql := range []string{
		"FROM NODE AS n WHERE EXISTS { MATCH (unknown)-->(m) } RETURN n._id",
		"FROM NODE AS n WHERE EXISTS { MATCH (n)-->(m) } RETURN m._id",
		"FROM NODE AS n RETURN n._id LIMIT -1",
		"FROM NODE AS n RETURN n._id LIMIT $role",
	} {
		if got, err := run(sql); got != nil || status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: got %v, %v", sql, got, err)
		}
	}
	plan, err := run("EXPLAIN FROM NODE AS n WHERE n.role = $role AND NOT EXISTS { MATCH (n)-->(m) WHERE m.score < 0 } RETURN n._id LIMIT 1")
	if err != nil || plan.GetRows() != nil || !strings.Contains(plan.GetExplanation().GetPhysical(), "ScanNodes") ||
		!strings.Contains(plan.GetExplanation().GetPhysical(), "AntiSemiJoin") ||
		!strings.Contains(plan.GetExplanation().GetPhysical(), "Limit") {
		t.Fatalf("explain: %v, %v", plan, err)
	}
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		id, err := graphid.Parse("node-3:1")
		if err != nil {
			return err
		}
		node, err := write.NodeRepo.GetByID(id)
		if err != nil {
			return err
		}
		node.SetFirstAttributeId(graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 999, MachineId: 1})
		return write.NodeRepo.Set(node)
	}); err != nil {
		t.Fatal(err)
	}
	const scan = "FROM NODE AS n WHERE n.role IS NOT NULL RETURN n._id"
	if got, err := run(scan + " LIMIT 1"); err != nil || !slices.Equal(fragmentRowStrings(t, got.GetRows()), []string{"node-1:1"}) {
		t.Fatalf("limit should stop before reading the broken node: %v, %v", got, err)
	}
	for _, sql := range []string{
		scan,
		"FROM NODE('node-2:1') AS n WHERE NOT EXISTS { MATCH (n)-->(m) WHERE m.score = 0 } RETURN n._id",
		"FROM FRAGMENT('fragment-2:1') AS f WHERE NOT EXISTS { MATCH MEMBER m IN FRAGMENT f WHERE m.score > 7 } RETURN f._id",
	} {
		if got, err := run(sql); got != nil || status.Code(err) != codes.DataLoss {
			t.Errorf("storage error must propagate from %q: %v, %v", sql, got, err)
		}
	}
}
