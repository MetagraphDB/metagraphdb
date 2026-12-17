package metadb

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb/pb"
)

func bulkMembersDB(b *testing.B, layout string) *MetaDBService {
	b.Helper()
	mdb, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: b.TempDir(), PebbleLayout: layout, MachineID: 1, PebbleBatchMin: 1, PebbleCacheMiB: 64}})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := mdb.Close(); err != nil {
			b.Error(err)
		}
	})
	return &MetaDBService{Mdb: mdb}
}

func bulkMembersNode(w *database.MetagraphDb, id int) (*entities.Node, error) {
	node := entities.NewNode()
	node.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_NODE, id))
	return node, w.NodeRepo.Set(node)
}
func bulkMembersIDParam(gid graphid.GraphID) *pb.QueryParameter {
	return &pb.QueryParameter{Value: &pb.QueryParameter_GraphId{GraphId: gid.Text()}}
}
func bulkMembersQuery(b *testing.B, svc *MetaDBService, req *pb.QueryRequest) *pb.QueryResponse {
	b.Helper()
	res, err := svc.Query(context.Background(), req)
	if err != nil {
		b.Fatal(err)
	}
	return res
}

func BenchmarkBulkFragmentMembership(b *testing.B) {
	for _, n := range []int{256, 1024, 4096} {
		for _, layout := range []string{"blocks", "keys"} {
			b.Run(fmt.Sprintf("Members%d/%s", n, layout), func(b *testing.B) {
				ctx := context.Background()
				svc := bulkMembersDB(b, layout)
				ids := make([]string, n)
				expected := make([]uint64, n)
				requests := make([]*pb.QueryRequest, b.N)
				if err := svc.Mdb.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
					for i := range n {
						node, err := bulkMembersNode(w, i+1)
						if err != nil {
							return err
						}
						ids[i], expected[i] = node.Id.Text(), node.Id.Marshall()
					}
					members := &pb.QueryParameter{Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: ids}}}
					for i := range requests {
						owner, err := bulkMembersNode(w, n+i+1)
						if err != nil {
							return err
						}
						requests[i] = &pb.QueryRequest{Text: "WRITE { CREATE FRAGMENT FOR NODE($owner) WITH MEMBERS $ids AS f; RETURN f._id }", TypedParameters: map[string]*pb.QueryParameter{"owner": bulkMembersIDParam(owner.Id), "ids": members}}
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
				created := make([]uint64, b.N)
				b.ReportAllocs()
				b.ResetTimer()
				for i, req := range requests {
					rows := bulkMembersQuery(b, svc, req).GetRows().GetRows()
					if len(rows) != 1 {
						b.Fatal("missing fragment")
					}
					created[i] = rows[0].GetValues()[0].GetGraphId()
				}
				b.StopTimer()
				for _, raw := range created {
					fragment, err := graphid.Unmarshall(raw)
					if err != nil {
						b.Fatal(err)
					}
					req := &pb.QueryRequest{Text: "FROM FRAGMENT_BY_ID($f) AS f MATCH MEMBER m IN FRAGMENT f RETURN m._id", TypedParameters: map[string]*pb.QueryParameter{"f": bulkMembersIDParam(fragment)}}
					rows := bulkMembersQuery(b, svc, req).GetRows().GetRows()
					got := make([]uint64, len(rows))
					for i, r := range rows {
						got[i] = r.GetValues()[0].GetGraphId()
					}
					slices.Sort(got)
					if !slices.Equal(got, expected) {
						b.Fatalf("wrong set for %s", fragment.Text())
					}
				}
				if err := svc.Mdb.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
					want := slices.Clone(created)
					slices.Sort(want)
					for _, node := range []int{1, n} {
						gid := queryFixtureID(graphid.ENTITY_TYPE_NODE, node)
						ids, err := snapshot.FragmentRepo.GetFragmentsContainingEntity(gid)
						if err != nil {
							return err
						}
						got := make([]uint64, len(ids))
						for i, id := range ids {
							got[i] = id.Marshall()
						}
						slices.Sort(got)
						if !slices.Equal(got, want) {
							return fmt.Errorf("wrong reverse memberships for %s", gid.Text())
						}
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(b.N*n)/b.Elapsed().Seconds(), "members/s")
			})
		}
	}
}
