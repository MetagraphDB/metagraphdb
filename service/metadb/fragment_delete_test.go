package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"reflect"

	"metagraph-db/internal/testsupport"
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
)

func TestDeleteFragmentProtectsRootOwnerAndRollsBack(t *testing.T) {
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1, EnableLocks: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	service := &testsupport.CommandFixture{Mdb: db}
	ctx := context.Background()
	invoke := func(method string, call func(context.Context) (any, error)) (any, error) {
		return service.StorageRequest(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method},
			func(ctx context.Context, _ any) (any, error) { return call(ctx) })
	}
	must := func(method string, call func(context.Context) (any, error)) any {
		t.Helper()
		result, err := invoke(method, call)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	createNode := func() uint64 {
		return must("/MetagraphDB/CreateNode", func(ctx context.Context) (any, error) {
			return service.CreateNode(ctx, &pb.CreateNodeRequest{})
		}).(*pb.GraphId).EntityId
	}
	first, incident, outside := createNode(), createNode(), createNode()
	owner := must("/MetagraphDB/CreateEdge", func(ctx context.Context) (any, error) {
		return service.CreateEdge(ctx, &pb.CreateEdgeRequest{NodeFrom: incident, NodeTo: outside})
	}).(*pb.GraphId).EntityId
	root := must("/MetagraphDB/CreateFragment", func(ctx context.Context) (any, error) {
		return service.CreateFragment(ctx, &pb.CreateFragmentRequest{AssignTo: owner, Nodes: []uint64{first, incident}})
	}).(*pb.GraphId).EntityId

	before := recordIDs(t, db)
	_, err = invoke("/MetagraphDB/DeleteFragment", func(ctx context.Context) (any, error) {
		return service.DeleteFragment(ctx, &pb.DeleteEntityRequest{EntityId: root, ClearFragment: true})
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("DeleteFragment error = %v, want FailedPrecondition", err)
	}
	if after := recordIDs(t, db); !reflect.DeepEqual(before, after) {
		t.Fatalf("failed delete changed graph: before %v; after %v", before, after)
	}
	reverse := must("/MetagraphDB/GetFragmentsContainingEntity", func(ctx context.Context) (any, error) {
		return service.GetFragmentsContainingEntity(ctx, &pb.GraphId{EntityId: first})
	}).(*pb.GetFragmentsContainingEntityResponse)
	if len(reverse.FragmentIds) != 1 || reverse.FragmentIds[0] != root {
		t.Fatalf("rollback lost membership of the first member: %v", reverse.FragmentIds)
	}
}
