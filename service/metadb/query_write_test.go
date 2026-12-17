package metadb

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

func TestQueryWriteExplain(t *testing.T) {
	client := newQueryTestClient(t, &MetaDBService{})
	req := &pb.QueryRequest{Text: "EXPLAIN WRITE { CREATE NODE AS n; RETURN n._id }"}
	explanation, err := client.Query(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(explanation.GetExplanation().GetPhysical(), "Commit") || explanation.GetRows() != nil {
		t.Fatalf("got %v", explanation)
	}
}

func TestQueryWriteInputs(t *testing.T) {
	client := newQueryTestClient(t, &MetaDBService{})
	const queryText = "EXPLAIN WRITE FOR r IN $rows { UPDATE EDGE(r.edge) SET weight = r.weight; }"
	for _, tc := range []struct {
		name string
		edge string
		code codes.Code
	}{
		{"valid", "edge-1:1", codes.OK},
		{"wrong kind", "node-1:1", codes.InvalidArgument},
		{"noncanonical id", "edge-01:1", codes.InvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := &pb.QueryRowBatch{
				Columns: []*pb.QueryInputColumn{
					{Name: "edge", Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID},
					{Name: "weight", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64},
				},
				Rows: []*pb.QueryInputRow{{Values: []*pb.QueryInputValue{
					{Value: &pb.QueryInputValue_GraphId{GraphId: tc.edge}},
					{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: -1 << 63}},
				}}},
			}
			response, err := client.Query(context.Background(), &pb.QueryRequest{
				Text: queryText,
				TypedParameters: map[string]*pb.QueryParameter{
					"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}},
				},
			})
			if status.Code(err) != tc.code {
				t.Fatalf("got %v, want %v", err, tc.code)
			}
			if tc.code == codes.OK && !strings.Contains(response.GetExplanation().GetPhysical(), "ForRows($rows") {
				t.Fatalf("got %v", response)
			}
		})
	}
}

func TestQueryWriteAtomic(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	ctx := context.Background()
	run := func(text string) (*pb.QueryResponse, error) {
		return client.Query(ctx, &pb.QueryRequest{Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT})
	}
	response, err := run("WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e; " +
		"CREATE FRAGMENT FOR a AS f; ADD b TO f; ADD e TO f; UPDATE e SET weight = -42; " +
		"RETURN a._id AS a, b._id AS b, e._id AS e, f._id AS f, e.weight }")
	if err != nil {
		t.Fatal(err)
	}
	rows := response.GetRows().GetRows()
	if len(rows) != 1 || len(rows[0].GetValues()) != 5 {
		t.Fatalf("wrong create response: %v", response)
	}
	v := rows[0].GetValues()
	if v[0].GetGraphIdText() != "node-1:1" || v[1].GetGraphIdText() != "node-2:1" ||
		v[2].GetGraphIdText() != "edge-1:1" || v[3].GetGraphIdText() != "fragment-1:1" || v[4].GetInteger() != -42 {
		t.Fatalf("wrong create response: %v", response)
	}
	response, err = run("FROM EDGE('edge-1:1') AS e RETURN e._id, e.weight")
	if err != nil || len(response.GetRows().GetRows()) != 1 || response.GetRows().GetRows()[0].GetValues()[1].GetInteger() != -42 {
		t.Fatalf("point read: %v, %v", response, err)
	}
	for _, tc := range []struct {
		query string
		code  codes.Code
	}{
		{"WRITE { CREATE NODE AS n; UPDATE EDGE('edge-1:1') SET weight = 'bad'; }", codes.FailedPrecondition},
		{"WRITE { CREATE FRAGMENT FOR NODE('node-1:1') AS f; }", codes.FailedPrecondition},
		{"WRITE { ADD NODE('node-2:1') TO FRAGMENT_BY_ID('fragment-1:1'); }", codes.FailedPrecondition},
		{"WRITE { CREATE NODE AS n; CREATE EDGE FROM n TO NODE('node-99:1') AS e; }", codes.NotFound},
		{"WRITE { LET e = EDGE('edge-1:1'); REMOVE e.weight; DELETE e; RETURN e._id, e.weight }", codes.OK},
		{"WRITE { DELETE EDGE('edge-1:1'); }", codes.OK},
	} {
		response, err := run(tc.query)
		if status.Code(err) != tc.code {
			t.Fatalf("%s: got %v, want %v", tc.query, err, tc.code)
		}
		if strings.Contains(tc.query, "RETURN e._id") {
			row := response.GetRows().GetRows()
			if len(row) != 1 || row[0].GetValues()[0].GetGraphIdText() != "edge-1:1" || !row[0].GetValues()[1].GetNull() {
				t.Fatalf("return after delete: %v", response)
			}
		}
	}
	response, err = run("WRITE { CREATE NODE AS n; RETURN n._id }")
	if err != nil || len(response.GetRows().GetRows()) != 1 || response.GetRows().GetRows()[0].GetValues()[0].GetGraphIdText() != "node-5:1" {
		t.Fatalf("rolled-back IDs must be skipped: %v, %v", response, err)
	}
}

