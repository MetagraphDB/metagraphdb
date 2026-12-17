package testsupport

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	db "metagraph-db/lib/db/dataaccess/database"
)

type storageRequestKey struct{}

func (m *CommandFixture) requestDB(ctx context.Context) *db.MetagraphDb {
	if request, ok := ctx.Value(storageRequestKey{}).(*db.MetagraphDb); ok {
		return request
	}
	return m.Mdb
}

func (m *CommandFixture) StorageRequest(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {

	var response any
	err := m.Mdb.WithStorageRequest(ctx, !isReadRequest(info.FullMethod), func(request *db.MetagraphDb) error {
		var err error
		response, err = handler(context.WithValue(ctx, storageRequestKey{}, request), req)
		return err
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, err
	}
	return response, nil
}

func isReadRequest(method string) bool {
	switch method {
	case "/MetagraphDB/GetEntity",
		"/MetagraphDB/GetEntitiesBatch",
		"/MetagraphDB/GetEdgesFrom",
		"/MetagraphDB/GetEdgesTo",
		"/MetagraphDB/IsEdgeFrom",
		"/MetagraphDB/IsEdgeTo",
		"/MetagraphDB/Traverse",
		"/MetagraphDB/GetEntityFromFragment",
		"/MetagraphDB/GetFragmentFromEntity",
		"/MetagraphDB/GetFragmentEntities",
		"/MetagraphDB/GetFragmentsContainingEntity",
		"/MetagraphDB/GetAllAttributes",
		"/MetagraphDB/GetAttributeByName":
		return true
	default:
		return false
	}
}
