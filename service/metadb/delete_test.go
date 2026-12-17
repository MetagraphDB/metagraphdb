package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"reflect"

	"metagraph-db/internal/testsupport"
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
)

func TestDeletesAreIdempotent(t *testing.T) {
	mdb, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1, EnableLocks: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mdb.Close(); err != nil {
			t.Error(err)
		}
	})
	service := &testsupport.CommandFixture{Mdb: mdb}
	call := func(method string, run func(context.Context) (any, error)) (any, error) {
		return service.StorageRequest(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: method},
			func(ctx context.Context, _ any) (any, error) { return run(ctx) })
	}
	must := func(method string, run func(context.Context) (any, error)) any {
		t.Helper()
		result, err := call(method, run)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	newNode := func() uint64 {
		return must("/MetagraphDB/CreateNode", func(ctx context.Context) (any, error) {
			return service.CreateNode(ctx, &pb.CreateNodeRequest{})
		}).(*pb.GraphId).GetEntityId()
	}
	owner, left, right := newNode(), newNode(), newNode()
	link := must("/MetagraphDB/CreateEdge", func(ctx context.Context) (any, error) {
		return service.CreateEdge(ctx, &pb.CreateEdgeRequest{NodeFrom: left, NodeTo: right})
	}).(*pb.GraphId).GetEntityId()
	fragment := must("/MetagraphDB/CreateFragment", func(ctx context.Context) (any, error) {
		return service.CreateFragment(ctx, &pb.CreateFragmentRequest{
			AssignTo: owner, Nodes: []uint64{left, right}, Edges: []uint64{link},
		})
	}).(*pb.GraphId).GetEntityId()
	for _, id := range []uint64{link, left, right} {
		must("/MetagraphDB/SetAttributeString", func(ctx context.Context) (any, error) {
			return service.SetAttributeString(ctx, &pb.SetAttrString{EntityId: id, Name: "test", Value: "data"})
		})
	}

	for _, tc := range []struct {
		name, method string
		delete       func(context.Context) (any, error)
	}{
		{"attribute", "/MetagraphDB/DeleteAttribute", func(ctx context.Context) (any, error) {
			return service.DeleteAttribute(ctx, &pb.DeleteAttributeRequest{EntityId: right, Name: "test"})
		}},
		{"fragment with cascade over shared edge", "/MetagraphDB/DeleteFragment", func(ctx context.Context) (any, error) {
			return service.DeleteFragment(ctx, &pb.DeleteEntityRequest{EntityId: fragment, ClearFragment: true})
		}},
		{"already absent edge", "/MetagraphDB/DeleteEdge", func(ctx context.Context) (any, error) {
			return service.DeleteEdge(ctx, &pb.DeleteEntityRequest{EntityId: link})
		}},
		{"node", "/MetagraphDB/DeleteNode", func(ctx context.Context) (any, error) {
			return service.DeleteNode(ctx, &pb.DeleteEntityRequest{EntityId: owner})
		}},
		{"attribute of absent node", "/MetagraphDB/DeleteAttribute", func(ctx context.Context) (any, error) {
			return service.DeleteAttribute(ctx, &pb.DeleteAttributeRequest{EntityId: owner, Name: "test"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !must(tc.method, tc.delete).(*pb.Ok).GetOk() {
				t.Fatal("first delete returned ok=false")
			}
			after := recordIDs(t, mdb)
			if !must(tc.method, tc.delete).(*pb.Ok).GetOk() {
				t.Fatal("repeat delete returned ok=false")
			}
			if !reflect.DeepEqual(recordIDs(t, mdb), after) {
				t.Fatal("repeat delete changed the graph")
			}
		})
	}
	if after := recordIDs(t, mdb); len(after.Nodes)+len(after.Edges)+len(after.Fragments)+len(after.Attributes) != 0 {
		t.Fatalf("unexpected records after deletion: %v", after)
	}
	for _, id := range []uint64{0, link} {
		_, err := call("/MetagraphDB/DeleteNode", func(ctx context.Context) (any, error) {
			return service.DeleteNode(ctx, &pb.DeleteEntityRequest{EntityId: id})
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("DeleteNode for invalid ID %d = %v", id, err)
		}
	}
}

type graphIDs struct{ Nodes, Edges, Fragments, Attributes []graphid.GraphID }

func recordIDs(t *testing.T, db *database.MetagraphDb) graphIDs {
	t.Helper()
	var out graphIDs
	var err error
	if out.Nodes, err = testsupport.RecordIDs(db.NodeRepo); err != nil {
		t.Fatal(err)
	}
	if out.Edges, err = testsupport.RecordIDs(db.EdgeRepo); err != nil {
		t.Fatal(err)
	}
	if out.Attributes, err = testsupport.RecordIDs(db.AttributeRepo); err != nil {
		t.Fatal(err)
	}
	if err = db.FragmentRepo.Iter(func(f *entities.Fragment) { out.Fragments = append(out.Fragments, f.Id) }); err != nil {
		t.Fatal(err)
	}
	return out
}
