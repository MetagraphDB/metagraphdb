package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	// "path/filepath"
	"runtime/pprof"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"

	"metagraph-db/lib/config"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb"
	pb "metagraph-db/service/metadb/pb"
	"metagraph-db/service/replication"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
)

var help = flag.Bool("help", false, "write help")

var cpuprofile = flag.String("cpuprofile", "", "write cpu profile to file")

var configFilePath = flag.String("config", "", "config file path")

// var memprofile = flag.String("memprofile", "", "write mem profile to file")

// func memProfile() {
// 	if *memprofile != "" {
// 		memf, err := os.Create(*memprofile)
// 		if err != nil {
// 			log.Fatal(err)
// 		}
// 		pprof.WriteHeapProfile(memf)
// 		defer memf.Close()
// 	}

// }

func setupLogging(conf *config.Config) {
	level, err := log.ParseLevel(conf.Logging.Level)
	if err != nil {
		panic(err)
	}
	log.SetLevel(level)

	log.SetFormatter(&log.TextFormatter{TimestampFormat: time.RFC3339, FullTimestamp: true})
	logFile := conf.Logging.Path

	if logFile != "-" {
		logF, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0666)
		if err != nil {
			panic(err)
		}
		log.SetOutput(logF)
		defer logF.Close()
	} else {
		log.SetOutput(os.Stderr)
	}
}

func logConfig() {
	configs := viper.AllSettings()
	for key, value := range configs {
		if key == "security" {
			continue
		}
		switch value := value.(type) {
		case map[string]any:
			for k, v := range value {
				log.Infof("CONFIG %v.%v=%v", key, k, v)
			}
		default:
			log.Infof("CONFIG %v=%v", key, value)
		}
	}
}

func reqMiddleware(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	log.Infof("%s", info.FullMethod)

	resp, err := handler(ctx, req)
	if err != nil && info.FullMethod != pb.MetagraphDB_Query_FullMethodName {
		log.Warnf("method %s failed: %s", info.FullMethod, err)
	}
	return resp, err
}

func main() {
	flag.Parse()
	if *help {
		flag.PrintDefaults()
		return
	}

	conf, err := config.LoadConfig(*configFilePath)
	if err != nil {
		panic(err)
	}

	setupLogging(conf)

	log.Infof("CONFIG FILE PATH: %v", *configFilePath)

	logConfig()

	requestLimit := conf.Query.Effective().GRPCRequestMaxBytes
	opts := []grpc.ServerOption{grpc.UnaryInterceptor(reqMiddleware), grpc.MaxRecvMsgSize(requestLimit), grpc.StatsHandler(queryTransportStats{requestLimit: requestLimit})}
	if cfg := conf.Security; cfg.UseTLS() {
		creds, err := credentials.NewServerTLSFromFile(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			panic(err)
		}
		opts = append(opts, grpc.Creds(creds))
	}

	endpoint, err := replication.Prepare(conf.Replication)
	if err != nil {
		panic(err)
	}
	mdb, err := db.NewMetagraphDB(conf)
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	metaDbService, err := metadb.NewService(ctx, mdb)
	if err != nil {
		panic(err)
	}

	defer func() {
		if err := mdb.Close(); err != nil {
			log.WithError(err).Error("Failed to close Pebble")
		}
	}()

	stopReplication, err := endpoint.Start(mdb.Replication())
	if err != nil {
		panic(err)
	}
	defer stopReplication()

	s := grpc.NewServer(opts...)
	pb.RegisterMetagraphDBServer(s, metaDbService)

	lis, err := net.Listen("tcp", net.JoinHostPort(conf.System.Host, fmt.Sprint(conf.System.Port)))
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	if conf.Security != nil && !conf.Security.UseTLS() {
		log.Warnf("gRPC TLS disabled on %s: passwords, tokens and data travel in plaintext", lis.Addr())
	}
	log.Infof("Server listening at %v", lis.Addr())

	// Create a channel to listen for server shutdown notifications
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		<-shutdown
		log.Info("Shutting down server gracefully...")

		// Create a context with a timeout for the server to finish closing
		_, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		s.GracefulStop()
	}()

	if err := serve(s, lis, *cpuprofile); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

func serve(server *grpc.Server, listener net.Listener, profilePath string) error {
	if profilePath == "" {
		return server.Serve(listener)
	}
	profile, err := os.Create(profilePath)
	if err != nil {
		return fmt.Errorf("create CPU profile: %w", err)
	}
	defer profile.Close()
	if err := pprof.StartCPUProfile(profile); err != nil {
		return fmt.Errorf("start CPU profile: %w", err)
	}
	defer pprof.StopCPUProfile()
	return server.Serve(listener)
}

const grpcRequestMaxBytes = config.DefaultGRPCRequestBytes

type queryTransportStats struct {
	requestLimit int
}
type queryTransportKey struct{}
type queryTransportState struct{ decoded bool }

func (queryTransportStats) TagRPC(ctx context.Context, info *stats.RPCTagInfo) context.Context {
	if info.FullMethodName == pb.MetagraphDB_Query_FullMethodName {
		return context.WithValue(ctx, queryTransportKey{}, &queryTransportState{})
	}
	return ctx
}

func (s queryTransportStats) HandleRPC(ctx context.Context, event stats.RPCStats) {
	state, _ := ctx.Value(queryTransportKey{}).(*queryTransportState)
	if state == nil {
		return
	}
	switch event := event.(type) {
	case *stats.InPayload:
		state.decoded = true
	case *stats.End:
		if !state.decoded && status.Code(event.Error) == codes.ResourceExhausted {
			limit := s.requestLimit
			if limit == 0 {
				limit = grpcRequestMaxBytes
			}
			log.WithError(event.Error).WithFields(log.Fields{
				"reason": "request_transport_bytes", "stage": "grpc_receive", "limit": limit,
			}).Error("Query failed")
		}
	}
}

func (queryTransportStats) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context {
	return ctx
}
func (queryTransportStats) HandleConn(context.Context, stats.ConnStats) {}
