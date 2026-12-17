package metadb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/cockroachdb/pebble"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
)

func TestQueryRejectsCorruptStorage(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conf := &config.Config{System: config.SystemConfig{
				PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1,
			}}
			rootId := func(number uint32) graphid.GraphID {
				return graphid.GraphID{EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: graphid.EntityId(number), MachineId: 1}
			}
			first := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}
			second := first
			second.EntityId++
			type corruption struct {
				name string
				text string
				key  func(uint64) []byte
				data []byte
			}
			tests := []corruption{
				{"fragment record", queryFragment, func(root uint64) []byte {
					return binary.LittleEndian.AppendUint64([]byte{storage.PebbleFragments}, root)
				}, []byte{0}},
				{"member id of wrong kind", queryMembers, func(root uint64) []byte {
					wrong := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 1, MachineId: 1}.Marshall()
					if layout == "blocks" {
						wrong >>= 16
					}
					return queryIndexKey(root, wrong)
				}, []byte{0x01, 0x01}},
				{"noncanonical member id", queryMembers, func(root uint64) []byte {
					member := first.Marshall() | 1<<48
					if layout == "blocks" {
						member >>= 16
					}
					return queryIndexKey(root, member)
				}, []byte{0x01, 0x01}},
				{"malformed index key", queryS5, func(root uint64) []byte {
					return queryIndexKey(root, 0)[:10]
				}, []byte{1}},
			}
			if layout == "blocks" {
				blockKey := func(root uint64) []byte { return queryIndexKey(root, first.Marshall()>>16) }
				const scoped = "FROM NODE('node-1:1') AS a IN FRAGMENT FRAGMENT_BY_ID($root) { MATCH p = ACYCLIC (a)-->{0}(b) } RETURN p"
				tests = append(tests,
					corruption{"duplicate within block", queryS5, blockKey, []byte{0x01, 0x01, 0x01, 0x01}},
					corruption{"unordered block", queryS5, blockKey, []byte{0x02, 0x01, 0x01, 0x01}},
					corruption{"empty block", queryMembers, blockKey, nil},
					corruption{"truncated block", queryMembers, blockKey, []byte{0x01}},
					corruption{"malformed scoped membership", scoped, blockKey, []byte{0x02, 0x01, 0x01, 0x01}},
					corruption{"empty scoped membership block", scoped, blockKey, nil},
				)
			}
			db := openQueryContractDatabase(t, conf)
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				for i := range tests {
					fragment := entities.NewFragment(nil, nil)
					fragment.SetGraphId(rootId(uint32(i + 1)))
					if err := write.FragmentRepo.Set(fragment); err != nil {
						return err
					}
				}
				for _, id := range []graphid.GraphID{first, second} {
					node := entities.NewNode()
					node.SetGraphId(id)
					if err := write.NodeRepo.Set(node); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			raw, err := pebble.Open(conf.System.PebbleDir, &pebble.Options{})
			if err != nil {
				t.Fatal(err)
			}
			for i, tc := range tests {
				err = raw.Set(tc.key(rootId(uint32(i+1)).Marshall()), tc.data, pebble.Sync)
				if err != nil {
					break
				}
			}
			closeErr := raw.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("write or close fixture: %v, %v", err, closeErr)
			}
			db = openQueryContractDatabase(t, conf)
			client := newQueryTCPClient(t, db)
			const count = "FROM FRAGMENT_BY_ID($root) AS r RETURN COUNT { MATCH MEMBER m IN FRAGMENT r } AS n"
			for i, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					for _, text := range []string{tc.text, count} {
						got, err := client.Query(ctx, queryRequest(text, rootId(uint32(i+1)).Marshall()))
						if got != nil || status.Code(err) != codes.DataLoss {
							t.Fatalf("%q got %v, %v, want no result and %v", text, got, err, codes.DataLoss)
						}
					}
				})
			}
		})
	}
}

func queryIndexKey(root, member uint64) []byte {
	return binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64([]byte{storage.PebbleFragmentNodes}, root), member)
}

func openQueryContractDatabase(t *testing.T, conf *config.Config) *database.MetagraphDb {
	t.Helper()
	db, err := database.NewMetagraphDB(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func newQueryTCPClient(t *testing.T, db *database.MetagraphDb) pb.MetagraphDBClient {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	service := &MetaDBService{Mdb: db}
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, service)
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-serveDone; err != nil && err != grpc.ErrServerStopped {
			t.Error(err)
		}
	})
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return pb.NewMetagraphDBClient(conn)
}

