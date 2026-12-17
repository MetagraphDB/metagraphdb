package tests

import (
	context "context"
	"metagraph-db/internal/testsupport"
	pb "metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/utils"
	"reflect"
	"testing"
)

// TestMetaDBService_GetEdgesFrom tests the GetEdgesFrom method
func TestMetaDBService_GetEdgesFrom(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	nodeFrom, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}

	nodeTo1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo1: %v", err)
	}

	nodeTo2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo2: %v", err)
	}

	e1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo1.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge from nodeFrom to nodeTo1: %v", err)
	}

	e2, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge from nodeFrom to nodeTo2: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.GraphId
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphIdArray
		wantErr bool
	}{
		{
			name: "Successful GetEdgesFrom",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: nodeFrom.EntityId,
				},
			},
			want: &pb.GraphIdArray{
				EntityIds: []uint64{e1.EntityId, e2.EntityId},
			},
			wantErr: false,
		},
		{
			name: "Failed GetEdgesFrom with Invalid NodeId",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: 0,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.GetEdgesFrom(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetEdgesFrom() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.GetEdgesFrom() = %v, want %v", got, tt.want)
			}
			if !tt.wantErr {
				// Check that created data from MetagraphDb is complement to the response
				nodeId, _ := graphid.Unmarshall(tt.args.r.EntityId)
				node, fetchErr := m.Mdb.Node_FetchById(nodeId, tt.args.ctx)
				if fetchErr != nil {
					t.Fatalf("Failed to fetch node: %v", fetchErr)
				}
				err := m.Mdb.Node_FetchEdges(node, tt.args.ctx)
				if err != nil {
					t.Fatalf("Error fetching edges: %v", err)
				}
				edgesArray := make([]uint64, 0, len(node.GetEdgesFrom()))
				for _, e := range node.GetEdgesFrom() {
					edgesArray = append(edgesArray, e.GraphId().Marshall())
				}
				utils.SortUint64InPlace(&edgesArray)
				if !reflect.DeepEqual(edgesArray, tt.want.EntityIds) {
					t.Errorf("Fetched edges do not match: %v != %v", edgesArray, tt.want.EntityIds)
				}
			}
		})
	}
}

// TestMetaDBService_GetEdgesTo tests the GetEdgesTo method
func TestMetaDBService_GetEdgesTo(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	nodeFrom1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom1: %v", err)
	}

	nodeFrom2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom2: %v", err)
	}

	e1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom1.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge from nodeFrom1 to nodeTo: %v", err)
	}

	e2, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom2.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge from nodeFrom2 to nodeTo: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.GraphId
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphIdArray
		wantErr bool
	}{
		{
			name: "Successful GetEdgesTo",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: nodeTo.EntityId,
				},
			},
			want: &pb.GraphIdArray{
				EntityIds: sortUint64([]uint64{e1.EntityId, e2.EntityId}),
			},
			wantErr: false,
		},
		{
			name: "Failed GetEdgesTo with Invalid NodeId",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: 0,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.GetEdgesTo(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetEdgesTo() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.GetEdgesTo() = %v, want %v", got, tt.want)
			}
			if !tt.wantErr {
				// Check that created data from MetagraphDb is complement to the response
				nodeId, _ := graphid.Unmarshall(nodeTo.EntityId)
				node, fetchErr := m.Mdb.Node_FetchById(nodeId, tt.args.ctx)
				if fetchErr != nil {
					t.Fatalf("Failed to fetch node: %v", fetchErr)
				}
				err := m.Mdb.Node_FetchEdges(node, tt.args.ctx)
				if err != nil {
					t.Fatalf("Error fetching edges: %v", err)
				}
				edgesArray := make([]uint64, 0, len(node.GetEdgesTo()))
				for _, e := range node.GetEdgesTo() {
					edgesArray = append(edgesArray, e.GraphId().Marshall())
				}
				edgesArray = sortUint64(edgesArray)
				if !reflect.DeepEqual(edgesArray, tt.want.EntityIds) {
					t.Errorf("Fetched edges do not match: %v != %v", edgesArray, tt.want.EntityIds)
				}
			}
		})
	}
}

