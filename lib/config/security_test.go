package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestSecurityConfig(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	dir := t.TempDir()
	name := filepath.Join(dir, "config.yaml")
	for _, text := range []string{
		"security: {}",
		"security: {identities: {mode: file}, access_control: {mode: file}}",
		"security: {identities: {mode: bad}, access_control: {mode: catalog}, cert_file: cert, key_file: key}",
	} {
		viper.Reset()
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if cfg, err := LoadConfig(name); err == nil {
			t.Fatalf("accepted invalid %s, %v", text, cfg.Security)
		}
	}
	viper.Reset()
	if err := os.WriteFile(name, []byte("security:\n  config_dir: ./security\n  recursive: true\n  identities: {mode: file}\n  access_control: {mode: combined}\n  refresh_period: 30s\n  cert_file: server.crt\n  key_file: server.key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(name)
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Security
	if s == nil || s.ConfigDir != filepath.Join(dir, "security") || s.RefreshPeriod != 30*time.Second || !s.Recursive || s.AccessControl.Mode != "combined" {
		t.Fatal(s)
	}
}

func TestSecurityEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name      string
		yaml      string
		env       map[string]string
		wantError bool
		host      string
		user      string
		tls       bool
	}{
		{name: "legacy"},
		{name: "off", env: map[string]string{"SECURITY_ENABLED": "false"}},
		{name: "plain", env: map[string]string{"SECURITY_ENABLED": "true", "SECURITY_TLS_ENABLED": "false", "ADMIN_PASSWORD": "plain"}, host: "127.0.0.1", user: "admin"},
		{name: "container", env: map[string]string{"SECURITY_ENABLED": "true", "SECURITY_TLS_ENABLED": "false", "SYSTEM_HOST": "0.0.0.0", "ADMIN_USER": "ops"}, host: "0.0.0.0", user: "ops"},
		{name: "yaml plain", yaml: "security: {enabled: true, tls: {enabled: false}}", host: "127.0.0.1", user: "admin"},
		{name: "long name wins", env: map[string]string{"SECURITY_TLS_ENABLED": "false", "ADMIN_USER": "alias", "SECURITY_BOOTSTRAP_USER": "full"}, host: "127.0.0.1", user: "full"},
		{name: "legacy tls", yaml: "security: {identities: {mode: catalog}, access_control: {mode: catalog}, cert_file: cert, key_file: key, bootstrap_user: super}", user: "super", tls: true},
		{name: "env tls", env: map[string]string{"SECURITY_ENABLED": "true", "SECURITY_CERT_FILE": "cert", "SECURITY_KEY_FILE": "key", "SECURITY_BOOTSTRAP_USER": "ops"}, user: "ops", tls: true},
		{name: "env overrides", yaml: "security: {enabled: true, tls: {enabled: true}, bootstrap_user: old}", env: map[string]string{"SECURITY_TLS_ENABLED": "false", "ADMIN_USER": "ops"}, host: "127.0.0.1", user: "ops"},
		{name: "unknown option", yaml: "security: {enabled: true, tls: {enabled: false, other: 1}}", wantError: true},
		{name: "credentials without security", env: map[string]string{"ADMIN_PASSWORD": "plain"}, wantError: true},
		{name: "missing cert", env: map[string]string{"SECURITY_ENABLED": "true"}, wantError: true},
		{name: "invalid tls", env: map[string]string{"SECURITY_ENABLED": "true", "SECURITY_TLS_ENABLED": "offf"}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			defer viper.Reset()
			for k, v := range tc.env {
				t.Setenv("MDB_"+k, v)
			}
			var path string
			if tc.yaml != "" {
				path = filepath.Join(t.TempDir(), "config.yaml")
				if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
					t.Fatal(err)
				}
			}
			c, err := LoadConfig(path)
			if (err != nil) != tc.wantError {
				t.Fatalf("LoadConfig: %v", err)
			}
			if tc.wantError {
				return
			}
			if c.System.Host != tc.host || c.Security.UseTLS() != tc.tls || (c.Security != nil) != (tc.user != "") {
				t.Fatalf("host %q security %+v", c.System.Host, c.Security)
			}
			if c.Security != nil && (c.Security.BootstrapUser != tc.user || c.Security.Identities.Mode != "catalog" || c.Security.AccessControl.Mode != "catalog") {
				t.Fatal(c.Security)
			}
			if _, exists := viper.AllSettings()["admin_password"]; exists {
				t.Fatal("password exposed in settings")
			}
		})
	}
}

func TestFileSecurityEnvironment(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	dir := t.TempDir()
	for k, v := range map[string]string{
		"ENABLED": "true", "TLS_ENABLED": "false", "IDENTITIES_MODE": "file", "ACCESS_CONTROL_MODE": "combined", "CONFIG_DIR": dir,
		"RECURSIVE": "true", "REFRESH_PERIOD": "750ms", "BOOTSTRAP_PASSWORD_ENV": "APP_SECRET", "BOOTSTRAP_HASH_ENV": "APP_HASH",
	} {
		t.Setenv("MDB_SECURITY_"+k, v)
	}
	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Security
	if s == nil || s.Identities.Mode != "file" || s.AccessControl.Mode != "combined" || s.ConfigDir != dir || !s.Recursive || s.RefreshPeriod != 750*time.Millisecond || s.BootstrapPasswordEnv != "APP_SECRET" || s.BootstrapHashEnv != "APP_HASH" {
		t.Fatal(s)
	}
}