func TestQueryWriteOwnerAttributesAndTiming(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { _ = db.Close() })
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	ctx := context.Background()
	if _, err := client.Query(ctx, &pb.QueryRequest{Text: "WRITE { CREATE NODE AS a; CREATE NODE AS b; " +
		"CREATE EDGE FROM a TO b AS e; UPDATE a SET count = 5; UPDATE b SET count = 'fixed'; }"}); err != nil {
		t.Fatal(err)
	}
	batch := &pb.QueryRowBatch{
		Columns: []*pb.QueryInputColumn{
			{Name: "owner", Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID},
			{Name: "label", Type: pb.QueryInputType_QUERY_INPUT_TYPE_STRING},
			{Name: "count", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64},
		},
	}
	row := func(id, label string, count int64) *pb.QueryInputRow {
		return &pb.QueryInputRow{Values: []*pb.QueryInputValue{
			{Value: &pb.QueryInputValue_GraphId{GraphId: id}},
			{Value: &pb.QueryInputValue_StringValue{StringValue: label}},
			{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: count}},
		}}
	}
	request := func(kind string) *pb.QueryRequest {
		return &pb.QueryRequest{
			Text: "WRITE FOR r IN $rows { UPDATE " + kind + "(r.owner) SET label = r.label; " +
				"UPDATE " + kind + "(r.owner) SET count = 0; UPDATE " + kind + "(r.owner) SET count = r.count; }",
			TypedParameters: map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}},
		}
	}
	check := func(text, label string, count int64) {
		t.Helper()
		result, err := client.Query(ctx, &pb.QueryRequest{Text: text})
		if err != nil || len(result.GetRows().GetRows()) != 1 {
			t.Fatalf("read %s: %v, %v", text, result, err)
		}
		values := result.GetRows().GetRows()[0].GetValues()
		if len(values) != 2 || values[0].GetStringValue() != label || values[0].GetNull() ||
			values[1].GetInteger() != count || values[1].GetNull() {
			t.Fatalf("read %s: %v", text, values)
		}
	}
	batch.Rows = []*pb.QueryInputRow{row("node-1:1", "first", 8)}
	var trailer metadata.MD
	timed := metadata.AppendToOutgoingContext(ctx, "metagraph-write-timing", "1")
	if _, err := client.Query(timed, request("NODE"), grpc.Trailer(&trailer)); err != nil {
		t.Fatal(err)
	}
	duration := func(key string) int64 {
		t.Helper()
		values := trailer.Get(key)
		if len(values) != 1 {
			t.Fatalf("missing %s in %v", key, trailer)
		}
		ns, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil || ns < 0 {
			t.Fatalf("invalid %s in %v", key, trailer)
		}
		return ns
	}
	execute, commit := duration("metagraph-write-execute-ns"), duration("metagraph-write-commit-ns")
	if wait := duration("metagraph-write-commit-wait-ns"); execute == 0 || commit == 0 || wait > commit {
		t.Fatalf("invalid write timing: %v", trailer)
	}
	const readNode = "FROM NODE('node-1:1') AS n RETURN n.label, n.count"
	check(readNode, "first", 8)
	batch.Rows = []*pb.QueryInputRow{row("node-1:1", "rolled back", 10), row("node-2:1", "wrong type", 12)}
	if _, err := client.Query(ctx, request("NODE")); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "строка 2") {
		t.Fatalf("expected the second row to abort the batch, got %v", err)
	}
	check(readNode, "first", 8)
	batch.Rows = []*pb.QueryInputRow{row("edge-1:1", "edge", 15)}
	if _, err := client.Query(ctx, request("EDGE"), grpc.Trailer(&trailer)); err != nil {
		t.Fatal(err)
	}
	if len(trailer.Get("metagraph-write-commit-ns")) != 0 {
		t.Fatalf("unrequested timing: %v", trailer)
	}
	check("FROM EDGE('edge-1:1') AS e RETURN e.label, e.count", "edge", 15)
}

