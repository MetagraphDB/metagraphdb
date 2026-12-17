package commands

import (
	"context"
	"reflect"
	"testing"

	"metagraph-db/lib/config"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/repositories"
)

type countedBatchNodeRepo struct {
	repositories.Repository[*entities.Node]
	reads int
}

func (r *countedBatchNodeRepo) GetByID(id graphid.GraphID) (*entities.Node, error) {
	r.reads++
	return r.Repository.GetByID(id)
}

func newBatchReadFixture(t testing.TB, locks bool, edgeCount int) (*db.MetagraphDb, []graphid.GraphID, *countedBatchNodeRepo) {
	t.Helper()
	dir := t.TempDir()
	conf := &config.Config{
		System: config.SystemConfig{PebbleDir: dir, PebbleLayout: "blocks", MachineID: 1, EnableLocks: locks},
	}
	mdb, err := db.NewMetagraphDB(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mdb.Close(); err != nil {
			t.Error(err)
		}
	})
	nodeA, nodeB := entities.NewNode(), entities.NewNode()
	nodeA.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1}
	nodeB.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2}
	for _, n := range []*entities.Node{nodeA, nodeB} {
		if err := mdb.NodeRepo.Set(n); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]graphid.GraphID, 0, edgeCount)
	for i := 0; i < edgeCount; i++ {
		e := entities.NewEdge(nodeA, nodeB)
		e.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: graphid.EntityId(i + 1)}
		attr := entities.NewAttribute("value", entities.AttributeTypeInt, int64(i), nil, nil, e)
		attr.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: graphid.EntityId(i + 1)}
		e.SetFirstAttributeId(attr.Id)
		if err := mdb.AttributeRepo.Set(attr); err != nil {
			t.Fatal(err)
		}
		if err := mdb.EdgeRepo.Set(e); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.Id)
	}
	counted := &countedBatchNodeRepo{Repository: mdb.NodeRepo}
	return mdb, ids, counted
}

// Decorate the request repositories after they are bound to the snapshot.
func countedRead(mdb *db.MetagraphDb, ctx context.Context, cmd *GetEntitiesBatch, nodes *countedBatchNodeRepo, cancel context.CancelFunc) error {
	return mdb.WithStorageRequest(ctx, false, func(snapshot *db.MetagraphDb) error {
		local := &countedBatchNodeRepo{Repository: snapshot.NodeRepo}
		snapshot.NodeRepo = local
		if cancel != nil {
			snapshot.AttributeRepo = &cancellingBatchAttrRepo{Repository: snapshot.AttributeRepo, cancel: cancel}
		}
		err := cmd.Execute(snapshot, ctx)
		nodes.reads += local.reads
		return err
	})
}

func TestGetEntitiesBatchEndpointRuntimeIndependence(t *testing.T) {
	for _, scenario := range []string{"shared_from", "shared_to", "self_loop", "cross_endpoint"} {
		t.Run(scenario, func(t *testing.T) {
			mdb, ids, _ := newBatchReadFixture(t, true, 2)
			aID := graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1}
			bID := graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2}
			a, err := mdb.NodeRepo.GetByID(aID)
			if err != nil {
				t.Fatal(err)
			}
			b, err := mdb.NodeRepo.GetByID(bID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "self_loop" || scenario == "cross_endpoint" {
				from, to := a, a
				changedID := ids[0]
				if scenario == "cross_endpoint" {
					from, to = b, a
					changedID = ids[1]
				}
				changed := entities.NewEdge(from, to)
				changed.Id = changedID
				changed.SetFirstAttributeId(graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: changedID.EntityId})
				if err := mdb.EdgeRepo.Set(changed); err != nil {
					t.Fatal(err)
				}
			}
			cmd := &GetEntitiesBatch{EntityIds: ids}
			if err := cmd.Execute(mdb, context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(cmd.Result) != 2 {
				t.Fatalf("result count %d", len(cmd.Result))
			}
			first, second := cmd.Result[0].Entity.(*entities.Edge), cmd.Result[1].Entity.(*entities.Edge)
			changed, other := first.From, second.From
			if scenario == "shared_to" {
				changed, other = first.To, second.To
			}
			if scenario == "self_loop" {
				changed, other = first.From, first.To
			}
			if scenario == "cross_endpoint" {
				changed, other = first.From, second.To
			}
			if changed == other {
				t.Fatal("endpoints share a node pointer")
			}
			if err := changed.MountEdge(first); err != nil {
				t.Fatal(err)
			}
			if len(other.GetEdgesFrom())+len(other.GetEdgesTo()) != 0 {
				t.Fatal("MountEdge changed another endpoint")
			}
			other.Clear()
			if len(changed.GetEdgesFrom())+len(changed.GetEdgesTo()) != 1 {
				t.Fatal("Clear removed another endpoint's mounted edge")
			}
		})
	}
}

