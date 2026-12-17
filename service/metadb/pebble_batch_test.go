package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"metagraph-db/internal/testsupport"
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
)

func TestPebbleBatchMatchesPointReads(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{
				PebbleDir: t.TempDir(), PebbleLayout: layout, PebbleCacheMiB: 64,
				PebbleBatchMin: 1, MachineID: 1, EnableLocks: true,
			}}
			db, err := database.NewMetagraphDB(conf)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			service := &testsupport.CommandFixture{Mdb: db}
			ctx := context.Background()
			call := func(method string, handler func(context.Context) (any, error)) any {
				t.Helper()
				result, err := service.StorageRequest(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method},
					func(ctx context.Context, _ any) (any, error) { return handler(ctx) })
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			newNode := func() uint64 {
				return call("/MetagraphDB/CreateNode", func(ctx context.Context) (any, error) {
					return service.CreateNode(ctx, &pb.CreateNodeRequest{})
				}).(*pb.GraphId).EntityId
			}
			newEdge := func(from, to uint64) uint64 {
				return call("/MetagraphDB/CreateEdge", func(ctx context.Context) (any, error) {
					return service.CreateEdge(ctx, &pb.CreateEdgeRequest{NodeFrom: from, NodeTo: to})
				}).(*pb.GraphId).EntityId
			}
			left, right, third := newNode(), newNode(), newNode()
			edge, loop := newEdge(left, right), newEdge(left, left)
			fragment := call("/MetagraphDB/CreateFragment", func(ctx context.Context) (any, error) {
				return service.CreateFragment(ctx, &pb.CreateFragmentRequest{AssignTo: loop, Nodes: []uint64{third}})
			}).(*pb.GraphId).EntityId
			for _, id := range []uint64{left, right, edge, loop, third} {
				for _, name := range []string{"first", "middle", "last"} {
					call("/MetagraphDB/SetAttributeString", func(ctx context.Context) (any, error) {
						return service.SetAttributeString(ctx, &pb.SetAttrString{EntityId: id, Name: name, Value: "строка"})
					})
				}
				call("/MetagraphDB/SetAttributeInt64", func(ctx context.Context) (any, error) {
					return service.SetAttributeInt64(ctx, &pb.SetAttrInt64{EntityId: id, Name: "integer", Value: -42})
				})
			}

			// Break one chain inside the snapshot, as can happen with old corrupt data.
			err = db.WithStorageRequest(ctx, true, func(request *database.MetagraphDb) error {
				id, err := graphid.Unmarshall(third)
				if err != nil {
					return err
				}
				node, err := request.NodeRepo.GetByID(id)
				if err != nil {
					return err
				}
				return request.AttributeRepo.Delete(node.GetFirstAttributeId())
			})
			if err != nil {
				t.Fatal(err)
			}
			missing := left + (100 << 8)
			req := &pb.GetEntitiesBatchRequest{EntityIds: []uint64{loop, 0, right, edge, fragment, missing, left, third, edge, loop}}
			read := func(minimum int) *pb.GetEntitiesBatchResponse {
				conf.System.PebbleBatchMin = minimum
				return call("/MetagraphDB/GetEntitiesBatch", func(ctx context.Context) (any, error) {
					return service.GetEntitiesBatch(ctx, req)
				}).(*pb.GetEntitiesBatchResponse)
			}
			point, ordered := read(0), read(1)
			if want := 6; len(ordered.Entities) != want {
				t.Fatalf("got %d entities, want %d", len(ordered.Entities), want)
			}
			if !proto.Equal(point, ordered) {
				t.Fatalf("ordered response differs from point reads\npoint: %v\nordered: %v", point, ordered)
			}

			req.OmitAttributes = true
			point, ordered = read(0), read(1)
			if !proto.Equal(point, ordered) {
				t.Fatalf("projected batch differs from point reads")
			}
			wantIDs := []uint64{loop, right, edge, left, third, edge, loop}
			if len(ordered.Entities) != len(wantIDs) {
				t.Fatalf("got %d projected entities, want %d", len(ordered.Entities), len(wantIDs))
			}
			for i, entity := range ordered.Entities {
				var id uint64
				switch value := entity.Entity.(type) {
				case *pb.Entity_Node:
					id = value.Node.EntityId
					if len(value.Node.Attributes) > 0 {
						t.Fatal("node projection loaded attributes")
					}
				case *pb.Entity_Egde:
					id = value.Egde.EntityId
					if len(value.Egde.Attributes) > 0 {
						t.Fatal("edge projection loaded attributes")
					}
					if id == loop && value.Egde.AssignedFragment != fragment {
						t.Fatal("projection lost the assigned fragment")
					}
				}
				if id != wantIDs[i] {
					t.Fatalf("projected entity %d has ID %d, want %d", i, id, wantIDs[i])
				}
			}
		})
	}
}
