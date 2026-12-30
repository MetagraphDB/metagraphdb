package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

const (
	DEFAULT_QUERY_RESULT_BYTES = 64 << 20
	MAX_QUERY_RESULT_BYTES     = 1 << 30
)

// Config represents the configuration structure
type Config struct {
	Security    *SecurityConfig   `mapstructure:"security"`
	Replication ReplicationConfig `mapstructure:"replication"`
	System      SystemConfig      `mapstructure:"system"`
	Query       QueryLimits       `mapstructure:"query"`
	Logging     LoggingConfig     `mapstructure:"logging"`
}

// SystemConfig represents the system configuration structure
type SystemConfig struct {
	QueryResultMaxBytes int    `mapstructure:"query_result_max_bytes"`
	PebbleDir           string `mapstructure:"pebble_dirpath"`
	PebbleLayout        string `mapstructure:"pebble_layout"`
	PebbleEntityIDKeys  bool   `mapstructure:"pebble_entity_id_keys"`
	PebbleCacheMiB      int    `mapstructure:"pebble_cache_mib"`
	PebbleBatchMin      int    `mapstructure:"pebble_batch_min"`
	MachineID           int    `mapstructure:"machine_id"`
	ClearOnStart        bool   `mapstructure:"clear_on_start"`
	Host                string `mapstructure:"host"`
	Port                int    `mapstructure:"port"`
	EnableLocks         bool   `mapstructure:"enable_locks"`
}

// ValidateMachineID runs before any directory changes or conversion to uint8.
func (s SystemConfig) ValidateMachineID() error {
	if s.MachineID < 1 || s.MachineID > 254 {
		return fmt.Errorf("invalid machine_id: %d (expected 1 through 254)", s.MachineID)
	}
	return nil
}

// QueryResultBytes returns the configured maximum size of a unary Query response.
func (s SystemConfig) QueryResultBytes() int {
	if s.QueryResultMaxBytes == 0 {
		return DEFAULT_QUERY_RESULT_BYTES
	}
	return s.QueryResultMaxBytes
}

// LoggingConfig represents the logging configuration structure
type LoggingConfig struct {
	Level string `mapstructure:"level"`
	Path  string `mapstructure:"path"`
}

// SetDefaultValues sets the default values for the configuration
func SetDefaultValues() {
	setQueryDefaults()
	setReplicationDefaults()
	viper.SetDefault("system.query_result_max_bytes", DEFAULT_QUERY_RESULT_BYTES)
	viper.SetDefault("system.pebble_dirpath", "./data/pebble")
	viper.SetDefault("system.pebble_layout", "blocks")
	viper.SetDefault("system.pebble_entity_id_keys", false)
	viper.SetDefault("system.pebble_cache_mib", 64)
	viper.SetDefault("system.pebble_batch_min", 1)
	viper.SetDefault("system.machine_id", 1)
	viper.SetDefault("system.clear_on_start", false)
	viper.SetDefault("system.host", "")
	viper.SetDefault("system.port", 8000)
	viper.SetDefault("system.enable_locks", true)
	viper.SetDefault("logging.level", "info")
	viper.SetDefault("logging.path", "-")
}

// LoadConfig loads the configuration from the given file path and environment variables
func LoadConfig(configFilePath string) (*Config, error) {
	// Set default values
	SetDefaultValues()

	if configFilePath != "" {
		viper.SetConfigFile(configFilePath)
	} else {
		viper.AddConfigPath(".")
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
	}

	// Set environment variable prefix and delimiter
	viper.SetEnvPrefix("MDB")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()
	if err := bindSecurityEnv(); err != nil {
		return nil, err
	}

	// Find and read the config file
	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			// Config file was found but another error was produced
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
	}
	// Unmarshal the config into the struct
	var config Config
	if err := viper.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("error unmarshalling config file into struct: %w", err)
	}
	if err := config.System.ValidateMachineID(); err != nil {
		return nil, err
	}
	if err := config.configureSecurity(); err != nil {
		return nil, err
	}
	if err := config.Query.Validate(); err != nil {
		return nil, err
	}

	if viper.IsSet("replication.enabled") && viper.GetBool("replication.enabled") != (config.Replication.Role != "") {
		return nil, fmt.Errorf("replication.enabled and replication.role disagree")
	}
	if err := config.Replication.Validate(config.System); err != nil {
		return nil, err
	}
	return &config, nil
}