func TestGetEntitiesBatchReusesLockedEndpoints(t *testing.T) {
	mdb, ids, repo := newBatchReadFixture(t, true, 8)
	cmd := &GetEntitiesBatch{EntityIds: ids}
	if err := countedRead(mdb, context.Background(), cmd, repo, nil); err != nil {
		t.Fatal(err)
	}
	if len(cmd.Result) != len(ids) {
		t.Fatalf("result count %d", len(cmd.Result))
	}
	if repo.reads != 2 {
		t.Fatalf("endpoint reads = %d, want 2", repo.reads)
	}
}

func TestGetEntitiesBatchMatchesIndividualReads(t *testing.T) {
	for _, locks := range []bool{false, true} {
		t.Run(map[bool]string{false: "locks_disabled", true: "locks_enabled"}[locks], func(t *testing.T) {
			mdb, ids, _ := newBatchReadFixture(t, locks, 4)
			ids = append(ids, ids[1], graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1},
				graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 999},
				graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_FRAGMENT, EntityId: 1})
			want := make([]EntityResult, 0, len(ids))
			for _, id := range ids {
				single := &GetEntity{EntityId: id}
				if err := single.Execute(mdb, context.Background()); err == nil {
					want = append(want, single.Result)
				}
			}
			cmd := &GetEntitiesBatch{EntityIds: ids}
			if err := cmd.Execute(mdb, context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cmd.Result, want) {
				t.Fatal("batch results differ from individual reads")
			}
			for _, result := range cmd.Result {
				if result.Entity.GraphId().EntityType == graphid.ENTITY_TYPE_EDGE {
					edge := result.Entity.(*entities.Edge)
					if edge.From == nil || edge.To == nil || len(result.Attributes) != 1 {
						t.Fatal("incomplete edge or attributes")
					}
				}
			}
		})
	}
}

func TestGetEntitiesBatchCancellationSkipsLockedEntities(t *testing.T) {
	mdb, ids, _ := newBatchReadFixture(t, true, 4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cmd := &GetEntitiesBatch{EntityIds: ids}
	if err := cmd.Execute(mdb, ctx); err != nil {
		t.Fatalf("batch changed skip-on-error behavior: %v", err)
	}
	if len(cmd.Result) != 0 {
		t.Fatalf("cancelled batch returned %d entities", len(cmd.Result))
	}
}

func BenchmarkGetEntitiesBatchSharedEndpoints(b *testing.B) {
	mdb, ids, repo := newBatchReadFixture(b, true, 128)
	b.ReportAllocs()
	repo.reads = 0
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := &GetEntitiesBatch{EntityIds: ids}
		if err := countedRead(mdb, context.Background(), cmd, repo, nil); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(repo.reads)/float64(b.N), "node_reads/op")
}

type cancellingBatchAttrRepo struct {
	repositories.Repository[*entities.Attribute]
	reads  int
	cancel context.CancelFunc
}

func (r *cancellingBatchAttrRepo) GetByID(id graphid.GraphID) (*entities.Attribute, error) {
	attr, err := r.Repository.GetByID(id)
	r.reads++
	if r.reads == 2 {
		r.cancel()
	}
	return attr, err
}