func TestQuerySnapshotAcrossAtomicWrites(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTCPClient(t, db)

			fragments := make([]*entities.Fragment, 4)
			nodes := make([]*entities.Node, 5)
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				for i := range fragments {
					f := entities.NewFragment(nil, nil)
					f.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_FRAGMENT, i+1))
					if err := write.FragmentRepo.Set(f); err != nil {
						return err
					}
					fragments[i] = f
				}
				for i := range nodes {
					n := entities.NewNode()
					n.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_NODE, i+1))
					switch i {
					case 0:
						n.SetAssignedFragment(fragments[1])
					case 2:
						n.SetAssignedFragment(fragments[3])
					}
					if err := write.NodeRepo.Set(n); err != nil {
						return err
					}
					nodes[i] = n
				}
				for i, parent := range []int{0, 1, 2, 2} {
					if err := write.FragmentRepo.AddNodeInclusion(fragments[parent].Id, nodes[i].Id); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			root := fragments[0].Id
			stateA, stateB := [2]int64{2, 2}, [2]int64{4, 3}
			read := func(client pb.MetagraphDBClient) ([2]int64, error) {
				response, err := client.Query(ctx, queryRequest(queryS5, root.Marshall()))
				if err != nil {
					return [2]int64{}, err
				}
				rows := response.GetRows().GetRows()
				if len(rows) != 1 || len(rows[0].GetValues()) != 2 {
					return [2]int64{}, fmt.Errorf("unexpected S5 response: %v", response)
				}
				cells := rows[0].GetValues()
				_, firstOK := cells[0].GetValue().(*pb.QueryValue_Integer)
				_, secondOK := cells[1].GetValue().(*pb.QueryValue_Integer)
				if !firstOK || !secondOK {
					return [2]int64{}, fmt.Errorf("unexpected S5 cells: %v", cells)
				}
				return [2]int64{cells[0].GetInteger(), cells[1].GetInteger()}, nil
			}
			expect := func(client pb.MetagraphDBClient, want [2]int64) {
				t.Helper()
				if got, err := read(client); err != nil || got != want {
					t.Fatalf("S5: got %v, %v, want %v", got, err, want)
				}
			}
			stage := func(write *database.MetagraphDb, toB bool) error {
				n := entities.NewNode()
				n.SetGraphId(nodes[0].Id)
				target := fragments[1]
				if toB {
					target = fragments[2]
				}
				n.SetAssignedFragment(target)
				if err := write.NodeRepo.Set(n); err != nil {
					return err
				}
				if toB {
					return write.FragmentRepo.AddNodeInclusion(root, nodes[4].Id)
				}
				return write.FragmentRepo.RemoveNodeInclusion(root, nodes[4].Id)
			}
			expect(client, stateA)

			// The request must complete against state A while state B is staged.
			staged, release := make(chan struct{}), make(chan struct{})
			writeDone := make(chan error, 1)
			go func() {
				writeDone <- db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
					if err := stage(write, true); err != nil {
						return err
					}
					close(staged)
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				})
			}()
			select {
			case <-staged:
				got, readErr := read(client)
				close(release)
				if err := <-writeDone; err != nil {
					t.Fatal(err)
				}
				if readErr != nil || got != stateA {
					t.Fatalf("while the write was staged: got %v, %v, want %v", got, readErr, stateA)
				}
			case err := <-writeDone:
				t.Fatalf("write returned before staging: %v", err)
			case <-ctx.Done():
				close(release)
				<-writeDone
				t.Fatal(ctx.Err())
			}
			expect(client, stateB)

			rollback := errors.New("rollback the batch")
			err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				if err := stage(write, false); err != nil {
					return err
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatalf("rollback: %v", err)
			}
			expect(client, stateB)

			const readerCount, iterations = 4, 40
			results := make(chan error, readerCount+1)
			start := make(chan struct{})
			go func() {
				<-start
				for i := range iterations {
					if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
						return stage(write, i%2 != 0)
					}); err != nil {
						results <- err
						return
					}
				}
				results <- nil
			}()
			for range readerCount {
				go func() {
					<-start
					for range iterations {
						got, err := read(client)
						if err != nil || (got != stateA && got != stateB) {
							results <- fmt.Errorf("inconsistent S5 result %v: %v", got, err)
							return
						}
					}
					results <- nil
				}()
			}
			close(start)
			for range readerCount + 1 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			expect(client, stateB)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			reopened := openQueryContractDatabase(t, conf)
			expect(newQueryTCPClient(t, reopened), stateB)
		})
	}
}

func queryFixtureID(kind graphid.EntityType, number int) graphid.GraphID {
	return graphid.GraphID{EntityType: kind, EntityId: graphid.EntityId(number), MachineId: 1}
}