// TestMetaDBService_GetFragmentFromEntity tests the GetFragmentFromEntity method
func TestMetaDBService_GetFragmentFromEntity(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: node.EntityId,
		Nodes:    []uint64{node.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.GraphId
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful GetFragmentFromEntity",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: node.EntityId,
				},
			},
			want: &pb.GraphId{
				EntityId: fragment.EntityId,
			},
			wantErr: false,
		},
		{
			name: "Failed GetFragmentFromEntity with Invalid NodeId",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: 0,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.GetFragmentFromEntity(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetFragmentFromEntity() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.GetFragmentFromEntity() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_GetEntityFromFragment tests the GetEntityFromFragment method
func TestMetaDBService_GetEntityFromFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: node.EntityId,
		Nodes:    []uint64{node.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.GraphId
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful GetEntityFromFragment",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: fragment.EntityId,
				},
			},
			want: &pb.GraphId{
				EntityId: node.EntityId,
			},
			wantErr: false,
		},
		{
			name: "Failed GetEntityFromFragment with Invalid FragmentId",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: 0,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.GetEntityFromFragment(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetEntityFromFragment() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.GetEntityFromFragment() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_GetFragmentEntities tests the GetFragmentEntities method
func TestMetaDBService_GetFragmentEntities(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	assigneeNode, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assigneeNode: %v", err)
	}

	edge, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assigneeNode.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}
	type args struct {
		ctx context.Context
		r   *pb.GraphId
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GetFragmentEntitiesResponse
		wantErr bool
	}{
		{
			name: "Successful GetFragmentEntities",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: fragment.EntityId,
				},
			},
			want: &pb.GetFragmentEntitiesResponse{
				Nodes: []uint64{node1.EntityId, node2.EntityId},
				Edges: []uint64{edge.EntityId},
			},
			wantErr: false,
		},
		{
			name: "Failed GetFragmentEntities with Invalid FragmentId",
			args: args{
				ctx: context.Background(),
				r: &pb.GraphId{
					EntityId: 0,
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.GetFragmentEntities(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetFragmentEntities() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.GetFragmentEntities() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_IsEdgeFrom tests the IsEdgeFrom method
func TestMetaDBService_IsEdgeFrom(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Generate test fixtures
	nodeFrom, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	edge, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.IsEdgeFromRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.Ok
		wantErr bool
	}{
		{
			name: "Successful IsEdgeFrom Check",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeFromRequest{
					NodeId: nodeFrom.EntityId,
					EdgeId: edge.EntityId,
				},
			},
			want: &pb.Ok{
				Ok: true,
			},
			wantErr: false,
		},
		{
			name: "Failed IsEdgeFrom Check with Invalid NodeId",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeFromRequest{
					NodeId: 0, // Invalid NodeId
					EdgeId: edge.EntityId,
				},
			},
			wantErr: true,
		},
		{
			name: "Failed IsEdgeFrom Check with Invalid EdgeId",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeFromRequest{
					NodeId: nodeFrom.EntityId,
					EdgeId: 0, // Invalid EdgeId
				},
			},
			wantErr: true,
		},
		{
			name: "Failed IsEdgeFrom Check with Mismatched Node and Edge",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeFromRequest{
					NodeId: nodeTo.EntityId, // Mismatched NodeId
					EdgeId: edge.EntityId,
				},
			},
			want: &pb.Ok{
				Ok: false,
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.IsEdgeFrom(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.IsEdgeFrom() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.IsEdgeFrom() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_IsEdgeTo tests the IsEdgeTo method
func TestMetaDBService_IsEdgeTo(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Generate test fixtures
	nodeFrom, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	edge, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.IsEdgeToRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.Ok
		wantErr bool
	}{
		{
			name: "Successful IsEdgeTo Check",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeToRequest{
					NodeId: nodeTo.EntityId,
					EdgeId: edge.EntityId,
				},
			},
			want: &pb.Ok{
				Ok: true,
			},
			wantErr: false,
		},
		{
			name: "Failed IsEdgeTo Check with Invalid NodeId",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeToRequest{
					NodeId: 0, // Invalid NodeId
					EdgeId: edge.EntityId,
				},
			},
			wantErr: true,
		},
		{
			name: "Failed IsEdgeTo Check with Invalid EdgeId",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeToRequest{
					NodeId: nodeTo.EntityId,
					EdgeId: 0, // Invalid EdgeId
				},
			},
			wantErr: true,
		},
		{
			name: "Failed IsEdgeTo Check with Mismatched Node and Edge",
			args: args{
				ctx: context.Background(),
				r: &pb.IsEdgeToRequest{
					NodeId: nodeFrom.EntityId, // Mismatched NodeId
					EdgeId: edge.EntityId,
				},
			},
			want: &pb.Ok{
				Ok: false,
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.IsEdgeTo(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.IsEdgeTo() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.IsEdgeTo() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_Traverse tests the Traverse method
func TestMetaDBService_Traverse(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Generate test fixtures
	nodeFrom, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	edge, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	// Additional node not connected by the edge
	nodeDisconnected, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeDisconnected: %v", err)
	}
	type args struct {
		ctx context.Context
		r   *pb.TraverseRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful Traverse Request",
			args: args{
				ctx: context.Background(),
				r: &pb.TraverseRequest{
					NodeFrom: nodeFrom.EntityId,
					EdgeId:   edge.EntityId,
					Oriented: true,
				},
			},
			want: &pb.GraphId{
				EntityId: nodeTo.EntityId,
			},
			wantErr: false,
		},
		{
			name: "Failed Traverse Request with Invalid EdgeId",
			args: args{
				ctx: context.Background(),
				r: &pb.TraverseRequest{
					NodeFrom: nodeFrom.EntityId,
					EdgeId:   0, // Invalid EdgeId
					Oriented: true,
				},
			},
			wantErr: true,
		},
		{
			name: "Failed Traverse Request with Invalid NodeFrom",
			args: args{
				ctx: context.Background(),
				r: &pb.TraverseRequest{
					NodeFrom: 0, // Invalid NodeFrom
					EdgeId:   edge.EntityId,
					Oriented: true,
				},
			},
			wantErr: true,
		},
		{
			name: "Failed Traverse Request from Node not connected by the Edge",
			args: args{
				ctx: context.Background(),
				r: &pb.TraverseRequest{
					NodeFrom: nodeDisconnected.EntityId,
					EdgeId:   edge.EntityId,
					Oriented: true,
				},
			},
			want:    nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.Traverse(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.Traverse() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.Traverse() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMetaDBService_GetFragmentFromEntity_AssigneeFragment tests that GetFragmentFromEntity returns assignee's fragment
func TestMetaDBService_GetFragmentFromEntity_AssigneeFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create assigneeNode
	assigneeNode, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assigneeNode: %v", err)
	}

	// Create fragment with assignee=assigneeNode
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assigneeNode.EntityId,
		Nodes:    []uint64{},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// GetFragmentFromEntity(assigneeNode) → should return the fragment
	gotFragment, err := m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: assigneeNode.EntityId})
	if err != nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return fragment, got error: %v", err)
	}
	if gotFragment == nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return fragment, got nil")
	} else if gotFragment.EntityId != fragment.EntityId {
		t.Errorf("GetFragmentFromEntity(assigneeNode) returned wrong fragment: got %v, want %v", gotFragment.EntityId, fragment.EntityId)
	}

	// Create node2 (NOT an assignee)
	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	// GetFragmentFromEntity(node2) → should return error or empty
	gotFragment2, err := m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: node2.EntityId})
	if err == nil && gotFragment2 != nil {
		t.Errorf("GetFragmentFromEntity(node2) should return error or nil, got fragment: %v", gotFragment2)
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_SingleFragment tests GetFragmentsContainingEntity with single fragment
func TestMetaDBService_GetFragmentsContainingEntity_SingleFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create node1
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	// Create assignee
	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment with assignee, nodes=[node1]
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment]
	result1, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) failed: %v", err)
	}
	if len(result1.FragmentIds) != 1 || result1.FragmentIds[0] != fragment.EntityId {
		t.Errorf("GetFragmentsContainingEntity(node1) = %v, want [%v]", result1.FragmentIds, fragment.EntityId)
	}

	// GetFragmentsContainingEntity(assignee) → [] (assignee is not in inclusions)
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: assignee.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(assignee) failed: %v", err)
	}
	if len(result2.FragmentIds) != 0 {
		t.Errorf("GetFragmentsContainingEntity(assignee) = %v, want []", result2.FragmentIds)
	}

	// Create node2 (not in any fragment)
	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	// GetFragmentsContainingEntity(node2) → []
	result3, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node2.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node2) failed: %v", err)
	}
	if len(result3.FragmentIds) != 0 {
		t.Errorf("GetFragmentsContainingEntity(node2) = %v, want []", result3.FragmentIds)
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_MultipleFragments tests GetFragmentsContainingEntity with multiple fragments
func TestMetaDBService_GetFragmentsContainingEntity_MultipleFragments(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create node1
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	// Create assignee1
	assignee1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee1: %v", err)
	}

	// Create fragment1 with node1 in inclusions
	fragment1, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee1.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment1: %v", err)
	}

	// Create assignee2
	assignee2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee2: %v", err)
	}

	// Create fragment2 with node1 in inclusions
	fragment2, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee2.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment2: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment1, fragment2] (order doesn't matter)
	result, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) failed: %v", err)
	}
	if len(result.FragmentIds) != 2 {
		t.Errorf("GetFragmentsContainingEntity(node1) returned %d fragments, want 2", len(result.FragmentIds))
	}
	// Check that both fragments are in the result
	foundFragment1 := false
	foundFragment2 := false
	for _, fid := range result.FragmentIds {
		if fid == fragment1.EntityId {
			foundFragment1 = true
		}
		if fid == fragment2.EntityId {
			foundFragment2 = true
		}
	}
	if !foundFragment1 || !foundFragment2 {
		t.Errorf("GetFragmentsContainingEntity(node1) = %v, want [%v, %v]", result.FragmentIds, fragment1.EntityId, fragment2.EntityId)
	}

	// Create assignee3
	assignee3, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee3: %v", err)
	}

	// Create fragment3 WITHOUT node1
	_, err = m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee3.EntityId,
		Nodes:    []uint64{},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment3: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → still [fragment1, fragment2]
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) failed: %v", err)
	}
	if len(result2.FragmentIds) != 2 {
		t.Errorf("GetFragmentsContainingEntity(node1) after fragment3 returned %d fragments, want 2", len(result2.FragmentIds))
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_AfterRemoval tests GetFragmentsContainingEntity after removing entity from fragment
func TestMetaDBService_GetFragmentsContainingEntity_AfterRemoval(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create node1
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	// Create assignee1
	assignee1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee1: %v", err)
	}

	// Create fragment1 with node1
	fragment1, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee1.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment1: %v", err)
	}

	// Create assignee2
	assignee2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee2: %v", err)
	}

	// Create fragment2 with node1
	fragment2, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee2.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment2: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment1, fragment2]
	result1, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) failed: %v", err)
	}
	if len(result1.FragmentIds) != 2 {
		t.Errorf("GetFragmentsContainingEntity(node1) returned %d fragments, want 2", len(result1.FragmentIds))
	}

	// RemoveFromFragment(fragment1, node1)
	_, err = m.RemoveFromFragment(context.Background(), &pb.RemoveFromFragmentRequest{
		EntityId:   node1.EntityId,
		FragmentId: fragment1.EntityId,
	})
	if err != nil {
		t.Fatalf("RemoveFromFragment(fragment1, node1) failed: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment2] only
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) after removal failed: %v", err)
	}
	if len(result2.FragmentIds) != 1 || result2.FragmentIds[0] != fragment2.EntityId {
		t.Errorf("GetFragmentsContainingEntity(node1) after removal = %v, want [%v]", result2.FragmentIds, fragment2.EntityId)
	}

	// RemoveFromFragment(fragment2, node1)
	_, err = m.RemoveFromFragment(context.Background(), &pb.RemoveFromFragmentRequest{
		EntityId:   node1.EntityId,
		FragmentId: fragment2.EntityId,
	})
	if err != nil {
		t.Fatalf("RemoveFromFragment(fragment2, node1) failed: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → []
	result3, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) after all removals failed: %v", err)
	}
	if len(result3.FragmentIds) != 0 {
		t.Errorf("GetFragmentsContainingEntity(node1) after all removals = %v, want []", result3.FragmentIds)
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_AfterFragmentDeletion tests GetFragmentsContainingEntity after deleting fragment
func TestMetaDBService_GetFragmentsContainingEntity_AfterFragmentDeletion(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create node1
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	// Create assignee1
	assignee1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee1: %v", err)
	}

	// Create fragment1 with node1
	fragment1, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee1.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment1: %v", err)
	}

	// Create assignee2
	assignee2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee2: %v", err)
	}

	// Create fragment2 with node1
	fragment2, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee2.EntityId,
		Nodes:    []uint64{node1.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment2: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment1, fragment2]
	result1, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) failed: %v", err)
	}
	if len(result1.FragmentIds) != 2 {
		t.Errorf("GetFragmentsContainingEntity(node1) returned %d fragments, want 2", len(result1.FragmentIds))
	}

	// DeleteFragment(fragment1)
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment1.EntityId,
		ClearFragment: false,
	})
	if err != nil {
		t.Fatalf("DeleteFragment(fragment1) failed: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → [fragment2] only
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) after deletion failed: %v", err)
	}
	if len(result2.FragmentIds) != 1 || result2.FragmentIds[0] != fragment2.EntityId {
		t.Errorf("GetFragmentsContainingEntity(node1) after deletion = %v, want [%v]", result2.FragmentIds, fragment2.EntityId)
	}

	// DeleteFragment(fragment2)
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment2.EntityId,
		ClearFragment: false,
	})
	if err != nil {
		t.Fatalf("DeleteFragment(fragment2) failed: %v", err)
	}

	// GetFragmentsContainingEntity(node1) → []
	result3, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: node1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(node1) after all deletions failed: %v", err)
	}
	if len(result3.FragmentIds) != 0 {
		t.Errorf("GetFragmentsContainingEntity(node1) after all deletions = %v, want []", result3.FragmentIds)
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_WithEdges tests GetFragmentsContainingEntity with edges
func TestMetaDBService_GetFragmentsContainingEntity_WithEdges(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create nodes for edge
	nodeFrom, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	// Create edge1
	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	// Create assignee1
	assignee1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee1: %v", err)
	}

	// Create fragment1 with edges=[edge1]
	fragment1, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee1.EntityId,
		Nodes:    []uint64{},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment1: %v", err)
	}

	// Create assignee2
	assignee2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee2: %v", err)
	}

	// Create fragment2 with edges=[edge1]
	fragment2, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee2.EntityId,
		Nodes:    []uint64{},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment2: %v", err)
	}

	// GetFragmentsContainingEntity(edge1) → [fragment1, fragment2]
	result1, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: edge1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(edge1) failed: %v", err)
	}
	if len(result1.FragmentIds) != 2 {
		t.Errorf("GetFragmentsContainingEntity(edge1) returned %d fragments, want 2", len(result1.FragmentIds))
	}

	// RemoveFromFragment(fragment1, edge1)
	_, err = m.RemoveFromFragment(context.Background(), &pb.RemoveFromFragmentRequest{
		EntityId:   edge1.EntityId,
		FragmentId: fragment1.EntityId,
	})
	if err != nil {
		t.Fatalf("RemoveFromFragment(fragment1, edge1) failed: %v", err)
	}

	// GetFragmentsContainingEntity(edge1) → [fragment2]
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: edge1.EntityId})
	if err != nil {
		t.Errorf("GetFragmentsContainingEntity(edge1) after removal failed: %v", err)
	}
	if len(result2.FragmentIds) != 1 || result2.FragmentIds[0] != fragment2.EntityId {
		t.Errorf("GetFragmentsContainingEntity(edge1) after removal = %v, want [%v]", result2.FragmentIds, fragment2.EntityId)
	}
}

// TestMetaDBService_GetFragmentsContainingEntity_InvalidEntity tests GetFragmentsContainingEntity with invalid entity ID
func TestMetaDBService_GetFragmentsContainingEntity_InvalidEntity(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// GetFragmentsContainingEntity(0) → error
	result1, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: 0})
	if err == nil {
		t.Errorf("GetFragmentsContainingEntity(0) should return error, got: %v", result1)
	}

	// GetFragmentsContainingEntity(999999) → error or empty list
	result2, err := m.GetFragmentsContainingEntity(context.Background(), &pb.GraphId{EntityId: 999999})
	if err != nil {
		// Error is acceptable for non-existent entity
	} else if result2 != nil && len(result2.FragmentIds) > 0 {
		t.Errorf("GetFragmentsContainingEntity(999999) should return error or empty list, got: %v", result2.FragmentIds)
	}
}
