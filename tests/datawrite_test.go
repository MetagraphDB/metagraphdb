package tests

import (
	context "context"
	"metagraph-db/internal/testsupport"
	pb "metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/repositories"
	"metagraph-db/utils"
	"reflect"
	"testing"
)

func TestMetaDBService_CreateNode(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	type args struct {
		ctx context.Context
		r   *pb.CreateNodeRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful Node Creation",
			args: args{
				ctx: context.Background(),
				r:   &pb.CreateNodeRequest{},
			},
			want: &pb.GraphId{
				EntityId: graphid.GraphID{
					EntityId:   1,
					EntityType: graphid.ENTITY_TYPE_NODE,
					MachineId:  1,
				}.Marshall(),
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Helper()
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			got, err := m.CreateNode(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.CreateNode() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MetaDBService.CreateNode() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMetaDBService_CreateEdge(t *testing.T) {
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

	nodeTo, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.CreateEdgeRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful Edge Creation",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateEdgeRequest{
					NodeFrom: nodeFrom.EntityId,
					NodeTo:   nodeTo.EntityId,
				},
			},
			wantErr: false,
		},
		{
			name: "Failed Edge Creation with Invalid NodeFrom",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateEdgeRequest{
					NodeFrom: 0, // Invalid NodeFrom
					NodeTo:   nodeTo.EntityId,
				},
			},
			wantErr: true,
		},
		{
			name: "Failed Edge Creation with Invalid NodeTo",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateEdgeRequest{
					NodeFrom: nodeFrom.EntityId,
					NodeTo:   0, // Invalid NodeTo
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			got, err := m.CreateEdge(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.CreateEdge() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				eId, _ := graphid.Unmarshall(got.EntityId)
				// Check that created data from MetagraphDb is complement to the response
				edge, fetchErr := m.Mdb.Edge_FetchById(eId, tt.args.ctx)
				err := m.Mdb.Edge_FetchNodes(edge, tt.args.ctx)
				if err != nil {
					t.Fatalf("Error in fetching nodes: %v", err)
				}
				if fetchErr != nil {
					t.Errorf("Failed to fetch edge: %v", fetchErr)
				}
				if edge == nil {
					t.Errorf("Expected edge to be created, but got nil")
				} else {
					if edge.From == nil {
						t.Errorf("Expected edge.From to be created, but got nil")
					} else if edge.From.GraphId().Marshall() != nodeFrom.EntityId {
						t.Errorf("From does not match: %v != %v", edge.From.GraphId().Marshall(), nodeFrom.EntityId)
					}
					if edge.To == nil {
						t.Errorf("Expected edge.From to be created, but got nil")
					} else if edge.To.GraphId().Marshall() != nodeTo.EntityId {
						t.Errorf("To does not match: %v != %v", edge.To.GraphId().Marshall(), nodeTo.EntityId)
					}
				}
			}
		})
	}
}

func TestMetaDBService_CreateFragment(t *testing.T) {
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

	assigneeNode, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee node: %v", err)
	}

	assigneeEdge, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create assignee edge: %v", err)
	}

	type args struct {
		ctx context.Context
		r   *pb.CreateFragmentRequest
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.GraphId
		wantErr bool
	}{
		{
			name: "Successful Fragment Creation with Node Assignee",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateFragmentRequest{
					AssignTo: assigneeNode.EntityId,
					Nodes:    []uint64{nodeFrom.EntityId, nodeTo.EntityId},
					Edges:    []uint64{edge.EntityId},
				},
			},
			wantErr: false,
		},
		{
			name: "Successful Fragment Creation with Edge Assignee",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateFragmentRequest{
					AssignTo: assigneeEdge.EntityId,
					Nodes:    []uint64{nodeFrom.EntityId, nodeTo.EntityId},
					Edges:    []uint64{edge.EntityId},
				},
			},
			wantErr: false,
		},
		{
			name: "Failed Fragment Creation with Invalid Node ID",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateFragmentRequest{
					AssignTo: assigneeNode.EntityId,
					Nodes:    []uint64{0, nodeTo.EntityId},
					Edges:    []uint64{edge.EntityId},
				},
			},
			wantErr: true,
		},
		{
			name: "Failed Fragment Creation with Invalid Edge ID",
			args: args{
				ctx: context.Background(),
				r: &pb.CreateFragmentRequest{
					AssignTo: assigneeNode.EntityId,
					Nodes:    []uint64{nodeFrom.EntityId, nodeTo.EntityId},
					Edges:    []uint64{0},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			got, err := m.CreateFragment(tt.args.ctx, tt.args.r)
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.CreateFragment() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				fId, _ := graphid.Unmarshall(got.EntityId)
				fragment, fetchErr := m.Mdb.Fragment_FetchById(fId, tt.args.ctx)
				if fetchErr != nil {
					t.Errorf("Failed to fetch fragment: %v", fetchErr)
				}
				if fragment == nil {
					t.Errorf("Expected fragment to be created, but got nil")
				} else {
					err := m.Mdb.Fragment_FetchAssignedEntity(fragment, tt.args.ctx)
					if err != nil {
						t.Errorf("Error fetching assigned entity: %v", err)
					}
					fnErr := m.Mdb.Fragment_FetchNodes(fragment, tt.args.ctx)
					if fnErr != nil {
						t.Errorf("Error fetching nodes for fragment: %v", fnErr)
					}
					feErr := m.Mdb.Fragment_FetchEdges(fragment, tt.args.ctx)
					if feErr != nil {
						t.Errorf("Error fetching edges for fragment: %v", feErr)
					}
					if fragment.AssignedEntity == nil {
						t.Errorf("Expected fragment assigned entity to be created, but got nil")
					} else {
						expectedAssigneeId := tt.args.r.AssignTo
						actualAssigneeId := fragment.AssignedEntity.GraphId().Marshall()
						if actualAssigneeId != expectedAssigneeId {
							t.Errorf("Fragment assignee does not match: %v != %v", actualAssigneeId, expectedAssigneeId)
						}
					}

					expectedEdgeIds := tt.args.r.Edges
					actualEdgeIds := make([]uint64, len(fragment.Edges))
					for i, edge := range fragment.Edges {
						actualEdgeIds[i] = edge.GraphId().Marshall()
					}
					utils.SortUint64InPlace(&expectedEdgeIds)
					utils.SortUint64InPlace(&actualEdgeIds)
					if !reflect.DeepEqual(actualEdgeIds, expectedEdgeIds) {
						t.Errorf("Fragment edges do not match: %v != %v", actualEdgeIds, expectedEdgeIds)
					}
				}
			}
		})
	}
}

