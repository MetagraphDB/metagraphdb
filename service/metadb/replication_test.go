package metadb

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
	"metagraph-db/service/replication"
)

func replicationFixture(t *testing.T, layout string) (*config.Config, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(42), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, kind string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	crt := write("cert.pem", "CERTIFICATE", der)
	keyFile := write("key.pem", "PRIVATE KEY", key)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := func(role string) *config.Config {
		return &config.Config{
			System:      config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1, PebbleEntityIDKeys: layout == "blocks"},
			Replication: config.ReplicationConfig{Role: role, ClusterID: "graph", InstanceID: role, Epoch: 1, LogRetentionBytes: 16 << 20, Listen: addr, MasterAddress: addr, CertFile: crt, CAFile: crt, KeyFile: keyFile},
		}
	}
	return cfg(config.Master), cfg(config.Slave)
}

func startReplication(t *testing.T, db *database.MetagraphDb) func() {
	t.Helper()
	endpoint, err := replication.Prepare(db.Config.Replication)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := endpoint.Start(db.Replication())
	if err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(stop)
	t.Cleanup(stop)
	return stop
}

func TestAsyncReplication(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			mc, sc := replicationFixture(t, layout)
			master, slave := matrixDB(t, mc), matrixDB(t, sc)
			a := newQueryTestClient(t, &MetaDBService{Mdb: master})
			b := newQueryTestClient(t, &MetaDBService{Mdb: slave})
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			const read = "FROM NODE('node-1:1') AS n RETURN n.label"
			matrixQuery(t, b, read, nil, codes.Unavailable)
			matrixQuery(t, b, seedWrite, nil, codes.FailedPrecondition)
			if err := slave.NodeRepo.Delete(graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}); !errors.Is(err, storage.ErrReadOnlyReplica) {
				t.Fatal(err)
			}
			matrixQuery(t, a, seedWrite, nil, codes.OK)
			stopMaster := startReplication(t, master)
			stopSlave := startReplication(t, slave)
			wait := func() {
				t.Helper()
				if err := slave.Replication().Wait(ctx, master.Replication().Position().Token()); err != nil {
					t.Fatal(err)
				}
			}
			wait()
			batch := mixedBatch(257)
			batch.Rows[256].Values[2] = matrixID("fragment-999999:1")
			matrixQuery(t, a, mixedWrite, batch, codes.NotFound)
			if master.Replication().Position().LSN != 1 {
				t.Fatal("rollback entered log")
			}
			batch.Rows[256].Values[2] = matrixID("fragment-2:1")
			rows := matrixQuery(t, a, mixedWrite, batch, codes.OK)
			wait()
			checkMixedGraph(t, slave, rows)
			stopMaster()
			var trailer metadata.MD
			_, err := a.Query(ctx, &pb.QueryRequest{Text: "WRITE { UPDATE NODE('node-1:1') SET label = 42; }"}, grpc.Trailer(&trailer))
			if err != nil {
				t.Fatal(err)
			}
			token := trailer.Get("metagraph-position")
			if len(token) != 1 || token[0] != master.Replication().Position().Token() {
				t.Fatal(trailer)
			}
			readCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs("metagraph-min-position", token[0]))
			short, stop := context.WithTimeout(readCtx, 60*time.Millisecond)
			defer stop()
			if _, err := b.Query(short, &pb.QueryRequest{Text: read}); status.Code(err) != codes.DeadlineExceeded {
				t.Fatalf("stale read: %v", err)
			}
			stopMaster = startReplication(t, master)
			resp, err := b.Query(readCtx, &pb.QueryRequest{Text: read})
			if err != nil || resp.GetRows().GetRows()[0].Values[0].GetInteger() != 42 {
				t.Fatalf("read after reconnect: %v %v", resp, err)
			}
			if err := master.NodeRepo.Delete(matrixGID(t, rows[0].Values[0].GetGraphIdText())); err != nil {
				t.Fatal(err)
			}
			wait()
			stopSlave()
			stopMaster()
			if graphDigest(t, master) != graphDigest(t, slave) {
				t.Fatal("diverging physical graph records or indexes")
			}
			// Fenced master is now closed. The promoted replica must reload the
			// reservations from disk before the first allocation.
			sc.Replication.Role = config.Master
			sc.Replication.Epoch = 2
			if db, err := database.NewMetagraphDB(sc); err == nil {
				db.Close()
				t.Fatal("implicit promotion")
			}
			sc.Replication.PromoteFromEpoch = 1
			promoted := matrixDB(t, sc)
			if promoted.Replication().Position().History == master.Replication().Position().History {
				t.Fatal("history reused")
			}
			id, err := promoted.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_NODE)
			if err != nil || id.EntityId <= 1024 {
				t.Fatalf("reused reserved ID %v: %v", id, err)
			}
			if err := promoted.Replication().Wait(ctx, token[0]); !errors.Is(err, storage.ErrHistory) {
				t.Fatal("accepted old token")
			}
		})
	}
}

func TestReplicationLargeSnapshotAndDirectUpdates(t *testing.T) {
	mc, sc := replicationFixture(t, "blocks")
	master, slave := matrixDB(t, mc), matrixDB(t, sc)
	client := newQueryTestClient(t, &MetaDBService{Mdb: master})
	matrixQuery(t, client, seedWrite, nil, codes.OK)
	rows := matrixQuery(t, client, mixedWrite, mixedBatch(129), codes.OK)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	node, err := master.NodeRepo.GetByID(matrixGID(t, "node-1:1"))
	if err != nil {
		t.Fatal(err)
	}
	writer := master.NewAttributeWriter(node)
	for i := 0; i < 8; i++ {
		if err := writer.Set("large"+string(rune('a'+i)), entities.AttributeTypeString, strings.Repeat("x", 60000)); err != nil {
			t.Fatal(err)
		}
	}
	stopMaster := startReplication(t, master)
	stopSlave := startReplication(t, slave)
	if err := slave.Replication().Wait(ctx, master.Replication().Position().Token()); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 129 {
		t.Fatal(len(rows))
	}
	stopSlave()
	stopMaster()
	if graphDigest(t, master) != graphDigest(t, slave) {
		t.Fatal("snapshot mismatch")
	}
}
