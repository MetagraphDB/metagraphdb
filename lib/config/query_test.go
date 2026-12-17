package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func TestLoadQueryLimits(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	path := filepath.Join(t.TempDir(), "benchmark.yaml")
	if err := os.WriteFile(path, []byte("query:\n  work_budget: 20000000\n  write_max_rows: 1234\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MDB_QUERY_TIMEOUT_MS", "45000")
	conf, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Query.WorkBudget != 20_000_000 || conf.Query.WriteMaxRows != 1234 ||
		conf.Query.TimeoutMS != 45_000 || conf.Query.TextMaxBytes != DefaultQueryTextBytes {
		t.Fatalf("unexpected limits: %+v", conf.Query)
	}
}
