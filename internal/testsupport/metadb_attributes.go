package testsupport

import (
	"context"
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// SetAttributeString sets a string attribute to a given entity in the database.
func (s *CommandFixture) SetAttributeString(ctx context.Context, req *pb.SetAttrString) (*pb.Attribute, error) {
	entityId, err := graphid.Unmarshall(req.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "invalid entity type")
	}

	cmd := &commands.SetAttribute{
		ToEntityId:    entityId,
		AttrName:      req.Name,
		AttributeType: entities.AttributeTypeString,
		Value:         req.Value,
	}

	if err := cmd.Execute(s.requestDB(ctx), ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to set attribute: %v", err)
	}

	return getAttributeModel(cmd.Result)
}

func (s *CommandFixture) SetAttributeInt64(ctx context.Context, req *pb.SetAttrInt64) (*pb.Attribute, error) {
	entityId, err := graphid.Unmarshall(req.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "invalid entity type")
	}

	cmd := &commands.SetAttribute{
		ToEntityId:    entityId,
		AttrName:      req.Name,
		AttributeType: entities.AttributeTypeInt,
		Value:         req.Value,
	}

	if err := cmd.Execute(s.requestDB(ctx), ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to set attribute: %v", err)
	}

	return getAttributeModel(cmd.Result)
}

func (s *CommandFixture) GetAllAttributes(ctx context.Context, req *pb.GraphId) (*pb.GetEntityAttributesResponse, error) {
	entityId, err := graphid.Unmarshall(req.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "invalid entity type")
	}

	cmd := &commands.GetAllAttributes{
		EntityId: entityId,
	}

	err = cmd.Execute(s.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}

	models := make([]*pb.Attribute, 0, len(cmd.Result))

	for _, attr := range cmd.Result {
		model, err := getAttributeModel(attr)
		if err != nil {
			return nil, err
		}
		models = append(models, model)
	}

	return &pb.GetEntityAttributesResponse{Attributes: models}, nil
}

func (s *CommandFixture) GetAttributeByName(ctx context.Context, req *pb.GetAttributeByNameRequest) (*pb.Attribute, error) {
	entityId, err := graphid.Unmarshall(req.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "invalid entity type")
	}
	cmd := &commands.GetAttributeByName{
		EntityId: entityId,
		AttrName: req.GetName(),
	}
	err = cmd.Execute(s.requestDB(ctx), ctx)
	if err != nil {
		return nil, err
	}
	if cmd.Result == nil {
		return nil, status.Error(codes.NotFound, "attribute not found")
	}
	return getAttributeModel(cmd.Result)
}

func (s *CommandFixture) DeleteAttribute(ctx context.Context, req *pb.DeleteAttributeRequest) (*pb.Ok, error) {
	entityId, err := graphid.Unmarshall(req.GetEntityId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if entityId.EntityType != graphid.ENTITY_TYPE_NODE && entityId.EntityType != graphid.ENTITY_TYPE_EDGE {
		return nil, status.Error(codes.InvalidArgument, "invalid entity type")
	}

	cmd := &commands.DeleteAttribute{
		DeleteAttributeName: req.GetName(),
		EntityId:            entityId,
	}

	if err := cmd.Execute(s.requestDB(ctx), ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete attribute: %v", err)
	}

	return &pb.Ok{Ok: cmd.Result}, nil
}
