package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func TestReplicationConfig(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	path := filepath.Join(t.TempDir(), "slave.yaml")
	if err := os.WriteFile(path, []byte(`replication:
  role: slave
  cluster_id: shop
  instance_id: node-2
  ca_file: ca.pem
  cert_file: slave.pem
  key_file: slave.key
`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MDB_REPLICATION_MASTER_ADDRESS", "db-1:9001")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Replication
	if r.MasterAddress != "db-1:9001" || r.Epoch != 1 || r.LogRetentionBytes != 1<<30 || r.Role != Slave {
		t.Fatal(r)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.System.ClearOnStart = true },
		func(c *Config) { c.Replication.CAFile = "" },
		func(c *Config) { c.Replication.Role = "standby" },
		func(c *Config) { c.Replication.Mode = "sync" },
		func(c *Config) { c.Replication.Role = "" },
		func(c *Config) { c.Replication.MasterAddress = "bad" },
		func(c *Config) { c.Replication.Epoch = 0 },
		func(c *Config) { c.Replication.LogRetentionBytes = -1 },
		func(c *Config) { c.Replication.PromoteFromEpoch = 1 },
	} {
		invalid := *cfg
		change(&invalid)
		if err := invalid.Replication.Validate(invalid.System); err == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
}
