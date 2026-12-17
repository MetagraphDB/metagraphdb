package metadb

import (
	"context"
	"net"
	"slices"
	"strconv"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

func TestPublicRPCSurface(t *testing.T) {
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	service := &MetaDBService{Mdb: db}
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, service)
	t.Cleanup(server.Stop)
	var methods []string
	for _, method := range server.GetServiceInfo()["MetagraphDB"].Methods {
		methods = append(methods, method.Name)
	}
	slices.Sort(methods)
	if !slices.Equal(methods, []string{"Metadata", "Query"}) {
		t.Fatalf("registered methods: %v", methods)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	client := pb.NewMetagraphDBClient(conn)

	meta, err := client.Metadata(ctx, &pb.NoOp{})
	if err != nil || meta.GetApiVersion() != 2 || meta.GetQueryLanguageVersion() != "0.12" ||
		meta.GetMaxReadIds() != query.MAX_READ_IDS || meta.GetMaxQueryResultBytes() != queryexec.MAX_RESULT_BYTES ||
		meta.GetMaxQueryTextBytes() != query.MAX_TEXT_BYTES || meta.GetMaxWriteRows() != query.MAX_WRITE_ROWS || meta.GetQueryTimeoutMs() != 30000 {
		t.Fatalf("metadata: %v, %v", meta, err)
	}
	write, err := client.Query(ctx, &pb.QueryRequest{Text: "WRITE { CREATE NODE AS n; RETURN n._id }"})
	if err != nil || len(write.GetRows().GetRows()) != 1 {
		t.Fatalf("write: %v, %v", write, err)
	}
	id := write.GetRows().GetRows()[0].GetValues()[0].GetGraphId()
	read, err := client.Query(ctx, &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id"})
	if err != nil || len(read.GetRows().GetRows()) != 1 || read.GetRows().GetRows()[0].GetValues()[0].GetGraphId() != id {
		t.Fatalf("read after write: %v, %v", read, err)
	}
	for _, method := range []string{"Dump", "CreateFragment", "CreateNode", "GetEntity", "SetAttributeString", "GetEdgesTo"} {
		err := conn.Invoke(ctx, "/MetagraphDB/"+method, &pb.NoOp{}, &pb.NoOp{})
		if status.Code(err) != codes.Unimplemented {
			t.Errorf("%s returned %v, want Unimplemented", method, err)
		}
	}
}

func TestQueryEntityRPCReplacements(t *testing.T) {
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	client := fragmentTCPClient(t, &MetaDBService{Mdb: db})
	run := func(text string, ids ...string) (*pb.QueryRows, error) {
		t.Helper()
		got, err := client.Query(ctx, &pb.QueryRequest{
			Text:          text,
			GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
			TypedParameters: map[string]*pb.QueryParameter{
				"ids": {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: ids}}},
			},
		})
		return got.GetRows(), err
	}
	const create = "WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c; CREATE EDGE FROM a TO b AS e; CREATE EDGE FROM a TO c AS g; UPDATE a SET name = 'пример'; UPDATE e SET weight = -3; }"
	if _, err := run(create); err != nil {
		t.Fatal(err)
	}
	const fragment = "WRITE { CREATE FRAGMENT FOR NODE('node-1:1') WITH MEMBERS $ids AS f; RETURN f._id }"
	if got, err := run(fragment, "node-2:1", "node-99:1"); got != nil || status.Code(err) != codes.NotFound {
		t.Fatalf("late missing member: %v, %v", got, err)
	}
	if got, err := run(fragment, "node-2:1", "edge-1:1"); err != nil || !slices.Equal(fragmentRowStrings(t, got), []string{"fragment-2:1"}) {
		t.Fatalf("valid fragment after rollback: %v, %v", got, err)
	}
	if got, err := run(fragment, "node-3:1"); got != nil || status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("duplicate assignment: %v, %v", got, err)
	}
	for _, tc := range []struct {
		sql  string
		want []string
	}{
		{"FROM NODE('node-2:1') AS n MATCH (n)<-[e]-(a) RETURN e._id, a._id", []string{"edge-1:1 node-1:1"}},
		{"FROM NODE('node-2:1') AS n MATCH (n)<--(a)-[e]->(b) RETURN e._id, b._id", []string{"edge-2:1 node-3:1"}},
		{"FROM FRAGMENT('fragment-2:1') AS f RETURN f._owner", []string{"node-1:1"}},
		{"FROM FRAGMENT('fragment-2:1') AS f MATCH MEMBER m IN FRAGMENT f RETURN m._id", []string{"node-2:1", "edge-1:1"}},
		{"FROM EDGE('edge-1:1') AS e RETURN e._from, e._to", []string{"node-1:1 node-2:1"}},
		{"FROM NODE('node-1:1') AS n RETURN n._fragment", []string{"fragment-2:1"}},
	} {
		got, err := run(tc.sql)
		if err != nil || !slices.Equal(fragmentRowStrings(t, got), tc.want) {
			t.Errorf("%s: %v, %v", tc.sql, got, err)
		}
	}

	const batch = "FROM ENTITIES($ids) AS x RETURN x._id, x._properties"
	got, err := run(batch, "edge-1:1", "node-99:1", "node-1:1", "edge-1:1", "node-2:1", "fragment-2:1")
	if err != nil || len(got.GetRows()) != 5 {
		t.Fatalf("batch: %v, %v", got, err)
	}
	want := []string{"edge-1:1", "node-1:1", "edge-1:1", "node-2:1", "fragment-2:1"}
	for i, row := range got.GetRows() {
		if row.GetValues()[0].GetGraphIdText() != want[i] {
			t.Errorf("row %d: %v", i, row)
		}
	}
	properties := func(i int) *pb.QueryValue { return got.GetRows()[i].GetValues()[1] }
	if properties(0).GetProperties().GetValues()["weight"].GetInteger() != -3 ||
		properties(1).GetProperties().GetValues()["name"].GetStringValue() != "пример" ||
		properties(2).GetProperties().GetValues()["weight"].GetInteger() != -3 ||
		properties(3).GetProperties() == nil || len(properties(3).GetProperties().GetValues()) != 0 || !properties(4).GetNull() {
		t.Fatalf("typed maps: %v", got)
	}
	oversized := make([]string, query.MAX_READ_IDS+1)
	for i := range oversized {
		oversized[i] = "node-" + strconv.Itoa(i+1) + ":1"
	}
	if got, err := run(batch, oversized...); got != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("batch limit: %v, %v", got, err)
	}
	if got, err := run(batch); err != nil || len(got.GetRows()) != 0 ||
		!slices.Equal(got.GetColumns(), []string{"_id", "_properties"}) {
		t.Fatalf("empty batch: %v, %v", got, err)
	}
	for _, id := range []string{"node-01:1", "attribute-1:1"} {
		if got, err := run(batch, id); got != nil || status.Code(err) != codes.InvalidArgument {
			t.Errorf("invalid input ID %s: %v, %v", id, got, err)
		}
	}
}
