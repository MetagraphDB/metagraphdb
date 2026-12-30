package metadb

import (
	"context"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/service/metadb/pb"
)

func (m *MetaDBService) Metadata(ctx context.Context, _ *pb.NoOp) (*pb.MetadataResponse, error) {
	if m.protected() {
		if m.access == nil {
			return nil, status.Error(codes.Unavailable, "security not initialized")
		}
		if err := m.access.mu.LockContext(ctx); err != nil {
			return nil, status.FromContextError(err).Err()
		}
		defer m.access.mu.Unlock()
		if _, err := m.authorize(ctx); err != nil {
			return nil, err
		}
	}
	if r := m.Mdb.Replication(); r != nil {
		p, ready := r.Status()
		_ = grpc.SetTrailer(ctx, metadata.Pairs("metagraph-role", r.Role(), "metagraph-position", p.Token(), "metagraph-ready", strconv.FormatBool(ready), "metagraph-epoch", strconv.FormatUint(p.Epoch, 10)))
	}
	limits := m.queryLimits()
	return &pb.MetadataResponse{
		ApiVersion:           2,
		QueryLanguageVersion: "0.13",
		MaxQueryTextBytes:    uint32(limits.TextMaxBytes),
		MaxQueryResultBytes:  uint32(m.queryResultLimit()),
		QueryTimeoutMs:       uint32(limits.TimeoutMS),
		MaxWriteRows:         uint32(limits.WriteMaxRows),
		MaxReadIds:           uint32(limits.ReadMaxIDs),
	}, nil
}

func (m *MetaDBService) queryResultLimit() int {
	if m.Mdb == nil {
		return queryexec.MAX_RESULT_BYTES
	}
	return m.Mdb.Config.System.QueryResultBytes()
}

func (m *MetaDBService) queryLimits() config.QueryLimits {
	if m.Mdb == nil || m.Mdb.Config == nil {
		return config.QueryLimits{}.Effective()
	}
	return m.Mdb.Config.Query.Effective()
}
