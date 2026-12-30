package config

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

const (
	Master = "master"
	Slave  = "slave"
)

// An empty role keeps the standalone storage path. Epoch is operator-managed,
// not a lease. Promotion requires fencing the former master first.
type ReplicationConfig struct {
	AttributeDeltas   bool   `mapstructure:"attribute_deltas"`
	StatusSocket      string `mapstructure:"status_socket"`
	Mode              string `mapstructure:"mode"`
	Role              string `mapstructure:"role"`
	ClusterID         string `mapstructure:"cluster_id"`
	InstanceID        string `mapstructure:"instance_id"`
	Epoch             uint64 `mapstructure:"epoch"`
	PromoteFromEpoch  uint64 `mapstructure:"promote_from_epoch"`
	Listen            string `mapstructure:"listen"`
	MasterAddress     string `mapstructure:"master_address"`
	CAFile            string `mapstructure:"ca_file"`
	CertFile          string `mapstructure:"cert_file"`
	KeyFile           string `mapstructure:"key_file"`
	LogRetentionBytes int64  `mapstructure:"log_retention_bytes"`
}

func setReplicationDefaults() {
	for _, key := range []string{"status_socket", "mode", "role", "cluster_id", "instance_id", "master_address", "ca_file", "cert_file", "key_file"} {
		viper.SetDefault("replication."+key, "")
	}
	viper.SetDefault("replication.listen", ":9001")
	viper.SetDefault("replication.attribute_deltas", false)
	viper.SetDefault("replication.epoch", 1)
	viper.SetDefault("replication.promote_from_epoch", 0)
	viper.SetDefault("replication.log_retention_bytes", int64(1<<30))
}

var replicationName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")

func (r ReplicationConfig) Validate(s SystemConfig) error {
	if r.Mode != "" && r.Mode != "async" {
		return errors.New("only asynchronous replication is supported (mode: async)")
	}
	if r.Role == "" {
		if r.AttributeDeltas || r.StatusSocket != "" || r.Mode != "" || r.ClusterID != "" || r.InstanceID != "" || r.PromoteFromEpoch != 0 || r.MasterAddress != "" {
			return errors.New("replication.role is required for a configured cluster")
		}
		return nil
	}
	if r.Role != Master && r.Role != Slave {
		return errors.New("replication.role must be master or slave")
	}
	if s.ClearOnStart || s.ValidateMachineID() != nil {
		return errors.New("replication requires clear_on_start=false and machine_id 1..254")
	}
	if !replicationName.MatchString(r.ClusterID) || !replicationName.MatchString(r.InstanceID) || r.Epoch == 0 || r.LogRetentionBytes <= 0 {
		return errors.New("replication requires valid cluster_id, instance_id, positive epoch and log_retention_bytes")
	}
	if r.PromoteFromEpoch != 0 && (r.Role != Master || r.PromoteFromEpoch >= r.Epoch) {
		return errors.New("promote_from_epoch requires a master with a higher epoch")
	}
	addr := r.Listen
	if r.Role == Slave {
		addr = r.MasterAddress
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" || r.Role == Slave && strings.TrimSpace(host) == "" {
		return fmt.Errorf("invalid %s replication address %q", r.Role, addr)
	}
	if r.CAFile == "" || r.CertFile == "" || r.KeyFile == "" {
		return errors.New("replication requires ca_file, cert_file and key_file for mutual TLS")
	}
	return nil
}
