package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metagraph-db/lib/config"
)

func TestMachineIDBeforeOpen(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		for _, layout := range []string{"keys", "blocks"} {
			dir := t.TempDir()
			marker := filepath.Join(dir, "keep")
			if err := os.WriteFile(marker, []byte("ok"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, machine := range []int{-1, 0, 255, 256, 257} {
				db, err := NewMetagraphDB(&config.Config{System: config.SystemConfig{MachineID: machine, PebbleDir: dir, ClearOnStart: true, PebbleLayout: layout, PebbleEntityIDKeys: ordered}})
				if db != nil {
					db.Close()
				}
				if err == nil || !strings.Contains(err.Error(), "machine_id") {
					t.Fatalf("%s %v %d: %v", layout, ordered, machine, err)
				}
				if b, err := os.ReadFile(marker); err != nil || string(b) != "ok" {
					t.Fatalf("directory modified %v", err)
				}
			}
		}
	}
}
