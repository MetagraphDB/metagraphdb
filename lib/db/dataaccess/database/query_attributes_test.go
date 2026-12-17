package database

import (
	"context"
	"errors"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/storage"
)

func TestScanQueryAttributesStopsBeforeCorruptRecord(t *testing.T) {
	ctx := context.Background()
	db, err := NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "keys", MachineID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	owner := &entities.Node{Id: graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 1, MachineId: 1}}
	first := entities.NewAttribute("score", entities.AttributeTypeInt, int64(7), nil, nil, owner)
	first.Id = graphid.GraphID{EntityType: graphid.ENTITY_TYPE_ATTRIBUTE, EntityId: 1, MachineId: 1}
	second := first.Id
	second.EntityId++
	if err := db.WithStorageRequest(ctx, true, func(write *MetagraphDb) error {
		if err := write.AttributeRepo.Set(first); err != nil {
			return err
		}
		return storage.NewPebbleStore(write.pebbleView, storage.PebbleAttributes).Put(*storage.NewRecord(second.Marshall(), []byte{0}))
	}); err != nil {
		t.Fatal(err)
	}

	stop := errors.New("end after first result")
	if err := db.WithStorageRequest(ctx, false, func(snapshot *MetagraphDb) error {
		for _, tc := range []struct {
			name       string
			stopAfter  error
			chargeErr  error
			wantErr    error
			wantCharge int
			wantVisits int
		}{
			{"early stop", stop, nil, stop, 1, 1},
			{"cancellation", nil, context.Canceled, context.Canceled, 1, 0},
			{"full scan", nil, nil, repo.ErrInvalidData, 2, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var charged, visited int
				charge := func() error {
					charged++
					return tc.chargeErr
				}
				err := snapshot.ScanQueryAttributes(graphid.ENTITY_TYPE_NODE, "score", charge, func(attr entities.QueryAttribute) error {
					visited++
					if attr.Owner != owner.Id || attr.Type != entities.AttributeTypeInt || attr.Int64 != 7 {
						t.Fatalf("unexpected first record: %+v", attr)
					}
					return tc.stopAfter
				})
				if !errors.Is(err, tc.wantErr) || charged != tc.wantCharge || visited != tc.wantVisits {
					t.Fatalf("scan error = %v, charged = %d, visited = %d; want %v, %d, %d", err, charged, visited, tc.wantErr, tc.wantCharge, tc.wantVisits)
				}
				if tc.stopAfter != nil && err != tc.stopAfter {
					t.Fatalf("expected the stop error to propagate unchanged, got %v", err)
				}
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
