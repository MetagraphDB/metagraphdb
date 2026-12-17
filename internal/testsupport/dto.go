package testsupport

import (
	"metagraph-db/internal/testsupport/pb"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func getAttributeModel(attr *entities.Attribute) (*pb.Attribute, error) {
	val, err := attr.TryGetValue()
	if err != nil {
		return nil, err
	}

	switch attr.AttrType {
	case entities.AttributeTypeString:
		return &pb.Attribute{
			Attribute: &pb.Attribute_StringAttribute{
				StringAttribute: &pb.StringAttribute{
					EntityId: attr.GetEntityId().Marshall(),
					Name:     attr.Name,
					Value:    val.(string),
					Type:     pb.AttributeType_STRING,
				},
			},
		}, nil
	case entities.AttributeTypeInt:
		return &pb.Attribute{
			Attribute: &pb.Attribute_Int64Attribute{
				Int64Attribute: &pb.Int64Attribute{
					EntityId: attr.GetEntityId().Marshall(),
					Name:     attr.Name,
					Value:    val.(int64),
					Type:     pb.AttributeType_INT,
				},
			},
		}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, "invalid attribute type")
	}

}

func getEntityModel(ent entities.MetaEntity, attrs []*entities.Attribute) (*pb.Entity, error) {
	switch ent.GraphId().EntityType {
	case graphid.ENTITY_TYPE_NODE:
		return getNodeModel(ent, attrs)
	case graphid.ENTITY_TYPE_EDGE:
		return getEdgeModel(ent, attrs)
	default:
		return nil, status.Error(codes.InvalidArgument, "entity type invalid")
	}
}

func getNodeModel(ent entities.MetaEntity, attrs []*entities.Attribute) (*pb.Entity, error) {
	node, ok := ent.(*entities.Node)
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "entity is uncastable to node")
	}

	attrModels := make([]*pb.Attribute, 0, len(attrs))
	for _, attr := range attrs {
		attrDto, err := getAttributeModel(attr)
		if err != nil {
			return nil, err
		}
		attrModels = append(attrModels, attrDto)
	}

	model := &pb.Node{
		EntityId:         node.Id.Marshall(),
		AssignedFragment: node.GetAssignedFragmentId().Marshall(),
		Attributes:       attrModels,
	}
	return &pb.Entity{
		EntityType: pb.EntityType_NODE,
		Entity:     &pb.Entity_Node{Node: model},
	}, nil
}

func getEdgeModel(ent entities.MetaEntity, attrs []*entities.Attribute) (*pb.Entity, error) {
	edge, ok := ent.(*entities.Edge)
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "entity is uncastable to edge")
	}

	attrModels := make([]*pb.Attribute, 0, len(attrs))
	for _, attr := range attrs {
		attrDto, err := getAttributeModel(attr)
		if err != nil {
			return nil, err
		}
		attrModels = append(attrModels, attrDto)
	}

	model := &pb.Edge{
		EntityId:         edge.Id.Marshall(),
		NodeFrom:         edge.From.Id.Marshall(),
		NodeTo:           edge.To.Id.Marshall(),
		AssignedFragment: edge.GetAssignedFragmentId().Marshall(),
		Attributes:       attrModels,
	}
	return &pb.Entity{
		EntityType: pb.EntityType_EDGE,
		Entity:     &pb.Entity_Egde{Egde: model},
	}, nil
}
