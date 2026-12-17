package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/viper"
)

type SecurityMode struct {
	Mode string `mapstructure:"mode"`
}

type TLSConfig struct {
	Enabled *bool `mapstructure:"enabled"`
}

type SecurityConfig struct {
	Enabled              *bool         `mapstructure:"enabled"`
	TLS                  TLSConfig     `mapstructure:"tls"`
	ConfigDir            string        `mapstructure:"config_dir"`
	Recursive            bool          `mapstructure:"recursive"`
	RefreshPeriod        time.Duration `mapstructure:"refresh_period"`
	Identities           SecurityMode  `mapstructure:"identities"`
	AccessControl        SecurityMode  `mapstructure:"access_control"`
	CertFile             string        `mapstructure:"cert_file"`
	KeyFile              string        `mapstructure:"key_file"`
	BootstrapUser        string        `mapstructure:"bootstrap_user"`
	BootstrapHashEnv     string        `mapstructure:"bootstrap_hash_env"`
	BootstrapPasswordEnv string        `mapstructure:"bootstrap_password_env"`
}

// AutomaticEnv alone does not include keys absent from YAML in Unmarshal.
// Only bind environment variable names here. Never put credentials into Viper.
func bindSecurityEnv() error {
	for _, key := range []string{"enabled", "tls.enabled", "identities.mode", "access_control.mode", "cert_file", "key_file", "config_dir", "recursive", "refresh_period", "bootstrap_user", "bootstrap_hash_env", "bootstrap_password_env"} {
		if err := viper.BindEnv("security." + key); err != nil {
			return err
		}
	}
	return viper.BindEnv("security.bootstrap_user", "MDB_ADMIN_USER")
}

func (c *Config) configureSecurity() error {
	if viper.InConfig("security") {
		sub := viper.Sub("security")
		if sub == nil || len(sub.AllKeys()) == 0 {
			return errors.New("empty security config")
		}
		// Validate the YAML separately so it cannot overwrite ENV overrides.
		if err := sub.UnmarshalExact(&SecurityConfig{}); err != nil {
			return fmt.Errorf("invalid security configuration: %w", err)
		}
	}
	s := c.Security
	_, password := os.LookupEnv("MDB_ADMIN_PASSWORD")
	_, hash := os.LookupEnv("MDB_ADMIN_HASH")
	if s == nil || s.Enabled != nil && !*s.Enabled {
		if password || hash || s != nil && s.BootstrapUser != "" {
			return errors.New("admin credentials require security.enabled=true")
		}
		c.Security = nil
		return nil
	}
	if s.Identities.Mode == "" {
		s.Identities.Mode = "catalog"
	}
	if s.AccessControl.Mode == "" {
		s.AccessControl.Mode = "catalog"
	}
	if s.BootstrapUser == "" && s.Identities.Mode == "catalog" {
		s.BootstrapUser = "admin"
	}
	if s.Files() && !viper.IsSet("security.refresh_period") {
		s.RefreshPeriod = 30 * time.Second
	}
	if err := s.validate(); err != nil {
		return err
	}
	if !s.UseTLS() && c.System.Host == "" {
		c.System.Host = "127.0.0.1"
	}
	return nil
}

// Preserve the TLS requirement of existing protected installations unless
// the operator explicitly opts out.
func (s *SecurityConfig) UseTLS() bool {
	return s != nil && (s.TLS.Enabled == nil || *s.TLS.Enabled)
}

func (s SecurityConfig) Files() bool {
	return s.Identities.Mode == "file" || s.AccessControl.Mode != "catalog"
}

func (s *SecurityConfig) validate() error {
	if s.Identities.Mode != "catalog" && s.Identities.Mode != "file" {
		return errors.New("security.identities.mode must be catalog or file")
	}
	if s.AccessControl.Mode != "catalog" && s.AccessControl.Mode != "file" && s.AccessControl.Mode != "combined" {
		return errors.New("security.access_control.mode must be catalog, file or combined")
	}
	if s.Files() && (s.ConfigDir == "" || s.RefreshPeriod <= 0) {
		return errors.New("file security requires config_dir and positive refresh_period")
	}
	if !s.Files() && s.ConfigDir != "" {
		return errors.New("unused security.config_dir")
	}
	if s.UseTLS() && (s.CertFile == "" || s.KeyFile == "") {
		return errors.New("TLS requires security.cert_file and security.key_file (for local plaintext set MDB_SECURITY_TLS_ENABLED=false)")
	}
	for _, path := range []*string{&s.CertFile, &s.KeyFile, &s.ConfigDir} {
		if *path != "" && !filepath.IsAbs(*path) {
			*path = filepath.Join(filepath.Dir(viper.ConfigFileUsed()), *path)
		}
	}
	return nil
}
