package testsupport

import (
	"context"
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/utils"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (m *CommandFixture) GetEntity(ctx context.Context, r *pb.GraphId) (*pb.Entity, error) {
	entityId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.Undefined() {
		return nil, status.Error(codes.InvalidArgument, "entityId is 0")
	}

	cmd := &commands.GetEntity{EntityId: entityId}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	model, err := getEntityModel(cmd.Result.Entity, cmd.Result.Attributes)
	if err != nil {
		return nil, err
	}

	return model, nil
}

func (m *CommandFixture) GetEntitiesBatch(ctx context.Context, r *pb.GetEntitiesBatchRequest) (*pb.GetEntitiesBatchResponse, error) {
	entityIds := make([]graphid.GraphID, 0, len(r.GetEntityIds()))
	for _, rawId := range r.GetEntityIds() {
		entityId, err := graphid.Unmarshall(rawId)
		if err != nil {
			continue
		}
		if entityId.Undefined() {
			continue
		}
		entityIds = append(entityIds, entityId)
	}

	if len(entityIds) == 0 {
		return &pb.GetEntitiesBatchResponse{}, nil
	}

	cmd := &commands.GetEntitiesBatch{EntityIds: entityIds, OmitAttributes: r.GetOmitAttributes()}
	err := cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	entities := make([]*pb.Entity, 0, len(cmd.Result))
	for _, result := range cmd.Result {
		model, err := getEntityModel(result.Entity, result.Attributes)
		if err != nil {
			continue
		}
		entities = append(entities, model)
	}

	return &pb.GetEntitiesBatchResponse{Entities: entities}, nil
}

func (m *CommandFixture) GetEdgesFrom(ctx context.Context, r *pb.GraphId) (*pb.GraphIdArray, error) {
	nodeId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if nodeId.Undefined() {
		return nil, status.Error(codes.InvalidArgument, "nodeId is 0")
	}

	cmd := &commands.GetEdgesFrom{
		FromNodeId: nodeId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	edgesArray := make([]uint64, 0, len(cmd.Result))

	for _, e := range cmd.Result {
		edgesArray = append(edgesArray, e.GraphId().Marshall())

	}
	utils.SortUint64InPlace(&edgesArray)
	return &pb.GraphIdArray{EntityIds: edgesArray}, nil
}

func (m *CommandFixture) GetEdgesTo(ctx context.Context, r *pb.GraphId) (*pb.GraphIdArray, error) {
	nodeId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if nodeId.Undefined() {
		return nil, status.Error(codes.InvalidArgument, "nodeId is 0")
	}

	cmd := &commands.GetEdgesTo{
		ToNodeId: nodeId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	edgesArray := make([]uint64, 0, len(cmd.Result))

	for _, e := range cmd.Result {
		edgesArray = append(edgesArray, e.GraphId().Marshall())

	}
	utils.SortUint64InPlace(&edgesArray)
	return &pb.GraphIdArray{EntityIds: edgesArray}, nil
}

func (m *CommandFixture) GetFragmentFromEntity(ctx context.Context, r *pb.GraphId) (*pb.GraphId, error) {
	entityId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, err
	}
	cmd := &commands.GetFragmentFromEntity{
		AssignedToId: entityId,
	}
	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	if cmd.Result == nil {
		return nil, status.Error(codes.NotFound, "entity has no assigned fragment")
	}

	return &pb.GraphId{EntityId: cmd.Result.Id.Marshall()}, nil
}

func (m *CommandFixture) GetEntityFromFragment(ctx context.Context, r *pb.GraphId) (*pb.GraphId, error) {
	fragmentId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, err
	}

	cmd := &commands.GetAssignedEntity{
		FragmentId: fragmentId,
	}
	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.GraphId{EntityId: cmd.Result.GraphId().Marshall()}, nil
}

func (m *CommandFixture) GetFragmentEntities(ctx context.Context, r *pb.GraphId) (*pb.GetFragmentEntitiesResponse, error) {
	fragmentId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, err
	}

	cmd := &commands.GetEntititesFromFragment{
		FragmentId: fragmentId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	nodeIds := make([]uint64, 0, len(cmd.Result[graphid.ENTITY_TYPE_NODE]))
	edgeIds := make([]uint64, 0, len(cmd.Result[graphid.ENTITY_TYPE_EDGE]))

	for _, nId := range cmd.Result[graphid.ENTITY_TYPE_NODE] {
		nodeIds = append(nodeIds, nId.Marshall())
	}

	for _, eId := range cmd.Result[graphid.ENTITY_TYPE_EDGE] {
		edgeIds = append(edgeIds, eId.Marshall())
	}

	return &pb.GetFragmentEntitiesResponse{
		Nodes: nodeIds,
		Edges: edgeIds,
	}, nil
}

func (m *CommandFixture) IsEdgeFrom(ctx context.Context, r *pb.IsEdgeFromRequest) (*pb.Ok, error) {
	nodeId, err := graphid.Unmarshall(r.GetNodeId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	edgeId, err := graphid.Unmarshall(r.GetEdgeId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if nodeId.EntityType != graphid.ENTITY_TYPE_NODE {
		return nil, status.Error(codes.InvalidArgument, "Node required in request")
	}

	if edgeId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "Edge required in request")
	}

	cmd := &commands.IsEdgeFrom{
		FromNodeId: nodeId,
		EdgeId:     edgeId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}

func (m *CommandFixture) IsEdgeTo(ctx context.Context, r *pb.IsEdgeToRequest) (*pb.Ok, error) {
	nodeId, err := graphid.Unmarshall(r.GetNodeId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	edgeId, err := graphid.Unmarshall(r.GetEdgeId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if nodeId.EntityType != graphid.ENTITY_TYPE_NODE {
		return nil, status.Error(codes.InvalidArgument, "Node required in request")
	}

	if edgeId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "Edge required in request")
	}

	cmd := &commands.IsEdgeTo{
		ToNodeId: nodeId,
		EdgeId:   edgeId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}

func (m *CommandFixture) Traverse(ctx context.Context, r *pb.TraverseRequest) (*pb.GraphId, error) {
	nodeFromId, err := graphid.Unmarshall(r.GetNodeFrom())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	edgeId, err := graphid.Unmarshall(r.GetEdgeId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if nodeFromId.EntityType != graphid.ENTITY_TYPE_NODE {
		return nil, status.Error(codes.InvalidArgument, "Node required in request")
	}

	if edgeId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "Edge required in request")
	}

	cmd := &commands.Traverse{
		FromNodeId: nodeFromId,
		EdgeId:     edgeId,
		Oriented:   r.GetOriented(),
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.GraphId{EntityId: cmd.Result.Marshall()}, nil
}

func (m *CommandFixture) GetFragmentsContainingEntity(ctx context.Context, r *pb.GraphId) (*pb.GetFragmentsContainingEntityResponse, error) {
	entityId, err := graphid.Unmarshall(r.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	cmd := &commands.GetFragmentsContainingEntity{
		EntityId: entityId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	// Convert []graphid.GraphID to []uint64
	fragmentIds := make([]uint64, len(cmd.Result))
	for i, fragId := range cmd.Result {
		fragmentIds[i] = fragId.Marshall()
	}

	return &pb.GetFragmentsContainingEntityResponse{
		FragmentIds: fragmentIds,
	}, nil
}
