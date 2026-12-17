package replication

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"time"

	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"metagraph-db/lib/config"
	"metagraph-db/lib/storage"
	"metagraph-db/service/replication/pb"
)

type Endpoint struct {
	cfg   config.ReplicationConfig
	creds credentials.TransportCredentials
}

// Prepare validates TLS material before the first startup or promotion can
// change the persistent role and directory marker.
func Prepare(c config.ReplicationConfig) (*Endpoint, error) {
	if c.Role == "" {
		return &Endpoint{}, nil
	}
	cert, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(c.CAFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid replication CA")
	}
	tc := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	if c.Role == config.Master {
		tc.ClientAuth = tls.RequireAndVerifyClientCert
		tc.ClientCAs = pool
	} else {
		tc.RootCAs = pool
	}
	return &Endpoint{cfg: c, creds: credentials.NewTLS(tc)}, nil
}

// Start must be stopped before closing Pebble. A disconnected slave continues
// to serve its last complete snapshot while retrying from the durable cursor.
func (e *Endpoint) Start(r *storage.Replication) (func(), error) {
	c, creds := e.cfg, e.creds
	if r == nil && c.Role == "" {
		return func() {}, nil
	}
	if r == nil || c.Role != r.Role() {
		return nil, storage.ErrHistory
	}
	done := make(chan struct{})
	if c.Role == config.Master {
		lis, err := net.Listen("tcp", c.Listen)
		if err != nil {
			return nil, err
		}
		server := grpc.NewServer(grpc.Creds(creds), grpc.MaxRecvMsgSize(4096),
			grpc.KeepaliveParams(keepalive.ServerParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}),
			grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 15 * time.Second}))
		pb.RegisterReplicationServer(server, &source{journal: r})
		go func() {
			defer close(done)
			if err := server.Serve(lis); err != nil {
				log.WithError(err).Error("Replication listener stopped")
			}
		}()
		log.Infof("Replication listening on %s", lis.Addr())
		return func() { server.Stop(); <-done }, nil
	}
	conn, err := grpc.NewClient("passthrough:///"+c.MasterAddress, grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(chunkSize+1024)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer close(done)
		defer conn.Close()
		client := pb.NewReplicationClient(conn)
		for ctx.Err() == nil {
			err := follow(ctx, client, r)
			if ctx.Err() != nil {
				return
			}
			log.WithError(err).Warnf("Replication disconnected at LSN %d, retrying", r.Position().LSN)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}
