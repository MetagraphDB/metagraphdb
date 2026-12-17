package metadb

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

const (
	queryFragment = "FROM FRAGMENT_BY_ID($root) AS f RETURN f._id AS fragment_id"
	queryMembers  = "FROM MEMBERS(FRAGMENT_BY_ID($root)) AS e RETURN e._id AS member_id"
	queryS5       = "FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID($root)) AS v RETURN SUM(SIZE(MEMBERS(v.'fragment'))) AS member_count, MAX(v.depth) AS max_depth"
	queryWalk     = "FROM NODE($start) AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT b._id AS node_id"
)

func TestQueryRPC(t *testing.T) {
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	service := &MetaDBService{Mdb: db}
	client := newQueryTestClient(t, service)
	root := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 0xfffffffe, MachineId: 1}
	broken := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 2, MachineId: 1}
	missing := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 100, MachineId: 1}
	nodeID := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 3, MachineId: 1}

	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, id := range []graphid.GraphID{root, broken} {
			fragment := entities.NewFragment(nil, nil)
			fragment.SetGraphId(id)
			if err := write.FragmentRepo.Set(fragment); err != nil {
				return err
			}
		}
		node := entities.NewNode()
		node.SetGraphId(nodeID)
		if err := write.NodeRepo.Set(node); err != nil {
			return err
		}
		if err := write.FragmentRepo.AddNodeInclusion(root, nodeID); err != nil {
			return err
		}
		missingNode := nodeID
		missingNode.EntityId++
		return write.FragmentRepo.AddNodeInclusion(broken, missingNode)
	})
	if err != nil {
		t.Fatal(err)
	}

	idValue := func(id graphid.GraphID) *pb.QueryValue {
		return &pb.QueryValue{Value: &pb.QueryValue_GraphId{GraphId: id.Marshall()}}
	}
	textIDValue := func(id string) *pb.QueryValue {
		return &pb.QueryValue{Value: &pb.QueryValue_GraphIdText{GraphIdText: id}}
	}
	typedID := func(id string) *pb.QueryParameter {
		return &pb.QueryParameter{Value: &pb.QueryParameter_GraphId{GraphId: id}}
	}
	const rootText = "fragment-4294967294:1"
	const textFormat = pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT
	intValue := func(n int64) *pb.QueryValue {
		return &pb.QueryValue{Value: &pb.QueryValue_Integer{Integer: n}}
	}
	nullValue := &pb.QueryValue{Value: &pb.QueryValue_Null{Null: true}}
	for _, tc := range []struct {
		name    string
		text    string
		root    graphid.GraphID
		columns []string
		values  []*pb.QueryValue
	}{
		{"fragment", queryFragment, root, []string{"fragment_id"}, []*pb.QueryValue{idValue(root)}},
		{"members", queryMembers, root, []string{"member_id"}, []*pb.QueryValue{idValue(nodeID)}},
		{"S5", queryS5, root, []string{"member_count", "max_depth"}, []*pb.QueryValue{intValue(1), intValue(1)}},
		{"missing fragment", queryFragment, missing, []string{"fragment_id"}, nil},
		{"empty aggregates", queryS5, missing, []string{"member_count", "max_depth"}, []*pb.QueryValue{nullValue, nullValue}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.Query(ctx, queryRequest(tc.text, tc.root.Marshall()))
			if err != nil {
				t.Fatalf("Query failed: %v", err)
			}
			rows := &pb.QueryRows{Columns: tc.columns}
			if tc.values != nil {
				rows.Rows = []*pb.QueryRow{{Values: tc.values}}
			}
			want := &pb.QueryResponse{Result: &pb.QueryResponse_Rows{Rows: rows}}
			if !proto.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		req   *pb.QueryRequest
		value *pb.QueryValue
	}{
		{"text parameter numeric result", &pb.QueryRequest{
			Text: queryFragment, TypedParameters: map[string]*pb.QueryParameter{"root": typedID(rootText)},
		}, idValue(root)},
		{"text parameter text result", &pb.QueryRequest{
			Text: queryFragment, TypedParameters: map[string]*pb.QueryParameter{"root": typedID(rootText)}, GraphIdFormat: textFormat,
		}, textIDValue(rootText)},
		{"legacy parameter text result", &pb.QueryRequest{
			Text: queryFragment, Parameters: map[string]*pb.GraphId{"root": {EntityId: root.Marshall()}}, GraphIdFormat: textFormat,
		}, textIDValue(rootText)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.Query(ctx, tc.req)
			if err != nil {
				t.Fatalf("Query failed: %v", err)
			}
			want := &pb.QueryRows{Columns: []string{"fragment_id"}, Rows: []*pb.QueryRow{{Values: []*pb.QueryValue{tc.value}}}}
			if !proto.Equal(got.GetRows(), want) {
				t.Fatalf("got %v, want %v", got.GetRows(), want)
			}
		})
	}

	invalidText := "FROM FRAGMENT_BY_ID($root) AS f RETURN !"
	for _, tc := range []struct {
		name string
		req  *pb.QueryRequest
		code codes.Code
	}{
		{"syntax", queryRequest(invalidText, root.Marshall()), codes.InvalidArgument},
		{"missing parameter", &pb.QueryRequest{Text: queryFragment}, codes.InvalidArgument},
		{"wrong kind", queryRequest(queryFragment, nodeID.Marshall()), codes.InvalidArgument},
		{"noncanonical ID", queryRequest(queryFragment, root.Marshall()|1<<48), codes.InvalidArgument},
		{"duplicate parameter", &pb.QueryRequest{Text: queryFragment,
			Parameters:      map[string]*pb.GraphId{"root": {EntityId: root.Marshall()}},
			TypedParameters: map[string]*pb.QueryParameter{"root": typedID(rootText)},
		}, codes.InvalidArgument},
		{"missing typed value", &pb.QueryRequest{Text: queryFragment,
			Parameters:      map[string]*pb.GraphId{"root": {EntityId: root.Marshall()}},
			TypedParameters: map[string]*pb.QueryParameter{"unused": {}},
		}, codes.InvalidArgument},
		{"unknown format", &pb.QueryRequest{Text: queryFragment, GraphIdFormat: pb.QueryGraphIdFormat(100),
			Parameters: map[string]*pb.GraphId{"root": {EntityId: root.Marshall()}},
		}, codes.InvalidArgument},
		{"malformed text ID", &pb.QueryRequest{Text: queryFragment,
			TypedParameters: map[string]*pb.QueryParameter{"root": typedID("fragment-04294967294:1")},
		}, codes.InvalidArgument},
		{"text limit", queryRequest(strings.Repeat(" ", 64<<10)+queryFragment, root.Marshall()), codes.ResourceExhausted},
		{"corrupt data", queryRequest(queryMembers, broken.Marshall()), codes.DataLoss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.Query(ctx, tc.req)
			if got != nil || status.Code(err) != tc.code {
				t.Fatalf("got %v, %v, want no result and %v", got, err, tc.code)
			}
			if tc.name == "syntax" && !strings.Contains(status.Convert(err).Message(), fmt.Sprint(len(invalidText))) {
				t.Fatalf("missing error position in %v", err)
			}
		})
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := client.Query(canceled, queryRequest(queryFragment, root.Marshall())); got != nil || status.Code(err) != codes.Canceled {
		t.Fatalf("canceled query: got %v, %v", got, err)
	}

}

