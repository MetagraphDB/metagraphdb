package testsupport

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/repositories"
)

func (m *CommandFixture) CreateNode(ctx context.Context, r *pb.CreateNodeRequest) (*pb.GraphId, error) {
	cmd := &commands.CreateNode{}
	err := cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		if notFoundErr, ok := err.(repositories.ErrEntityNotFound); ok {
			return nil, status.Error(codes.NotFound, notFoundErr.Error())
		}
		return nil, err
	}

	return &pb.GraphId{
		EntityId: cmd.Result.Id.Marshall(),
	}, nil
}

func (m *CommandFixture) CreateEdge(ctx context.Context, r *pb.CreateEdgeRequest) (*pb.GraphId, error) {
	nfGid, err := graphid.Unmarshall(r.GetNodeFrom())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	ntGid, err := graphid.Unmarshall(r.GetNodeTo())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	cmd := &commands.CreateEdge{
		NodeFromId: nfGid,
		NodeToId:   ntGid,
	}
	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		if notFoundErr, ok := err.(repositories.ErrEntityNotFound); ok {
			return nil, status.Error(codes.NotFound, notFoundErr.Error())
		}
		return nil, err
	}

	return &pb.GraphId{EntityId: cmd.Result.Id.Marshall()}, nil
}

func (m *CommandFixture) CreateFragment(ctx context.Context, r *pb.CreateFragmentRequest) (*pb.GraphId, error) {
	assignTo, err := graphid.Unmarshall(r.AssignTo)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	nodeIds := make([]graphid.GraphID, 0)
	for _, nId := range r.Nodes {
		nodeId, err := graphid.Unmarshall(nId)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		nodeIds = append(nodeIds, nodeId)
	}

	edgeIds := make([]graphid.GraphID, 0)
	for _, eId := range r.Edges {
		edgeId, err := graphid.Unmarshall(eId)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		edgeIds = append(edgeIds, edgeId)
	}

	cmd := &commands.CreateFragment{
		AssignToEntityId: assignTo,
		NodeIds:          nodeIds,
		EdgeIds:          edgeIds,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		if notFoundErr, ok := err.(repositories.ErrEntityNotFound); ok {
			return nil, status.Error(codes.NotFound, notFoundErr.Error())
		}
		return nil, err
	}

	return &pb.GraphId{EntityId: cmd.Result.Id.Marshall()}, nil
}

func (m *CommandFixture) AddToFragment(ctx context.Context, r *pb.AddToFragmentRequest) (*pb.Ok, error) {
	entityId, err := graphid.Unmarshall(r.EntityId)
	if err != nil {
		return nil, err
	}

	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, errors.New("either node or edge required")
	}

	fragmentId, err := graphid.Unmarshall(r.FragmentId)
	if err != nil {
		return nil, err
	}

	cmd := &commands.AddToFragment{
		EntityId:   entityId,
		FragmentId: fragmentId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.Ok{Ok: true}, nil
}

func (m *CommandFixture) RemoveFromFragment(ctx context.Context, r *pb.RemoveFromFragmentRequest) (*pb.Ok, error) {
	entityId, err := graphid.Unmarshall(r.EntityId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, errors.New("either node or edge required")
	}

	fragmentId, err := graphid.Unmarshall(r.FragmentId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	cmd := &commands.RemoveFromFragment{
		EntityId:   entityId,
		FragmentId: fragmentId,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.Ok{Ok: true}, nil
}

func (m *CommandFixture) DeleteNode(ctx context.Context, r *pb.DeleteEntityRequest) (*pb.Ok, error) {
	nodeId, err := parseDeleteID(r.GetEntityId(), graphid.ENTITY_TYPE_NODE)
	if err != nil {
		return nil, err
	}

	cmd := &commands.DeleteNode{
		DeleteNodeId:      nodeId,
		WithClearFragment: r.ClearFragment,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}

func (m *CommandFixture) DeleteEdge(ctx context.Context, r *pb.DeleteEntityRequest) (*pb.Ok, error) {
	edgeId, err := parseDeleteID(r.GetEntityId(), graphid.ENTITY_TYPE_EDGE)
	if err != nil {
		return nil, err
	}

	cmd := &commands.DeleteEdge{
		DeleteEdgeId:      edgeId,
		WithClearFragment: r.ClearFragment,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}

func (m *CommandFixture) DeleteFragment(ctx context.Context, r *pb.DeleteEntityRequest) (*pb.Ok, error) {
	fragmentId, err := parseDeleteID(r.GetEntityId(), graphid.ENTITY_TYPE_FRAGMENT)
	if err != nil {
		return nil, err
	}

	cmd := &commands.DeleteFragment{
		DeleteFragmentId:  fragmentId,
		WithClearFragment: r.ClearFragment,
	}

	err = cmd.Execute(m.requestDB(ctx), ctx)
	if errors.Is(err, database.ErrFragmentOwnerInCascade) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil {
		if notFoundErr, ok := err.(repositories.ErrEntityNotFound); ok {
			return nil, status.Error(codes.NotFound, notFoundErr.Error())
		}
		return nil, err
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}

func parseDeleteID(rawID uint64, expectedType graphid.EntityType) (graphid.GraphID, error) {
	id, err := graphid.Unmarshall(rawID)
	if err != nil {
		return graphid.GraphID{}, status.Error(codes.InvalidArgument, err.Error())
	}
	if id.EntityType != expectedType {
		return graphid.GraphID{}, status.Error(codes.InvalidArgument, "invalid entity type for deletion")
	}
	return id, nil
}