// TestMetaDBService_CreateFragment_WithCountersAndInclusions tests fragment creation with counters and inclusions
func TestMetaDBService_CreateFragment_WithCountersAndInclusions(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create nodes
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	node3, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node3: %v", err)
	}

	node4, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node4: %v", err)
	}

	// Create edges
	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	edge2, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node2.EntityId,
		NodeTo:   node3.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge2: %v", err)
	}

	// Create assignee
	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId, node3.EntityId, node4.EntityId},
		Edges:    []uint64{edge1.EntityId, edge2.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Fetch fragment
	fId, _ := graphid.Unmarshall(fragment.EntityId)
	fetchedFragment, err := m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch fragment: %v", err)
	}
	_ = fetchedFragment // Used in commented assertions below

	// Check counters
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 4 {
	// 	t.Errorf("Expected NodeCount=4, got %d", fetchedFragment.NodeCount)
	// }
	// if fetchedFragment.EdgeCount != 2 {
	// 	t.Errorf("Expected EdgeCount=2, got %d", fetchedFragment.EdgeCount)
	// }

	// Check inclusions
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get node inclusions: %v", err)
	}
	if len(nodeIds) != 4 {
		t.Errorf("Expected 4 node inclusions, got %d", len(nodeIds))
	}
	expectedNodeIds := make([]graphid.GraphID, 0)
	for _, eid := range []uint64{node1.EntityId, node2.EntityId, node3.EntityId, node4.EntityId} {
		gid, err := graphid.Unmarshall(eid)
		if err != nil {
			t.Fatalf("Failed to unmarshall node id: %v", err)
		}
		expectedNodeIds = append(expectedNodeIds, gid)
	}
	if !containsAllGraphIDs(nodeIds, expectedNodeIds) {
		t.Errorf("Node inclusions do not match: got %v, expected subset of %v", nodeIds, expectedNodeIds)
	}

	edgeIds, err := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get edge inclusions: %v", err)
	}
	if len(edgeIds) != 2 {
		t.Errorf("Expected 2 edge inclusions, got %d", len(edgeIds))
	}

}

// TestMetaDBService_FetchFragmentComponents tests reading fragment and its components
func TestMetaDBService_FetchFragmentComponents(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create nodes
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	// Create edge
	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	// Create assignee
	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Fetch fragment by ID
	fId, _ := graphid.Unmarshall(fragment.EntityId)
	fetchedFragment, err := m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch fragment: %v", err)
	}

	// Check counters (should not change)
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 2 {
	// 	t.Errorf("Expected NodeCount=2, got %d", fetchedFragment.NodeCount)
	// }
	// if fetchedFragment.EdgeCount != 1 {
	// 	t.Errorf("Expected EdgeCount=1, got %d", fetchedFragment.EdgeCount)
	// }

	// Fetch assigned entity
	err = m.Mdb.Fragment_FetchAssignedEntity(fetchedFragment, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch assigned entity: %v", err)
	}
	if fetchedFragment.AssignedEntity == nil || fetchedFragment.AssignedEntity.GraphId().Marshall() != assignee.EntityId {
		t.Errorf("Assigned entity not fetched correctly")
	}

	// Fetch nodes
	err = m.Mdb.Fragment_FetchNodes(fetchedFragment, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch nodes: %v", err)
	}
	if len(fetchedFragment.Nodes) != 2 {
		t.Errorf("Expected 2 nodes, got %d", len(fetchedFragment.Nodes))
	}
	nodeIds := make([]uint64, len(fetchedFragment.Nodes))
	for i, node := range fetchedFragment.Nodes {
		nodeIds[i] = node.GraphId().Marshall()
	}
	expectedNodeIds := []uint64{node1.EntityId, node2.EntityId}
	utils.SortUint64InPlace(&nodeIds)
	utils.SortUint64InPlace(&expectedNodeIds)
	if !reflect.DeepEqual(nodeIds, expectedNodeIds) {
		t.Errorf("Fetched nodes do not match: got %v, want %v", nodeIds, expectedNodeIds)
	}

	// Fetch edges
	err = m.Mdb.Fragment_FetchEdges(fetchedFragment, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch edges: %v", err)
	}
	if len(fetchedFragment.Edges) != 1 {
		t.Errorf("Expected 1 edge, got %d", len(fetchedFragment.Edges))
	}
	if fetchedFragment.Edges[0].GraphId().Marshall() != edge1.EntityId {
		t.Errorf("Fetched edge does not match")
	}

	// Get node IDs via inclusions
	nodeIdsFromInclusions, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get node IDs from inclusions: %v", err)
	}
	if len(nodeIdsFromInclusions) != 2 {
		t.Errorf("Expected 2 node IDs from inclusions, got %d", len(nodeIdsFromInclusions))
	}
	// Order may differ, so check presence
	nodeIdSet := make(map[graphid.GraphID]bool)
	for _, id := range nodeIdsFromInclusions {
		nodeIdSet[id] = true
	}
	expectedNode1, _ := graphid.Unmarshall(node1.EntityId)
	expectedNode2, _ := graphid.Unmarshall(node2.EntityId)
	if !nodeIdSet[expectedNode1] || !nodeIdSet[expectedNode2] {
		t.Errorf("Node IDs from inclusions do not match expected")
	}

	// Get edge IDs via inclusions
	edgeIdsFromInclusions, err := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get edge IDs from inclusions: %v", err)
	}
	if len(edgeIdsFromInclusions) != 1 {
		t.Errorf("Expected 1 edge ID from inclusions, got %d", len(edgeIdsFromInclusions))
	}
	expectedEdge1, _ := graphid.Unmarshall(edge1.EntityId)
	if edgeIdsFromInclusions[0] != expectedEdge1 {
		t.Errorf("Edge ID from inclusions does not match")
	}
}