func TestQueryMatchRPC(t *testing.T) {
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		nodes := make([]*entities.Node, 4)
		for i := range nodes {
			node := entities.NewNode()
			node.SetGraphId(graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: graphid.EntityId(i + 1), MachineId: 1})
			nodes[i] = node
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		for i, endpoints := range [][2]int{{0, 1}, {0, 1}, {1, 2}, {3, 0}, {0, 0}, {0, 0}} {
			edge := entities.NewEdge(nodes[endpoints[0]], nodes[endpoints[1]])
			edge.SetGraphId(graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: graphid.EntityId(i + 1), MachineId: 1})
			if err := write.EdgeRepo.Set(edge); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	req := matchQueryRequest(queryWalk)
	req.GraphIdFormat = pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT
	got, err := client.Query(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	result := got.GetRows()
	if !slices.Equal(result.GetColumns(), []string{"node_id"}) {
		t.Fatalf("columns = %v, want [node_id]", result.GetColumns())
	}
	ids := make([]string, 0, len(result.GetRows()))
	for _, row := range result.GetRows() {
		if len(row.GetValues()) != 1 {
			t.Fatalf("expected one column, got %v", row)
		}
		ids = append(ids, row.GetValues()[0].GetGraphIdText())
	}
	slices.Sort(ids)
	want := []string{"node-1:1", "node-2:1", "node-3:1"}
	if !slices.Equal(ids, want) {
		t.Fatalf("GraphID values = %v, want %v", ids, want)
	}
	req.Text = "FROM NODE($start) AS a MATCH (a)-->(a) RETURN a._id"
	got, err = client.Query(ctx, req)
	if err != nil || !slices.Equal(fragmentRowStrings(t, got.GetRows()), []string{"node-1:1", "node-1:1"}) {
		t.Fatalf("anonymous self-loop: %v, %v", got, err)
	}
}

func TestQueryExplainWithoutDatabase(t *testing.T) {
	db := openQueryTestDatabase(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	root := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	for _, tc := range []struct {
		name string
		req  *pb.QueryRequest
	}{
		{"fragments", queryRequest("EXPLAIN "+queryS5, root.Marshall())},
		{"match", matchQueryRequest("EXPLAIN " + queryWalk)},
		{"acyclic paths", matchQueryRequest("EXPLAIN FROM NODE($start) AS a MATCH p = ACYCLIC (a)-->{1,5}(b) RETURN p")},
		{"fragment scope", matchQueryRequest("EXPLAIN FROM NODE($start) AS a IN FRAGMENT FRAGMENT_BY_ID('fragment-1:1') { MATCH p = ACYCLIC (a)-->{1,5}(b) } RETURN p")},
		{"composite match", matchQueryRequest("EXPLAIN FROM NODE($start) AS a MATCH (a)-[e]->(b {role: 'посредник'})-[f]->(c), (a)-[g]->(c) WHERE a._id <> b._id AND b._id <> c._id AND a._id <> c._id RETURN b._id, c._id, e._id, f._id, g._id")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.Query(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("EXPLAIN must work with the database closed: %v", err)
			}
			if plans := got.GetExplanation(); plans.GetLogical() == "" || plans.GetPhysical() == "" || got.GetRows() != nil {
				t.Fatalf("EXPLAIN must return only both plans, got %v", got)
			}
		})
	}
}

func TestQueryEncodedResultLimit(t *testing.T) {
	const memberCount = 128
	const limit = 3 << 20
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	db.Config.System.QueryResultMaxBytes = limit
	t.Cleanup(func() { db.Close() })
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	root := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1, MachineId: 1}
	err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		fragment := entities.NewFragment(nil, nil)
		fragment.SetGraphId(root)
		if err := write.FragmentRepo.Set(fragment); err != nil {
			return err
		}
		for i := 1; i <= memberCount; i++ {
			id := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: graphid.EntityId(i), MachineId: 1}
			node := entities.NewNode()
			node.SetGraphId(id)
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
			if err := write.FragmentRepo.AddNodeInclusion(root, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	node := queryFixtureID(graphid.ENTITY_TYPE_NODE, memberCount)
	cellBytes := proto.Size(&pb.QueryRow{Values: []*pb.QueryValue{
		{Value: &pb.QueryValue_GraphId{GraphId: node.Marshall()}},
	}})
	wireSize := func(columnCount, columnBytes int) int {
		rowsBytes := columnBytes + memberCount*(1+protowire.SizeBytes(columnCount*cellBytes))
		return 1 + protowire.SizeBytes(rowsBytes)
	}
	var aliases []string
	var columnBytes int
	for i := 0; ; i++ {
		name := fmt.Sprintf("c%d", i)
		nameBytes := 1 + protowire.SizeBytes(len(name))
		if wireSize(len(aliases)+1, columnBytes+nameBytes) > limit {
			break
		}
		aliases = append(aliases, name)
		columnBytes += nameBytes
	}
	pad := limit - wireSize(len(aliases), columnBytes)
	for i := 0; pad > 0; i++ {
		// Keep the length prefix for each column name at one byte.
		add := min(pad, 127-len(aliases[i]))
		aliases[i] += strings.Repeat("x", add)
		pad -= add
	}
	fields := make([]string, len(aliases))
	for i, alias := range aliases {
		fields[i] = "e._id AS " + alias
	}
	text := "FROM MEMBERS(FRAGMENT_BY_ID($root)) AS e RETURN " + strings.Join(fields, ",")
	if len(text)+1 > query.MAX_TEXT_BYTES {
		t.Fatal("fixture exceeds the text limit")
	}
	got, err := client.Query(ctx, queryRequest(text, root.Marshall()))
	if err != nil || proto.Size(got) != limit {
		t.Fatalf("at the limit: got %d response bytes, %v, want %d", proto.Size(got), err, limit)
	}
	got, err = client.Query(ctx, queryRequest(text+"x", root.Marshall()))
	if got != nil || status.Code(err) != codes.ResourceExhausted || !strings.Contains(status.Convert(err).Message(), "encoded response") {
		t.Fatalf("large result: response present = %t, error = %v, want server response limit", got != nil, err)
	}
	textIDs := queryRequest(text, root.Marshall())
	textIDs.GraphIdFormat = pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT
	got, err = client.Query(ctx, textIDs)
	if got != nil || status.Code(err) != codes.ResourceExhausted || !strings.Contains(status.Convert(err).Message(), "encoded response") {
		t.Fatalf("large result with text GraphIDs: response present = %t, error = %v, want server response limit", got != nil, err)
	}
	db.Config.System.QueryResultMaxBytes = 1 << 30
	metadata, err := client.Metadata(ctx, &pb.NoOp{})
	if err != nil || metadata.GetMaxQueryResultBytes() != 1<<30 {
		t.Fatalf("configured response limit: %v, %v", metadata, err)
	}
	got, err = client.Query(ctx, textIDs, grpc.MaxCallRecvMsgSize(8<<20))
	if err != nil || proto.Size(got) <= limit {
		t.Fatalf("response with raised cap: size=%d, error=%v", proto.Size(got), err)
	}

}

func queryRequest(text string, root uint64) *pb.QueryRequest {
	return &pb.QueryRequest{Text: text, Parameters: map[string]*pb.GraphId{"root": {EntityId: root}}}
}

func matchQueryRequest(text string) *pb.QueryRequest {
	return &pb.QueryRequest{Text: text, TypedParameters: map[string]*pb.QueryParameter{
		"start": {Value: &pb.QueryParameter_GraphId{GraphId: "node-1:1"}},
	}}
}

func openQueryTestDatabase(t *testing.T) *database.MetagraphDb {
	t.Helper()
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "blocks", PebbleBatchMin: 1, MachineID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func newQueryTestClient(t *testing.T, service *MetaDBService) pb.MetagraphDBClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, service)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///query", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewMetagraphDBClient(conn)
}