func TestGetEntitiesBatchCancellationAfterCachedEndpoints(t *testing.T) {
	mdb, ids, nodes := newBatchReadFixture(t, true, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := &GetEntitiesBatch{EntityIds: ids}
	if err := countedRead(mdb, ctx, cmd, nodes, cancel); err != nil {
		t.Fatal(err)
	}
	if len(cmd.Result) != 1 {
		t.Fatalf("result count = %d, want first complete entity only", len(cmd.Result))
	}
	if nodes.reads != 2 {
		t.Fatalf("endpoint reads = %d, want 2", nodes.reads)
	}
}

func TestGetEntitiesBatchSpecialEndpoints(t *testing.T) {
	for _, scenario := range []string{"self_loop", "missing_endpoint"} {
		t.Run(scenario, func(t *testing.T) {
			mdb, ids, _ := newBatchReadFixture(t, true, 2)
			if scenario == "self_loop" {
				node, err := mdb.NodeRepo.GetByID(graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1})
				if err != nil {
					t.Fatal(err)
				}
				edge := entities.NewEdge(node, node)
				edge.Id = ids[0]
				edge.SetFirstAttributeId(graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 1})
				if err := mdb.EdgeRepo.Set(edge); err != nil {
					t.Fatal(err)
				}
			} else {
				// Deliberately corrupt just the primary record to exercise a missing endpoint.
				if err := mdb.WithStorageRequest(context.Background(), true, func(w *db.MetagraphDb) error {
					return w.NodeRepo.Delete(graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 2})
				}); err != nil {
					t.Fatal(err)
				}
			}
			want := make([]EntityResult, 0, len(ids))
			for _, id := range ids {
				single := &GetEntity{EntityId: id}
				if err := single.Execute(mdb, context.Background()); err != nil {
					t.Fatal(err)
				}
				want = append(want, single.Result)
			}
			cmd := &GetEntitiesBatch{EntityIds: ids}
			if err := cmd.Execute(mdb, context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cmd.Result, want) {
				t.Fatal("edge endpoint results differ")
			}
		})
	}
}

func TestGetEntitiesBatchDoesNotCacheWithoutLocks(t *testing.T) {
	mdb, ids, nodes := newBatchReadFixture(t, false, 8)
	cmd := &GetEntitiesBatch{EntityIds: ids}
	if err := countedRead(mdb, context.Background(), cmd, nodes, nil); err != nil {
		t.Fatal(err)
	}
	if nodes.reads != 16 {
		t.Fatalf("endpoint reads = %d, want 16 without locks", nodes.reads)
	}
}

func TestGetEntitiesBatchPreservesNodeAttributeChain(t *testing.T) {
	mdb, ids, _ := newBatchReadFixture(t, true, 2)
	nodeID := graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1}
	node, err := mdb.NodeRepo.GetByID(nodeID)
	if err != nil {
		t.Fatal(err)
	}
	first := entities.NewAttribute("name", entities.AttributeTypeString, "vertex", nil, nil, node)
	first.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 100}
	next := entities.NewAttribute("count", entities.AttributeTypeInt, int64(7), first, nil, node)
	next.Id = graphid.GraphID{MachineId: 1, EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 101}
	first.SetNextAttribute(next)
	node.SetFirstAttributeId(first.Id)
	if err := mdb.AttributeRepo.Set(first); err != nil {
		t.Fatal(err)
	}
	if err := mdb.AttributeRepo.Set(next); err != nil {
		t.Fatal(err)
	}
	if err := mdb.NodeRepo.Set(node); err != nil {
		t.Fatal(err)
	}
	ids = append(ids, nodeID)
	cmd := &GetEntitiesBatch{EntityIds: ids}
	if err := cmd.Execute(mdb, context.Background()); err != nil {
		t.Fatal(err)
	}
	single := &GetEntity{EntityId: nodeID}
	if err := single.Execute(mdb, context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(cmd.Result) != 3 || len(cmd.Result[2].Attributes) != 2 || !reflect.DeepEqual(cmd.Result[2], single.Result) {
		t.Fatal("node attribute chain differs")
	}
	if cmd.Result[0].Attributes[0].Value != int64(0) || cmd.Result[1].Attributes[0].Value != int64(1) {
		t.Fatal("edge attributes were replaced by endpoint attributes")
	}
}