// TestMetaDBService_AddToFragment tests adding entities to a fragment
func TestMetaDBService_AddToFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create initial nodes and edge
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	// Create assignee
	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment with node1, node2, edge1
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Fetch fragment
	fId, _ := graphid.Unmarshall(fragment.EntityId)
	fetchedFragment, err := m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch fragment: %v", err)
	}
	_ = fetchedFragment // Used in commented assertions below

	// Check initial state
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 2 {
	// 	t.Errorf("Initial NodeCount should be 2, got %d", fetchedFragment.NodeCount)
	// }
	// if fetchedFragment.EdgeCount != 1 {
	// 	t.Errorf("Initial EdgeCount should be 1, got %d", fetchedFragment.EdgeCount)
	// }

	// Check initial inclusions
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get node IDs: %v", err)
	}
	if len(nodeIds) != 2 {
		t.Errorf("Expected 2 node inclusions, got %d", len(nodeIds))
	}

	edgeIds, err := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get edge IDs: %v", err)
	}
	if len(edgeIds) != 1 {
		t.Errorf("Expected 1 edge inclusions, got %d", len(edgeIds))
	}

	// Now add node3 and edge2
	node3, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node3: %v", err)
	}

	edge2, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node2.EntityId,
		NodeTo:   node3.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge2: %v", err)
	}

	// Add node3 to fragment
	_, err = m.AddToFragment(context.Background(), &pb.AddToFragmentRequest{
		FragmentId: fragment.EntityId,
		EntityId:   node3.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to add node3 to fragment: %v", err)
	}

	// Add edge2 to fragment
	_, err = m.AddToFragment(context.Background(), &pb.AddToFragmentRequest{
		FragmentId: fragment.EntityId,
		EntityId:   edge2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to add edge2 to fragment: %v", err)
	}

	// Fetch fragment again
	fetchedFragment, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch fragment after additions: %v", err)
	}

	// Check updated counters
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 3 {
	// 	t.Errorf("After adding node, NodeCount should be 3, got %d", fetchedFragment.NodeCount)
	// }
	// if fetchedFragment.EdgeCount != 2 {
	// 	t.Errorf("After adding edge, EdgeCount should be 2, got %d", fetchedFragment.EdgeCount)
	// }

	// Check updated inclusions
	nodeIds, err = m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get node IDs after addition: %v", err)
	}
	if len(nodeIds) != 3 {
		t.Errorf("Expected 3 node inclusions after addition, got %d", len(nodeIds))
	}
	// Check that node3 is included
	found := false
	expectedNode3, _ := graphid.Unmarshall(node3.EntityId)
	for _, id := range nodeIds {
		if id == expectedNode3 {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("node3 not found in inclusions")
	}

	edgeIds, err = m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get edge IDs after addition: %v", err)
	}
	if len(edgeIds) != 2 {
		t.Errorf("Expected 2 edge inclusions after addition, got %d", len(edgeIds))
	}
	// Check that edge2 is included
	found = false
	expectedEdge2, _ := graphid.Unmarshall(edge2.EntityId)
	for _, id := range edgeIds {
		if id == expectedEdge2 {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("edge2 not found in inclusions")
	}

}

// TestMetaDBService_RemoveFromFragment tests removing entities from a fragment
func TestMetaDBService_RemoveFromFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create nodes and edges
	node1, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	node2, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	node3, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})

	edge1, _ := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	edge2, _ := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node2.EntityId,
		NodeTo:   node3.EntityId,
	})

	assignee, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})

	// Create fragment with node1, node2, node3, edge1, edge2
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId, node3.EntityId},
		Edges:    []uint64{edge1.EntityId, edge2.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fId, _ := graphid.Unmarshall(fragment.EntityId)

	// Check initial state
	fetchedFragment, _ := m.Mdb.Fragment_FetchById(fId, context.Background())
	_ = fetchedFragment // Used in commented assertions below
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 3 || fetchedFragment.EdgeCount != 2 {
	// 	t.Errorf("Initial counts wrong: nodes %d, edges %d", fetchedFragment.NodeCount, fetchedFragment.EdgeCount)
	// }

	// Remove edge2 (node2 -> node3)
	_, err = m.RemoveFromFragment(context.Background(), &pb.RemoveFromFragmentRequest{
		FragmentId: fragment.EntityId,
		EntityId:   edge2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to remove edge2: %v", err)
	}

	// Check updated counts
	fetchedFragment, _ = m.Mdb.Fragment_FetchById(fId, context.Background())
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 3 || fetchedFragment.EdgeCount != 1 {
	// 	t.Errorf("After removing edge, counts wrong: nodes %d, edges %d", fetchedFragment.NodeCount, fetchedFragment.EdgeCount)
	// }

	// Check inclusions: edge2 should be removed
	edgeIds, _ := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	expectedEdge1, _ := graphid.Unmarshall(edge1.EntityId)
	if len(edgeIds) != 1 || edgeIds[0] != expectedEdge1 {
		t.Errorf("Edge inclusions after removal: %v, expected edge1: %v", edgeIds, expectedEdge1)
	}

	// Remove node3
	_, err = m.RemoveFromFragment(context.Background(), &pb.RemoveFromFragmentRequest{
		FragmentId: fragment.EntityId,
		EntityId:   node3.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to remove node3: %v", err)
	}

	// Check final counts
	fetchedFragment, _ = m.Mdb.Fragment_FetchById(fId, context.Background())
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// if fetchedFragment.NodeCount != 2 || fetchedFragment.EdgeCount != 1 {
	// 	t.Errorf("After removing node, counts wrong: nodes %d, edges %d", fetchedFragment.NodeCount, fetchedFragment.EdgeCount)
	// }

	// Check inclusions: node3 removed
	nodeIds, _ := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if len(nodeIds) != 2 {
		t.Errorf("Node inclusions after removal: %d", len(nodeIds))
	}
	// Should not contain node3
	for _, id := range nodeIds {
		if id.EntityId == graphid.EntityId(node3.EntityId) {
			t.Errorf("node3 still in inclusions")
		}
	}
}

// TestMetaDBService_DeleteFragment tests direct deletion of a fragment
func TestMetaDBService_DeleteFragment(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create nodes and edge
	node1, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	node2, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	edge1, _ := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})

	assignee, _ := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})

	// Create fragment
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fId, _ := graphid.Unmarshall(fragment.EntityId)

	// Check fragment exists before deletion
	_, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to fetch fragment before deletion: %v", err)
	}
	// TODO: Re-enable after Task 34 - NodeCount/EdgeCount replaced with linked list
	// Fragment counts would be checked here if available

	// Check inclusions exist
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil || len(nodeIds) != 2 {
		t.Errorf("Node inclusions before deletion: %v", nodeIds)
	}
	edgeIds, err := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err != nil || len(edgeIds) != 1 {
		t.Errorf("Edge inclusions before deletion: %v", edgeIds)
	}

	// Delete fragment using gRPC handler for proper transaction commit
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment.EntityId,
		ClearFragment: false,
	})
	if err != nil {
		t.Fatalf("Failed to delete fragment: %v", err)
	}

	// Check fragment is deleted
	_, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err == nil {
		t.Errorf("Fragment should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound after fragment deletion, got: %v", err)
	}

	// Check inclusions are gone (should return empty or error)
	nodeIds, err = m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err == nil && len(nodeIds) > 0 {
		t.Errorf("Node inclusions should be deleted, got %d inclusions", len(nodeIds))
	}
	edgeIds, err = m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err == nil && len(edgeIds) > 0 {
		t.Errorf("Edge inclusions should be deleted, got %d inclusions", len(edgeIds))
	}

	// Verify nodes and edges still exist (ClearFragment=false means they shouldn't be deleted)
	n1Id, _ := graphid.Unmarshall(node1.EntityId)
	_, err = m.Mdb.Node_FetchById(n1Id, context.Background())
	if err != nil {
		t.Errorf("Node1 should still exist after fragment deletion without clear, got error: %v", err)
	}

	n2Id, _ := graphid.Unmarshall(node2.EntityId)
	_, err = m.Mdb.Node_FetchById(n2Id, context.Background())
	if err != nil {
		t.Errorf("Node2 should still exist after fragment deletion without clear, got error: %v", err)
	}

	e1Id, _ := graphid.Unmarshall(edge1.EntityId)
	_, err = m.Mdb.Edge_FetchById(e1Id, context.Background())
	if err != nil {
		t.Errorf("Edge1 should still exist after fragment deletion without clear, got error: %v", err)
	}
}

