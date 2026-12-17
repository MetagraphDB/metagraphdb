package tests

import (
	"metagraph-db/lib/config"
	db "metagraph-db/lib/db/dataaccess/database"
	"testing"

	log "github.com/sirupsen/logrus"
)

func init() {
	log.SetLevel(log.InfoLevel)
}

func newTestMetagraphDB(t *testing.T) *db.MetagraphDb {
	t.Helper()
	conf := &config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1, PebbleBatchMin: 1,
	}}

	mdb, err := db.NewMetagraphDB(conf)
	if err != nil {
		t.Fatalf("Failed to create metagraph db: %v", err)
	}

	return mdb
}

func sortUint64(arr []uint64) []uint64 {
	for i := range arr {
		for j := i + 1; j < len(arr); j++ {
			if arr[i] > arr[j] {
				arr[i], arr[j] = arr[j], arr[i]
			}
		}
	}
	return arr
}
