package metadb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
	"metagraph-db/service/replication"
)

// Deliver exactly one window. No background replication runs in these tests.
func deliverPosition(t *testing.T, master, slave *storage.Replication) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cursor, ready := slave.Status()
	if !ready {
		cursor.History = ""
	}
	err := master.Export(ctx, cursor, func(h storage.Transfer, emit func(io.Writer) error) error {
		var out bytes.Buffer
		if err := emit(&out); err != nil {
			return err
		}
		return slave.Receive(ctx, h, &out)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMinimumPositionResolvesCatalogAfterWait(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			mc, sc := replicationFixture(t, layout)
			master, slave := matrixDB(t, mc), matrixDB(t, sc)
			writer, reader := &MetaDBService{Mdb: master}, &MetaDBService{Mdb: slave}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			push := func(q string) string {
				t.Helper()
				if _, err := writer.Query(ctx, &pb.QueryRequest{Text: q}); err != nil {
					t.Fatal(q, err)
				}
				return master.Replication().Position().Token()
			}
			run := func(parent context.Context, q string, tokens ...string) error {
				md := metadata.MD{}
				for _, token := range tokens {
					md.Append("metagraph-min-position", token)
				}
				_, err := reader.Query(metadata.NewIncomingContext(parent, md), &pb.QueryRequest{Text: q})
				return err
			}
			check := func(want codes.Code, q string, tokens ...string) {
				t.Helper()
				short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
				defer stop()
				if err := run(short, q, tokens...); status.Code(err) != want {
					t.Fatalf("%s got %v, want %v", q, err, want)
				}
			}
			push("WRITE { CREATE NODE AS n SET name='A',qty=3; }")
			deliverPosition(t, master.Replication(), slave.Replication())
			const typed = "FROM TYPE(Person) AS n RETURN n.name"
			token := push("CREATE TYPE Person ON NODE AS n (name string)")
			check(codes.InvalidArgument, typed)
			check(codes.DeadlineExceeded, typed, token)
			check(codes.InvalidArgument, typed, token, token)
			check(codes.InvalidArgument, "EXPLAIN "+typed, token)
			check(codes.FailedPrecondition, typed, "broken")
			check(codes.FailedPrecondition, typed, "ffffffffffffffffffffffffffffffff/99")
			check(codes.FailedPrecondition, "WRITE { CREATE NODE AS n SET qty=twice(2); }", token)
			deliverPosition(t, master.Replication(), slave.Replication())
			check(codes.OK, typed, token)
			token = push("CREATE TYPE Other ON NODE AS n (name string)")
			result := make(chan error, 1)
			go func() { result <- run(ctx, typed, token) }()
			select {
			case err := <-result:
				t.Fatalf("read completed before delivery: %v", err)
			case <-time.After(20 * time.Millisecond):
			}
			deliverPosition(t, master.Replication(), slave.Replication())
			if err := <-result; err != nil {
				t.Fatal("stale plan after concurrent DDL", err)
			}
			const byFunc = "FROM NODE AS n RETURN twice(n.qty) AS qty"
			token = push("CREATE FUNCTION twice(x) AS x * 2")
			check(codes.DeadlineExceeded, byFunc, token)
			const byView = "FROM VIEW(amounts) AS a RETURN a.qty"
			token = push("CREATE VIEW amounts AS " + byFunc)
			check(codes.DeadlineExceeded, byView, token)
			deliverPosition(t, master.Replication(), slave.Replication())
			check(codes.OK, byView, token)
			token = push("DROP VIEW amounts")
			check(codes.DeadlineExceeded, byView, token)
			deliverPosition(t, master.Replication(), slave.Replication())
			check(codes.InvalidArgument, byView, token)
		})
	}
}

func TestReplicationStatusSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix permissions")
	}
	mc, sc := replicationFixture(t, "keys")
	master, slave := matrixDB(t, mc), matrixDB(t, sc)
	dir := t.TempDir()
	path := filepath.Join(dir, "s")
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"status.sock", path} {
		if stop, err := replication.ServeStatus(p, slave.Replication()); err == nil {
			stop()
			t.Fatalf("accepted %q", p)
		}
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stop, err := replication.ServeStatus(path, slave.Replication())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("socket mode: %v %v", info, err)
	}
	check := func(wantReady bool, wantLSN uint64) {
		t.Helper()
		c, err := net.DialTimeout("unix", path, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var event struct {
			storage.Position
			Role       string
			Ready      bool
			ObservedAt time.Time
		}
		d := json.NewDecoder(c)
		d.DisallowUnknownFields()
		if err := d.Decode(&event); err != nil {
			t.Fatal(err)
		}
		if err := d.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			t.Fatalf("expected one status: %v", err)
		}
		if event.Role != config.Slave || event.Position != slave.Replication().Position() || event.Ready != wantReady || event.LSN != wantLSN || event.ObservedAt.IsZero() {
			t.Fatalf("%+v", event)
		}
	}
	check(false, 0)
	deliverPosition(t, master.Replication(), slave.Replication())
	check(true, 0)
	writer := &MetaDBService{Mdb: master}
	if _, err := writer.Query(context.Background(), &pb.QueryRequest{Text: seedWrite}); err != nil {
		t.Fatal(err)
	}
	check(true, 0)
	deliverPosition(t, master.Replication(), slave.Replication())
	check(true, 1)
	stop()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket not removed: %v", err)
	}
}