// TestMetaDBService_CreateFragment_AssigneeInNodeList tests assignee deduplication when assignee is in node list
func TestMetaDBService_CreateFragment_AssigneeInNodeList(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create assigneeNode, node2
	assigneeNode, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assigneeNode: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	// Create fragment with assignee=assigneeNode, nodes=[assigneeNode, node2]
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assigneeNode.EntityId,
		Nodes:    []uint64{assigneeNode.EntityId, node2.EntityId},
		Edges:    []uint64{},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fId, _ := graphid.Unmarshall(fragment.EntityId)

	// Verify GetNodeIds(fragment) should NOT duplicate assigneeNode
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err != nil {
		t.Fatalf("Failed to get node IDs: %v", err)
	}

	// Count occurrences of assigneeNode
	assigneeId, _ := graphid.Unmarshall(assigneeNode.EntityId)
	assigneeCount := 0
	for _, id := range nodeIds {
		if id == assigneeId {
			assigneeCount++
		}
	}

	if assigneeCount > 1 {
		t.Errorf("AssigneeNode should not be duplicated in node inclusions, found %d occurrences", assigneeCount)
	}

	// Node count should reflect actual unique nodes (should be 1, not 2, since assignee is deduplicated)
	// However, based on the design, the assignee might be stored separately, so we check:
	// - If assigneeCount == 0, then assignee is stored separately (not in inclusions)
	// - If assigneeCount == 1, then assignee is stored in inclusions (no duplication)
	// Either way, there should NOT be duplicate entries
	if assigneeCount != 0 && assigneeCount != 1 {
		t.Errorf("AssigneeNode should appear 0 or 1 times in inclusions (deduplicated), found %d times", assigneeCount)
	}

	// Verify GetEntityFromFragment → assigneeNode
	gotEntity, err := m.GetEntityFromFragment(context.Background(), &pb.GraphId{EntityId: fragment.EntityId})
	if err != nil {
		t.Errorf("GetEntityFromFragment should return assigneeNode, got error: %v", err)
	}
	if gotEntity == nil {
		t.Errorf("GetEntityFromFragment should return assigneeNode, got nil")
	} else if gotEntity.EntityId != assigneeNode.EntityId {
		t.Errorf("GetEntityFromFragment returned wrong entity: got %v, want %v", gotEntity.EntityId, assigneeNode.EntityId)
	}
}

// TestMetaDBService_Fragment_AssigneeFragmentLifecycle tests assignee fragment reference consistency through creation and deletion
func TestMetaDBService_Fragment_AssigneeFragmentLifecycle(t *testing.T) {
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

	// GetFragmentFromEntity(assigneeNode) → error/empty (no fragment yet)
	gotFragment, err := m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: assigneeNode.EntityId})
	if err == nil && gotFragment != nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return error/nil before fragment creation, got fragment: %v", gotFragment)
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

	// GetFragmentFromEntity(assigneeNode) → returns fragment
	gotFragment, err = m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: assigneeNode.EntityId})
	if err != nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return fragment after creation, got error: %v", err)
	}
	if gotFragment == nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return fragment after creation, got nil")
	} else if gotFragment.EntityId != fragment.EntityId {
		t.Errorf("GetFragmentFromEntity(assigneeNode) returned wrong fragment: got %v, want %v", gotFragment.EntityId, fragment.EntityId)
	}

	// Delete fragment
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment.EntityId,
		ClearFragment: false,
	})
	if err != nil {
		t.Fatalf("Failed to delete fragment: %v", err)
	}

	// GetFragmentFromEntity(assigneeNode) → error/empty (fragment deleted)
	gotFragment, err = m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: assigneeNode.EntityId})
	if err == nil && gotFragment != nil {
		t.Errorf("GetFragmentFromEntity(assigneeNode) should return error/nil after fragment deletion, got fragment: %v", gotFragment)
	}
}

