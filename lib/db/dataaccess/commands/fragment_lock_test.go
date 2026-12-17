package commands

import (
	"context"
	"errors"
	"testing"
	"time"

	"metagraph-db/lib/config"
	dbctx "metagraph-db/lib/db/context"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/repositories"
)

func fragmentTestDB(t *testing.T) *db.MetagraphDb {
	t.Helper()
	dir := t.TempDir()
	conf := &config.Config{
		System: config.SystemConfig{PebbleDir: dir, PebbleLayout: "blocks", MachineID: 1, EnableLocks: true},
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
	return mdb
}

func fragmentTestID(kind graphid.EntityType, id uint32) graphid.GraphID {
	return graphid.GraphID{EntityType: kind, EntityId: graphid.EntityId(id), MachineId: 1}
}

// Добавление требует блокировки изменяемого участника, но не всех соседей.
// Контрольное чтение проверяет основной и обратный индексы после добавления и удаления.

func TestConcurrentFragmentMembershipCommands(t *testing.T) {
	mdb := fragmentTestDB(t)
	fragment := entities.NewFragment(nil, nil)
	fragment.Id = fragmentTestID(graphid.ENTITY_TYPE_FRAGMENT, 7)
	if err := mdb.FragmentRepo.Set(fragment); err != nil {
		t.Fatal(err)
	}
	const count = 50
	ids := make([]graphid.GraphID, count)
	for i := range ids {
		ids[i] = fragmentTestID(graphid.ENTITY_TYPE_NODE, uint32(i+1))
		n := entities.NewNode()
		n.Id = ids[i]
		if err := mdb.NodeRepo.Set(n); err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	done := make(chan error, count)
	for _, id := range ids {
		go func(id graphid.GraphID) {
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			add := &AddToFragment{EntityId: id, FragmentId: fragment.Id}
			if err := add.Execute(mdb, ctx); err != nil {
				done <- err
				return
			}
			remove := &RemoveFromFragment{EntityId: id, FragmentId: fragment.Id}
			done <- remove.Execute(mdb, ctx)
		}(id)
	}
	close(start)
	for i := 0; i < count; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	read := &GetEntititesFromFragment{FragmentId: fragment.Id}
	if err := read.Execute(mdb, context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(read.Result[graphid.ENTITY_TYPE_NODE]) != 0 {
		t.Fatal("участники остались после удаления")
	}
	for _, id := range append(ids, fragment.Id) {
		if mdb.LockManager.IsLocked(id, context.Background()) {
			t.Fatal("команда оставила блокировку")
		}
	}
	for _, id := range ids {
		containing, err := mdb.FragmentRepo.GetFragmentsContainingEntity(id)
		if err != nil || len(containing) != 0 {
			t.Fatalf("обратный индекс не очищен: %v, %v", containing, err)
		}
	}
}

func TestAddToFragmentDoesNotReadOtherMembers(t *testing.T) {
	for _, kind := range []graphid.EntityType{graphid.ENTITY_TYPE_NODE, graphid.ENTITY_TYPE_EDGE} {
		t.Run(graphid.EntityTypeToString[kind], func(t *testing.T) {
			mdb := fragmentTestDB(t)
			memberID, addedID := fragmentTestID(kind, 1), fragmentTestID(kind, 2)
			makeEntity := func(id graphid.GraphID) entities.MetaEntity {
				if kind == graphid.ENTITY_TYPE_NODE {
					n := entities.NewNode()
					n.Id = id
					if err := mdb.NodeRepo.Set(n); err != nil {
						t.Fatal(err)
					}
					return n
				}
				e := &entities.Edge{Id: id}
				if err := mdb.EdgeRepo.Set(e); err != nil {
					t.Fatal(err)
				}
				return e
			}
			makeEntity(memberID)
			makeEntity(addedID)
			fragment := entities.NewFragment(nil, nil)
			fragment.Id = fragmentTestID(graphid.ENTITY_TYPE_FRAGMENT, 1)
			fragment.SetAssignedEntityId(fragmentTestID(graphid.ENTITY_TYPE_NODE, 99))
			if err := mdb.FragmentRepo.Set(fragment); err != nil {
				t.Fatal(err)
			}
			if kind == graphid.ENTITY_TYPE_NODE {
				if err := mdb.FragmentRepo.AddNodeInclusion(fragment.Id, memberID); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := mdb.FragmentRepo.AddEdgeInclusion(fragment.Id, memberID); err != nil {
					t.Fatal(err)
				}
			}
			holder := context.WithValue(context.Background(), dbctx.TxIdKey, "01")
			if err := mdb.LockManager.WLock(memberID, holder); err != nil {
				t.Fatal(err)
			}
			defer mdb.LockManager.Unlock(memberID, holder)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			cmd := &AddToFragment{EntityId: addedID, FragmentId: fragment.Id}
			if err := cmd.Execute(mdb, ctx); err != nil {
				t.Fatalf("добавление ждёт постороннего участника: %v", err)
			}
			if mdb.LockManager.IsLocked(addedID, ctx) || mdb.LockManager.IsLocked(fragment.Id, ctx) {
				t.Fatal("команда не освободила блокировки")
			}
			read := func(want int) {
				t.Helper()
				cmd := &GetEntititesFromFragment{FragmentId: fragment.Id}
				if err := cmd.Execute(mdb, context.Background()); err != nil {
					t.Fatal(err)
				}
				if len(cmd.Result[kind]) != want {
					t.Fatalf("участников %d, ожидалось %d", len(cmd.Result[kind]), want)
				}
			}
			read(2)
			reverse, err := mdb.FragmentRepo.GetFragmentsContainingEntity(addedID)
			if err != nil || len(reverse) != 1 || reverse[0] != fragment.Id {
				t.Fatalf("обратный индекс: %v, %v", reverse, err)
			}
			duplicate := &AddToFragment{EntityId: addedID, FragmentId: fragment.Id}
			err = duplicate.Execute(mdb, context.Background())
			wantErr := repositories.ErrNodeAlreadyInFragment
			if kind == graphid.ENTITY_TYPE_EDGE {
				wantErr = repositories.ErrEdgeAlreadyInFragment
			}
			if !errors.Is(err, wantErr) {
				t.Fatalf("повторное добавление: %v", err)
			}
			read(2)
			remove := &RemoveFromFragment{EntityId: addedID, FragmentId: fragment.Id}
			if err := remove.Execute(mdb, context.Background()); err != nil {
				t.Fatal(err)
			}
			read(1)
			reverse, err = mdb.FragmentRepo.GetFragmentsContainingEntity(addedID)
			if err != nil || len(reverse) != 0 {
				t.Fatalf("обратный индекс после удаления: %v, %v", reverse, err)
			}
			again, err := mdb.FragmentRepo.GetByID(fragment.Id)
			if err != nil || again.GetAssignedEntityId() != fragment.GetAssignedEntityId() {
				t.Fatalf("метаданные изменились: %v", err)
			}
		})
	}
}
