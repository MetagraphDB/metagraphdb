package main

import (
	"context"
	"errors"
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

func setupLogging(conf *config.Config) (func() error, error) {
	level, err := log.ParseLevel(conf.Logging.Level)
	if err != nil {
		return nil, err
	}
	output := os.Stderr
	if conf.Logging.Path != "-" {
		output, err = os.OpenFile(conf.Logging.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
	}
	logger := log.StandardLogger()
	previous, format, oldLevel := logger.Out, logger.Formatter, logger.GetLevel()
	log.SetLevel(level)
	log.SetFormatter(&log.TextFormatter{TimestampFormat: time.RFC3339, FullTimestamp: true})
	log.SetOutput(output)
	return func() error {
		log.SetOutput(previous)
		log.SetFormatter(format)
		log.SetLevel(oldLevel)
		if output != os.Stderr {
			return output.Close()
		}
		return nil
	}, nil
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

	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (result error) {
	conf, err := config.LoadConfig(*configFilePath)
	if err != nil {
		return err
	}

	closeLog, err := setupLogging(conf)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, closeLog()) }()

	log.Infof("CONFIG FILE PATH: %v", *configFilePath)

	logConfig()

	requestLimit := conf.Query.Effective().GRPCRequestMaxBytes
	opts := []grpc.ServerOption{grpc.UnaryInterceptor(reqMiddleware), grpc.MaxRecvMsgSize(requestLimit), grpc.StatsHandler(queryTransportStats{requestLimit: requestLimit})}
	if cfg := conf.Security; cfg.UseTLS() {
		creds, err := credentials.NewServerTLSFromFile(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return err
		}
		opts = append(opts, grpc.Creds(creds))
	}

	endpoint, err := replication.Prepare(conf.Replication)
	if err != nil {
		return err
	}
	mdb, err := db.NewMetagraphDB(conf)
	if err != nil {
		return err
	}

	defer func() {
		err := mdb.Close()
		if err != nil {
			log.WithError(err).Error("Failed to close Pebble")
		}
		result = errors.Join(result, err)
		log.Info("Server stopped")
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	metaDbService, err := metadb.NewService(ctx, mdb)
	if err != nil {
		return err
	}

	stopReplication, err := endpoint.Start(mdb.Replication())
	if err != nil {
		return err
	}
	defer stopReplication()
	stopStatus, err := replication.ServeStatus(conf.Replication.StatusSocket, mdb.Replication())
	if err != nil {
		return err
	}
	defer stopStatus()

	s := grpc.NewServer(opts...)
	pb.RegisterMetagraphDBServer(s, metaDbService)

	lis, err := net.Listen("tcp", net.JoinHostPort(conf.System.Host, fmt.Sprint(conf.System.Port)))
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	defer lis.Close()
	if conf.Security != nil && !conf.Security.UseTLS() {
		log.Warnf("gRPC TLS disabled on %s: passwords, tokens and data travel in plaintext", lis.Addr())
	}
	log.Infof("Server listening at %v", lis.Addr())

	shutdown, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- serve(s, lis, *cpuprofile) }()
	select {
	case err := <-done:
		s.Stop()
		return err
	case <-shutdown.Done():
		stop()
		log.Info("Shutting down server gracefully...")
		drain(s, 10*time.Second)
		err := <-done
		if errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		return err
	}
}

// A forced transport close cancels outstanding RPCs. Wait for the handlers
// before closing the replication endpoint and the underlying database.
func drain(s interface {
	GracefulStop()
	Stop()
}, grace time.Duration) {
	done := make(chan struct{})
	go func() { s.GracefulStop(); close(done) }()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		log.Warn("Grace period expired, canceling active RPCs")
		s.Stop()
		<-done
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
