package security

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/metastore"
)

var Key = metastore.MetastoreKey{Keys: []string{"mdb", "security", "v1"}}

func Read(m *metastore.Metastore) (*Catalog, error) {
	raw, err := m.Retrieve(Key)
	if raw == nil || err != nil {
		return nil, err
	}
	data, ok := raw.([]byte)
	c := NewCatalog()
	if !ok || json.Unmarshal(data, c) != nil || !c.Domains["public"] {
		return nil, errors.New("invalid security catalog")
	}
	return c, c.Validate()
}

func (c *Catalog) Save(m *metastore.Metastore) error {
	if err := c.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return m.Store(Key, data)
}

func Bootstrap(m *metastore.Metastore, cfg config.SecurityConfig) error {
	c, err := Read(m)
	if err != nil {
		return err
	}
	if c == nil {
		c = NewCatalog()
	} else if cfg.Identities.Mode != "catalog" || c.Admin != "" {
		return nil
	} else if len(c.Users) != 0 {
		return errors.New("security catalog has users but no administrator")
	}
	if cfg.Identities.Mode == "catalog" {
		u, err := BootstrapIdentity(cfg)
		if err != nil {
			return err
		}
		if u == nil {
			return errors.New("new security catalog requires MDB_ADMIN_PASSWORD or an Argon2id hash in MDB_ADMIN_HASH or bootstrap_hash_env")
		}
		u.DefaultDomain = "public"
		c.Admin = u.Name
		c.Users[u.Name] = u
	}
	return c.Save(m)
}

// BootstrapIdentity reads secrets only at startup. The catalog calls it
// only before the first administrator exists. File identities reuse the
// resulting hash on each reload so a new salt cannot revoke live sessions.
func BootstrapIdentity(cfg config.SecurityConfig) (*User, error) {
	passwordKey := cfg.BootstrapPasswordEnv
	if passwordKey == "" {
		passwordKey = "MDB_ADMIN_PASSWORD"
	}
	hashKey := cfg.BootstrapHashEnv
	// File users can already refer to MDB_ADMIN_HASH in users.yaml.
	// Only import a separate hash here when the operator requests it.
	if hashKey == "" && cfg.Identities.Mode == "catalog" {
		hashKey = "MDB_ADMIN_HASH"
	}
	password, hasPassword := os.LookupEnv(passwordKey)
	hash, hasHash := os.LookupEnv(hashKey)
	if hasPassword && hasHash {
		return nil, errors.New("set only one bootstrap credential: password or Argon2id hash")
	}
	if !hasPassword && !hasHash {
		if cfg.BootstrapPasswordEnv != "" || cfg.BootstrapHashEnv != "" {
			return nil, errors.New("configured bootstrap credential environment variable is missing")
		}
		return nil, nil
	}
	name := cfg.BootstrapUser
	if name == "" {
		name = "admin"
	}
	if !Identifier.MatchString(name) {
		return nil, errors.New("invalid bootstrap user name")
	}
	if hasPassword {
		var err error
		hash, err = Hash("user", password)
		if err != nil {
			return nil, err
		}
	} else if !validHash("user", hash) {
		return nil, errors.New("invalid bootstrap Argon2id password hash")
	}
	return &User{Name: name, Kind: "user", Hash: hash}, nil
}

type sessionKey struct{}

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

func Current(ctx context.Context) *Session { s, _ := ctx.Value(sessionKey{}).(*Session); return s }
