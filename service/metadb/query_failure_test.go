package metadb

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

func TestQueryBudgetFailureDetails(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	service := &MetaDBService{Mdb: db}
	ctx := context.Background()
	if _, err := service.Query(ctx, &pb.QueryRequest{Text: "WRITE { CREATE NODE AS n; }"}); err != nil {
		t.Fatal(err)
	}
	db.Config.System.QueryResultMaxBytes = 5
	for _, tc := range []struct {
		name                           string
		req                            *pb.QueryRequest
		reason, stage, side, requested string
	}{
		{name: "early projection", req: &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id"}, reason: "RESPONSE_PROJECTION_BYTES", stage: "execute_read", side: "response", requested: "6"},
		{name: "encoded envelope", req: &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id LIMIT 0"}, reason: "RESPONSE_WIRE_BYTES", stage: "encode_response", side: "response", requested: "7"},
		{name: "request text", req: &pb.QueryRequest{Text: strings.Repeat("x", query.MAX_TEXT_BYTES+1)}, reason: "REQUEST_TEXT_BYTES", stage: "compile", side: "request", requested: "65537"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Query(ctx, tc.req)
			rpc := status.Convert(err)
			if rpc.Code() != codes.ResourceExhausted || len(rpc.Details()) != 1 {
				t.Fatalf("want budget rejection with one detail, got %v", rpc.Proto())
			}
			detail, ok := rpc.Details()[0].(*errdetails.ErrorInfo)
			if !ok || detail.Domain != "metagraph-db" || detail.Reason != tc.reason || detail.Metadata["stage"] != tc.stage ||
				detail.Metadata["side"] != tc.side || detail.Metadata["requested"] != tc.requested {
				t.Fatalf("unexpected failure detail: %v", rpc.Details()[0])
			}
		})
	}
}