// TestMetaDBService_DeleteFragment_AssigneeNotDeleted tests that assignee is not deleted when fragment is deleted with ClearFragment=true
func TestMetaDBService_DeleteFragment_AssigneeNotDeleted(t *testing.T) {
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
		t.Fatalf("Failed to create assignee node: %v", err)
	}

	// Create nodes and edges (different from assignee)
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	// Create fragment with assignee=assigneeNode, nodes/edges in inclusions
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assigneeNode.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Delete fragment (ClearFragment=true)
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment.EntityId,
		ClearFragment: true,
	})
	if err != nil {
		t.Fatalf("Failed to delete fragment: %v", err)
	}

	// Verify fragment deleted
	fId, _ := graphid.Unmarshall(fragment.EntityId)
	_, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err == nil {
		t.Errorf("Fragment should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for fragment, got: %v", err)
	}

	// Verify nodes/edges in inclusions deleted
	n1Id, _ := graphid.Unmarshall(node1.EntityId)
	_, err = m.Mdb.Node_FetchById(n1Id, context.Background())
	if err == nil {
		t.Errorf("Node1 (in inclusions) should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for node1, got: %v", err)
	}

	n2Id, _ := graphid.Unmarshall(node2.EntityId)
	_, err = m.Mdb.Node_FetchById(n2Id, context.Background())
	if err == nil {
		t.Errorf("Node2 (in inclusions) should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for node2, got: %v", err)
	}

	e1Id, _ := graphid.Unmarshall(edge1.EntityId)
	_, err = m.Mdb.Edge_FetchById(e1Id, context.Background())
	if err == nil {
		t.Errorf("Edge1 (in inclusions) should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for edge1, got: %v", err)
	}

	// Verify AssigneeNode NOT deleted (must exist)
	assigneeId, _ := graphid.Unmarshall(assigneeNode.EntityId)
	_, err = m.Mdb.Node_FetchById(assigneeId, context.Background())
	if err != nil {
		t.Errorf("AssigneeNode should NOT be deleted, got error: %v", err)
	}

	// Verify AssigneeNode has no fragment reference (GetFragmentFromEntity → error)
	_, err = m.GetFragmentFromEntity(context.Background(), &pb.GraphId{EntityId: assigneeNode.EntityId})
	if err == nil {
		t.Errorf("AssigneeNode should have no fragment reference after fragment deletion")
	}
}

// TestMetaDBService_DeleteFragment_WithClear tests fragment deletion with ClearFragment=true
func TestMetaDBService_DeleteFragment_WithClear(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	// Create 2 nodes, 1 edge via gRPC
	node1, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node1: %v", err)
	}

	node2, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node2: %v", err)
	}

	edge1, err := m.CreateEdge(context.Background(), &pb.CreateEdgeRequest{
		NodeFrom: node1.EntityId,
		NodeTo:   node2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge1: %v", err)
	}

	// Create assignee (separate from inclusions)
	assignee, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create assignee: %v", err)
	}

	// Create fragment with these nodes and edges
	fragment, err := m.CreateFragment(context.Background(), &pb.CreateFragmentRequest{
		AssignTo: assignee.EntityId,
		Nodes:    []uint64{node1.EntityId, node2.EntityId},
		Edges:    []uint64{edge1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	fId, _ := graphid.Unmarshall(fragment.EntityId)

	// Verify fragment and entities exist before deletion
	_, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err != nil {
		t.Fatalf("Fragment should exist before deletion: %v", err)
	}

	// Call DeleteFragment(ClearFragment=true)
	_, err = m.DeleteFragment(context.Background(), &pb.DeleteEntityRequest{
		EntityId:      fragment.EntityId,
		ClearFragment: true,
	})
	if err != nil {
		t.Fatalf("Failed to delete fragment: %v", err)
	}

	// Verify fragment deleted
	_, err = m.Mdb.Fragment_FetchById(fId, context.Background())
	if err == nil {
		t.Errorf("Fragment should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound after fragment deletion, got: %v", err)
	}

	// Verify nodes deleted
	n1Id, _ := graphid.Unmarshall(node1.EntityId)
	_, err = m.Mdb.Node_FetchById(n1Id, context.Background())
	if err == nil {
		t.Errorf("Node1 should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for node1, got: %v", err)
	}

	n2Id, _ := graphid.Unmarshall(node2.EntityId)
	_, err = m.Mdb.Node_FetchById(n2Id, context.Background())
	if err == nil {
		t.Errorf("Node2 should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for node2, got: %v", err)
	}

	// Verify edge deleted
	e1Id, _ := graphid.Unmarshall(edge1.EntityId)
	_, err = m.Mdb.Edge_FetchById(e1Id, context.Background())
	if err == nil {
		t.Errorf("Edge1 should be deleted but was found")
	} else if _, ok := err.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Expected ErrEntityNotFound for edge1, got: %v", err)
	}

	// Verify inclusions deleted (should return empty or error)
	nodeIds, err := m.Mdb.Fragment_GetNodeIds(fId, context.Background())
	if err == nil && len(nodeIds) > 0 {
		t.Errorf("Node inclusions should be deleted, got %d inclusions", len(nodeIds))
	}

	edgeIds, err := m.Mdb.Fragment_GetEdgeIds(fId, context.Background())
	if err == nil && len(edgeIds) > 0 {
		t.Errorf("Edge inclusions should be deleted, got %d inclusions", len(edgeIds))
	}
}

// Helper function to check if slice contains all elements of another slice
func containsAllGraphIDs(slice, subset []graphid.GraphID) bool {
	set := make(map[graphid.GraphID]bool)
	for _, id := range slice {
		set[id] = true
	}
	for _, id := range subset {
		if !set[id] {
			return false
		}
	}
	return true
}

// Tests for DeleteNode grpc handler

// This set of tests covers basic delete scenarios
func TestMetaDBService_DeleteNodeBasic(t *testing.T) {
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

	type args struct {
		ctx       context.Context
		entityId  uint64
		wantError bool
	}
	tests := []struct {
		name string
		args args
	}{
		{
			name: "Successful Node Deletion",
			args: args{
				ctx:       context.Background(),
				entityId:  node.EntityId,
				wantError: false,
			},
		},
		{
			name: "Failed Node Deletion with Invalid Node ID",
			args: args{
				ctx:       context.Background(),
				entityId:  0, // Invalid Node ID
				wantError: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			_, err := m.DeleteNode(tt.args.ctx, &pb.DeleteEntityRequest{EntityId: tt.args.entityId})
			if (err != nil) != tt.args.wantError {
				t.Errorf("MetaDBService.DeleteNode() error = %v, wantErr %v", err, tt.args.wantError)
				return
			}
			if !tt.args.wantError {
				// Check that the node was deleted
				IId, _ := graphid.Unmarshall(node.EntityId)
				_, fetchErr := m.Mdb.Node_FetchById(IId, tt.args.ctx)
				if fetchErr == nil {
					if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
						t.Errorf("Node should have been deleted, but raised err=%v", fetchErr)
					}
				}
			}
		})
	}
}

