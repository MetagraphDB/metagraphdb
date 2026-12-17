package main

import (
	"context"
	"net"
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"metagraph-db/service/metadb/pb"
)

func TestQueryTransportLogsOversizedRequest(t *testing.T) {
	hooks := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(hooks) })
	hook := logtest.NewGlobal()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.MaxRecvMsgSize(grpcRequestMaxBytes), grpc.StatsHandler(queryTransportStats{}))
	pb.RegisterMetagraphDBServer(server, &pb.UnimplementedMetagraphDBServer{})
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_, err = pb.NewMetagraphDBClient(conn).Query(context.Background(), &pb.QueryRequest{Text: strings.Repeat("x", grpcRequestMaxBytes)})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected transport size rejection, got %v", err)
	}
	server.GracefulStop()
	entry := hook.LastEntry()
	if entry == nil || entry.Data["reason"] != "request_transport_bytes" || entry.Data["limit"] != grpcRequestMaxBytes {
		t.Fatalf("expected the request limit in the log, got %v", entry)
	}
}