func TestQueryWriteOversizedResponseRollsBack(t *testing.T) {
	const limit = 3 << 20
	db := openQueryTestDatabase(t)
	db.Config.System.QueryResultMaxBytes = limit
	t.Cleanup(func() { db.Close() })
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	ctx := context.Background()
	projections := make([]string, 64)
	for i := range projections {
		projections[i] = fmt.Sprintf("n.payload AS c%d", i)
	}
	_, err := client.Query(ctx, &pb.QueryRequest{
		Text: "WRITE { CREATE NODE AS n; UPDATE n SET payload = $data; RETURN " + strings.Join(projections, ",") + " }",
		TypedParameters: map[string]*pb.QueryParameter{
			// Below the executor's lower bound, but above the wire limit after
			// protobuf lengths and the column names have been added.
			"data": {Value: &pb.QueryParameter_StringValue{StringValue: strings.Repeat("x", limit/len(projections)-6)}},
		},
	})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("got %v, want ResourceExhausted", err)
	}
	got, err := client.Query(ctx, &pb.QueryRequest{Text: "FROM NODE('node-1:1') AS n RETURN n._id"})
	if err != nil || len(got.GetRows().GetRows()) != 0 {
		t.Fatalf("oversized result committed a node: %v, %v", got, err)
	}
}

func TestQueryWriteRequestLimitPrecedesParameterValidation(t *testing.T) {
	client := newQueryTestClient(t, &MetaDBService{})
	_, err := client.Query(context.Background(), &pb.QueryRequest{
		Text: "// комментарий\nEXPLAIN write { CREATE NODE AS n; UPDATE n SET payload = $data; }",
		TypedParameters: map[string]*pb.QueryParameter{
			"data": {Value: &pb.QueryParameter_StringValue{StringValue: strings.Repeat("x", query.MAX_WRITE_REQUEST_BYTES)}},
			"bad":  {},
		},
	})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("got %v, want ResourceExhausted before unpacking parameters", err)
	}
}

func TestQueryRejectsNilParameterVariants(t *testing.T) {
	service := &MetaDBService{}
	for _, parameter := range []*pb.QueryParameter{
		{Value: (*pb.QueryParameter_GraphId)(nil)},
		{Value: (*pb.QueryParameter_StringValue)(nil)},
		{Value: (*pb.QueryParameter_IntegerValue)(nil)},
		{Value: (*pb.QueryParameter_RowBatch)(nil)},
		{Value: &pb.QueryParameter_RowBatch{RowBatch: &pb.QueryRowBatch{
			Columns: []*pb.QueryInputColumn{{Name: "weight", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64}},
			Rows:    []*pb.QueryInputRow{{Values: []*pb.QueryInputValue{{Value: (*pb.QueryInputValue_IntegerValue)(nil)}}}},
		}}},
	} {
		_, err := service.Query(context.Background(), &pb.QueryRequest{
			Text:            "EXPLAIN WRITE { CREATE NODE AS n; }",
			TypedParameters: map[string]*pb.QueryParameter{"bad": parameter},
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("nil parameter variant: got %v", err)
		}
	}
}