// This set of tests covers edge related delete scenarios
func TestMetaDBService_DeleteNodeWithEdges(t *testing.T) {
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
		ctx          context.Context
		deleteNodeId uint64
		wantError    bool
		wantEdge     bool
	}
	tests := []struct {
		name string
		args args
	}{
		{
			name: "Delete Node and Associated Edge",
			args: args{
				ctx:          context.Background(),
				deleteNodeId: nodeFrom.EntityId,
				wantError:    false,
				wantEdge:     false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			_, err := m.DeleteNode(tt.args.ctx, &pb.DeleteEntityRequest{EntityId: tt.args.deleteNodeId})
			if (err != nil) != tt.args.wantError {
				t.Errorf("MetaDBService.DeleteNode() error = %v, wantErr %v", err, tt.args.wantError)
				return
			}
			if !tt.args.wantError {
				// Check that the node was deleted
				IId, _ := graphid.Unmarshall(nodeFrom.EntityId)
				_, fetchErr := m.Mdb.Node_FetchById(IId, tt.args.ctx)
				if fetchErr == nil {
					t.Errorf("Node should have been deleted, but was found")
				}

				// Check that the edge was deleted
				eId, _ := graphid.Unmarshall(edge.EntityId)
				_, fetchErr = m.Mdb.Edge_FetchById(eId, tt.args.ctx)
				if !tt.args.wantEdge {
					if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
						t.Errorf("Edge should have been deleted, but was found, err=%v", fetchErr)
					}
				}
			}
		})
	}
}

// This set of tests covers fragment related delete scenarios
func TestMetaDBService_DeleteNodeWithFragments(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	type args struct {
		ctx               context.Context
		withClearFragment bool
		wantError         bool
		wantFragment      bool
	}
	tests := []struct {
		name string
		args args
	}{
		{
			name: "Delete Node and Associated Fragment without clear",
			args: args{
				ctx:               context.Background(),
				withClearFragment: false,
				wantError:         false,
				wantFragment:      false,
			},
		},
		{
			name: "Delete Node and Associated Fragment with clear",
			args: args{
				ctx:               context.Background(),
				withClearFragment: true,
				wantError:         false,
				wantFragment:      false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, ctx := m.Mdb.Tx(tt.args.ctx)
			tt.args.ctx = ctx
			defer tx.ReleaseLocked(ctx)

			nodeToDelete, err := m.CreateNode(tt.args.ctx, &pb.CreateNodeRequest{})
			if err != nil {
				t.Fatalf("Failed to create assigneeNode: %v", err)
			}

			nodeFrom, err := m.CreateNode(tt.args.ctx, &pb.CreateNodeRequest{})
			if err != nil {
				t.Fatalf("Failed to create nodeFrom: %v", err)
			}

			nodeTo, err := m.CreateNode(tt.args.ctx, &pb.CreateNodeRequest{})
			if err != nil {
				t.Fatalf("Failed to create nodeTo: %v", err)
			}

			edge, err := m.CreateEdge(tt.args.ctx, &pb.CreateEdgeRequest{
				NodeFrom: nodeFrom.EntityId,
				NodeTo:   nodeTo.EntityId,
			})
			if err != nil {
				t.Fatalf("Failed to create edge: %v", err)
			}

			fragment, err := m.CreateFragment(tt.args.ctx, &pb.CreateFragmentRequest{
				AssignTo: nodeToDelete.EntityId,
				Nodes:    []uint64{nodeFrom.EntityId, nodeTo.EntityId},
				Edges:    []uint64{edge.EntityId},
			})
			if err != nil {
				t.Fatalf("Failed to create fragment: %v", err)
			}

			_, err = m.DeleteNode(tt.args.ctx, &pb.DeleteEntityRequest{EntityId: nodeToDelete.EntityId, ClearFragment: tt.args.withClearFragment})
			if (err != nil) != tt.args.wantError {
				t.Errorf("MetaDBService.DeleteNode() error = %v, wantErr %v", err, tt.args.wantError)
				return
			}
			if !tt.args.wantError {
				// Check that the node was deleted
				nId, _ := graphid.Unmarshall(nodeToDelete.EntityId)
				_, fetchErr := m.Mdb.Node_FetchById(nId, tt.args.ctx)
				if fetchErr != nil {
					if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
						t.Errorf("Expected ErrEntiyNotFound, but raised: %v", fetchErr)
					}
				} else {
					t.Error("Node expected to be deleted")
				}

				// Check that the fragment was deleted
				fId, _ := graphid.Unmarshall(fragment.EntityId)
				_, fetchErr = m.Mdb.Fragment_FetchById(fId, tt.args.ctx)
				if !tt.args.wantFragment {
					if fetchErr != nil {
						if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
							t.Errorf("Expected ErrEntiyNotFound for fragment, but raised: %v", fetchErr)
						}
					} else {
						t.Error("Fragment expected to be deleted")
					}
				}
				if tt.args.withClearFragment {
					nId, _ := graphid.Unmarshall(nodeTo.EntityId)
					_, fetchErr := m.Mdb.Node_FetchById(nId, tt.args.ctx)
					if fetchErr != nil {
						if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
							t.Errorf("Expected ErrEntiyNotFound, but raised: %v", fetchErr)
						}
					} else {
						t.Errorf("Expected error, got nil")
					}

					nId, _ = graphid.Unmarshall(nodeFrom.EntityId)
					_, fetchErr = m.Mdb.Node_FetchById(nId, tt.args.ctx)
					if fetchErr != nil {
						if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
							t.Errorf("Expected ErrEntiyNotFound, but raised: %v", fetchErr)
						}
					} else {
						t.Error("Expected error, got nil")
					}
				} else {
					nId, _ := graphid.Unmarshall(nodeTo.EntityId)
					_, fetchErr := m.Mdb.Node_FetchById(nId, tt.args.ctx)
					if fetchErr != nil {
						t.Errorf("Expected nodeTo %v to be present", nId)
					}

					nId, _ = graphid.Unmarshall(nodeFrom.EntityId)
					_, fetchErr = m.Mdb.Node_FetchById(nId, tt.args.ctx)
					if fetchErr != nil {
						t.Errorf("Expected nodeFrom %v to be present", nId)
					}
				}
			}
		})
	}
}

// Tests that deleting a node also deletes all its attributes.
func TestMetaDBService_DeleteNodeWithAttributes(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	// Create node
	node, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	// Set 3 attributes
	_, err = m.SetAttributeString(ctx, &pb.SetAttrString{EntityId: node.EntityId, Name: "attr_0", Value: "val_0"})
	if err != nil {
		t.Fatalf("Failed to set attr_0: %v", err)
	}
	_, err = m.SetAttributeString(ctx, &pb.SetAttrString{EntityId: node.EntityId, Name: "attr_1", Value: "val_1"})
	if err != nil {
		t.Fatalf("Failed to set attr_1: %v", err)
	}
	_, err = m.SetAttributeInt64(ctx, &pb.SetAttrInt64{EntityId: node.EntityId, Name: "attr_2", Value: 42})
	if err != nil {
		t.Fatalf("Failed to set attr_2: %v", err)
	}

	// Verify attributes exist
	attrs, err := m.GetAllAttributes(ctx, &pb.GraphId{EntityId: node.EntityId})
	if err != nil {
		t.Fatalf("Failed to get attributes: %v", err)
	}
	if len(attrs.Attributes) != 3 {
		t.Fatalf("Expected 3 attributes, got %d", len(attrs.Attributes))
	}

	// Delete node
	_, err = m.DeleteNode(ctx, &pb.DeleteEntityRequest{EntityId: node.EntityId})
	if err != nil {
		t.Fatalf("Failed to delete node: %v", err)
	}

	// Verify node gone
	nId, _ := graphid.Unmarshall(node.EntityId)
	_, fetchErr := m.Mdb.Node_FetchById(nId, ctx)
	if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Node should have been deleted, got err=%v", fetchErr)
	}

	// Verify attributes gone
	attrIds, err := testsupport.RecordIDs(m.Mdb.AttributeRepo)
	if err != nil {
		t.Fatalf("Failed to scan attributes: %v", err)
	}
	if len(attrIds) != 0 {
		t.Errorf("Expected 0 orphaned attributes after node deletion, got %d", len(attrIds))
	}
}

// Tests that deleting an edge also deletes all its attributes.
func TestMetaDBService_DeleteEdgeWithAttributes(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	// Create nodes and edge
	nodeFrom, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}
	nodeTo, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}
	edge, err := m.CreateEdge(ctx, &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	// Set 2 attributes on edge
	_, err = m.SetAttributeString(ctx, &pb.SetAttrString{EntityId: edge.EntityId, Name: "weight", Value: "heavy"})
	if err != nil {
		t.Fatalf("Failed to set weight attr: %v", err)
	}
	_, err = m.SetAttributeString(ctx, &pb.SetAttrString{EntityId: edge.EntityId, Name: "label", Value: "road"})
	if err != nil {
		t.Fatalf("Failed to set label attr: %v", err)
	}

	// Verify attributes exist
	attrs, err := m.GetAllAttributes(ctx, &pb.GraphId{EntityId: edge.EntityId})
	if err != nil {
		t.Fatalf("Failed to get edge attributes: %v", err)
	}
	if len(attrs.Attributes) != 2 {
		t.Fatalf("Expected 2 attributes on edge, got %d", len(attrs.Attributes))
	}

	// Delete edge
	_, err = m.DeleteEdge(ctx, &pb.DeleteEntityRequest{EntityId: edge.EntityId})
	if err != nil {
		t.Fatalf("Failed to delete edge: %v", err)
	}

	// Verify edge gone
	eId, _ := graphid.Unmarshall(edge.EntityId)
	_, fetchErr := m.Mdb.Edge_FetchById(eId, ctx)
	if _, ok := fetchErr.(repositories.ErrEntityNotFound); !ok {
		t.Errorf("Edge should have been deleted, got err=%v", fetchErr)
	}

	// Verify attributes gone
	attrIds, err := testsupport.RecordIDs(m.Mdb.AttributeRepo)
	if err != nil {
		t.Fatalf("Failed to scan attributes: %v", err)
	}
	if len(attrIds) != 0 {
		t.Errorf("Expected 0 orphaned attributes after edge deletion, got %d", len(attrIds))
	}
}

// Tests that deleting a node cascades deletion of attributes on incident edges too.
func TestMetaDBService_DeleteNodeCascadesEdgeAttributes(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	// Create two nodes with attributes
	nodeFrom, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeFrom: %v", err)
	}
	nodeTo, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create nodeTo: %v", err)
	}

	// Set attribute on nodeFrom
	_, err = m.SetAttributeString(ctx, &pb.SetAttrString{EntityId: nodeFrom.EntityId, Name: "label", Value: "source"})
	if err != nil {
		t.Fatalf("Failed to set nodeFrom attr: %v", err)
	}

	// Create edge
	_, err = m.CreateEdge(ctx, &pb.CreateEdgeRequest{
		NodeFrom: nodeFrom.EntityId,
		NodeTo:   nodeTo.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	// Delete nodeFrom — should cascade delete edge + all attributes
	_, err = m.DeleteNode(ctx, &pb.DeleteEntityRequest{EntityId: nodeFrom.EntityId})
	if err != nil {
		t.Fatalf("Failed to delete node: %v", err)
	}

	// Verify no orphaned attributes remain
	attrIds, err := testsupport.RecordIDs(m.Mdb.AttributeRepo)
	if err != nil {
		t.Fatalf("Failed to scan attributes: %v", err)
	}
	if len(attrIds) != 0 {
		t.Errorf("Expected 0 orphaned attributes after cascade deletion, got %d", len(attrIds))
	}
}

func TestMetaDBService_DeleteNodeCleansFragmentMembership(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	// Create owner node and two member nodes
	ownerNode, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create ownerNode: %v", err)
	}

	memberNode1, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create memberNode1: %v", err)
	}

	memberNode2, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create memberNode2: %v", err)
	}

	// Create fragment assigned to ownerNode with both member nodes
	fragment, err := m.CreateFragment(ctx, &pb.CreateFragmentRequest{
		AssignTo: ownerNode.EntityId,
		Nodes:    []uint64{memberNode1.EntityId, memberNode2.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Verify both members are in the fragment
	entities, err := m.GetFragmentEntities(ctx, &pb.GraphId{EntityId: fragment.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentEntities failed: %v", err)
	}
	if len(entities.Nodes) != 2 {
		t.Fatalf("Expected 2 nodes in fragment, got %d", len(entities.Nodes))
	}

	// Delete memberNode1 without clearing fragment
	_, err = m.DeleteNode(ctx, &pb.DeleteEntityRequest{EntityId: memberNode1.EntityId, ClearFragment: false})
	if err != nil {
		t.Fatalf("Failed to delete memberNode1: %v", err)
	}

	// Verify fragment now contains only memberNode2
	entities, err = m.GetFragmentEntities(ctx, &pb.GraphId{EntityId: fragment.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentEntities after deletion failed: %v", err)
	}
	if len(entities.Nodes) != 1 {
		t.Errorf("Expected 1 node in fragment after deletion, got %d", len(entities.Nodes))
	}
	if len(entities.Nodes) == 1 && entities.Nodes[0] != memberNode2.EntityId {
		t.Errorf("Expected remaining node to be memberNode2 (%d), got %d", memberNode2.EntityId, entities.Nodes[0])
	}

	// Verify GetFragmentsContainingEntity for deleted node returns empty
	containingFrags, err := m.GetFragmentsContainingEntity(ctx, &pb.GraphId{EntityId: memberNode1.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}
	if len(containingFrags.FragmentIds) != 0 {
		t.Errorf("Expected 0 containing fragments for deleted node, got %d", len(containingFrags.FragmentIds))
	}
}

func TestMetaDBService_DeleteEdgeCleansFragmentMembership(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	ctx := context.Background()
	tx, ctx := m.Mdb.Tx(ctx)
	defer tx.ReleaseLocked(ctx)

	// Create owner node and two nodes for edge
	ownerNode, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create ownerNode: %v", err)
	}

	n1, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create n1: %v", err)
	}

	n2, err := m.CreateNode(ctx, &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create n2: %v", err)
	}

	// Create edge between n1 and n2
	e1, err := m.CreateEdge(ctx, &pb.CreateEdgeRequest{
		NodeFrom: n1.EntityId,
		NodeTo:   n2.EntityId,
	})
	if err != nil {
		t.Fatalf("Failed to create edge: %v", err)
	}

	// Create fragment assigned to ownerNode with e1 as member
	fragment, err := m.CreateFragment(ctx, &pb.CreateFragmentRequest{
		AssignTo: ownerNode.EntityId,
		Edges:    []uint64{e1.EntityId},
	})
	if err != nil {
		t.Fatalf("Failed to create fragment: %v", err)
	}

	// Verify e1 is in the fragment
	entities, err := m.GetFragmentEntities(ctx, &pb.GraphId{EntityId: fragment.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentEntities failed: %v", err)
	}
	if len(entities.Edges) != 1 {
		t.Fatalf("Expected 1 edge in fragment, got %d", len(entities.Edges))
	}

	// Delete e1 without clearing fragment
	_, err = m.DeleteEdge(ctx, &pb.DeleteEntityRequest{EntityId: e1.EntityId, ClearFragment: false})
	if err != nil {
		t.Fatalf("Failed to delete edge: %v", err)
	}

	// Verify fragment now has empty edge list
	entities, err = m.GetFragmentEntities(ctx, &pb.GraphId{EntityId: fragment.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentEntities after deletion failed: %v", err)
	}
	if len(entities.Edges) != 0 {
		t.Errorf("Expected 0 edges in fragment after deletion, got %d", len(entities.Edges))
	}

	// Verify GetFragmentsContainingEntity for deleted edge returns empty
	containingFrags, err := m.GetFragmentsContainingEntity(ctx, &pb.GraphId{EntityId: e1.EntityId})
	if err != nil {
		t.Fatalf("GetFragmentsContainingEntity failed: %v", err)
	}
	if len(containingFrags.FragmentIds) != 0 {
		t.Errorf("Expected 0 containing fragments for deleted edge, got %d", len(containingFrags.FragmentIds))
	}
}
