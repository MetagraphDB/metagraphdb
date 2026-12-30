package metadb

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/security"
	"metagraph-db/service/metadb/pb"
)

// A one-token gate keeps requests and rule publication mutually exclusive.
// Waiting for admission must end when the request expires, even if the
// current owner is still committing a write.
type accessGate chan struct{}

func (g accessGate) LockContext(ctx context.Context) error {
	select {
	case g <- struct{}{}:
		// If admission raced cancellation, hand the token back.
		if err := ctx.Err(); err != nil {
			g.Unlock()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g accessGate) Unlock() { <-g }

// Serialize protected requests with policy publication. A revoke cannot
// complete between the final authorization decision and the storage commit.
type accessController struct {
	mu        accessGate
	files     *security.Files
	fileAdmin *security.User
	invalid   bool
	sessions  map[[32]byte]login
}

func NewService(ctx context.Context, m *db.MetagraphDb) (*MetaDBService, error) {
	svc := &MetaDBService{Mdb: m}
	cfg := m.Config.Security
	if cfg == nil {
		return svc, nil
	}
	a := &accessController{mu: make(accessGate, 1)}
	svc.access = a
	if cfg.Identities.Mode == "file" {
		var err error
		a.fileAdmin, err = security.BootstrapIdentity(*cfg)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Files() {
		if cfg.RefreshPeriod <= 0 {
			return nil, errors.New("invalid security refresh_period")
		}
		if err := a.reload(*cfg); err != nil {
			return nil, err
		}
	}
	if m.Config.Replication.Role != config.Slave {
		if err := m.WithStorageRequest(ctx, true, func(tx *db.MetagraphDb) error { return security.Bootstrap(tx.Metastore, *cfg) }); err != nil {
			return nil, err
		}
	}
	if cfg.Files() {
		go func() {
			tick := time.NewTicker(cfg.RefreshPeriod)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					if err := a.reload(*cfg); err != nil {
						log.WithError(err).Error("access blocked: security reload failed")
					}
				}
			}
		}()
	}
	return svc, nil
}

func (a *accessController) reload(cfg config.SecurityConfig) error {
	f, err := security.LoadWithAdmin(cfg, a.fileAdmin)
	a.mu <- struct{}{}
	defer a.mu.Unlock()
	a.invalid = err != nil
	if err == nil && (a.files == nil || a.files.Revision != f.Revision) {
		log.WithField("revision", f.Revision).Info("security rules loaded")
	}
	if err != nil {
		clear(a.sessions)
	} else if cfg.Identities.Mode == "file" {
		for k, v := range a.sessions {
			u := f.Users[v.user]
			if u == nil || u.Enabled != nil && !*u.Enabled || v.credential != sha256.Sum256([]byte(u.Hash)) {
				delete(a.sessions, k)
			}
		}
	}
	a.files = f
	return err
}

func (m *MetaDBService) protected() bool {
	return m.Mdb != nil && m.Mdb.Config != nil && m.Mdb.Config.Security != nil
}

func (m *MetaDBService) authorize(ctx context.Context) (*security.Session, error) {
	unavailable := status.Error(codes.Unavailable, "security not ready")
	if m.access == nil || m.access.invalid || m.Mdb.Config.Replication.Role == config.Slave {
		return nil, unavailable
	}
	cfg := m.Mdb.Config.Security
	var c *security.Catalog
	if err := m.Mdb.WithStorageRequest(ctx, false, func(tx *db.MetagraphDb) error { var err error; c, err = security.Read(tx.Metastore); return err }); err != nil || c == nil {
		return nil, unavailable
	}
	i := c.Identities
	if cfg.Identities.Mode == "file" {
		i = m.access.files.Identities
	}
	invalid := status.Error(codes.Unauthenticated, "invalid credentials")
	v := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(v) != 1 {
		return nil, invalid
	}
	kind, raw, _ := strings.Cut(v[0], " ")
	switch kind {
	case "Basic":
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, invalid
		}
		raw = string(b)
	case "Bearer":
	default:
		return nil, invalid
	}
	name, secret, pair := strings.Cut(raw, ":")
	sessionAuth := kind == "Bearer" && !pair
	if sessionAuth {
		token := sha256.Sum256([]byte(raw))
		item, ok := m.access.sessions[token]
		u := i.Users[item.user]
		if !ok || u == nil || u.Enabled != nil && !*u.Enabled || !item.expires.After(time.Now()) || item.credential != sha256.Sum256([]byte(u.Hash)) {
			delete(m.access.sessions, token)
			return nil, invalid
		}
		name = item.user
	}
	u := i.Users[name]
	if u == nil || !sessionAuth && ((u.Kind == "service") != (kind == "Bearer") || !u.Verify(secret)) {
		log.Warn("authentication rejected")
		return nil, invalid
	}
	domain := u.DefaultDomain
	if domain == "" {
		domain = "public"
	}
	d := metadata.ValueFromIncomingContext(ctx, "metagraph-domain")
	if len(d) > 1 {
		return nil, status.Error(codes.InvalidArgument, "multiple domains")
	}
	if len(d) == 1 {
		domain = strings.ToLower(d[0])
	}
	s := &security.Session{User: name, Domain: domain, Roles: i.Effective(u), Catalog: c, Mode: cfg.AccessControl.Mode, Files: m.access.files}
	if cfg.Identities.Mode == "file" {
		s.FileAdmin = &cfg.BootstrapUser
		if m.access.fileAdmin != nil {
			s.FileAdmin = &m.access.fileAdmin.Name
		}
	}
	if !c.Domains[domain] || !s.Can("domain", domain, "usage") {
		return nil, status.Error(codes.PermissionDenied, "domain unavailable")
	}
	return s, nil
}

func (m *MetaDBService) Query(ctx context.Context, r *pb.QueryRequest) (res *pb.QueryResponse, err error) {
	if !m.protected() {
		return m.query(ctx, r)
	}
	if m.access == nil {
		return nil, status.Error(codes.Unavailable, "security not initialized")
	}
	ctx, cancel := context.WithTimeout(ctx, m.queryLimits().Timeout())
	defer cancel()
	if err := m.access.mu.LockContext(ctx); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	defer m.access.mu.Unlock()
	s, err := m.authorize(ctx)
	if err != nil {
		return nil, err
	}
	ctx = security.WithSession(ctx, s)
	defer func() {
		if errors.Is(err, security.Denied) {
			err = status.Error(codes.PermissionDenied, "access denied")
		}
		log.WithFields(log.Fields{"user": s.User, "domain": s.Domain, "result": status.Code(err), "mode": s.Mode}).Info("authorized query")
	}()
	if r == nil {
		return nil, status.Error(codes.InvalidArgument, "missing request")
	}
	if len(r.GetText()) > m.queryLimits().TextMaxBytes {
		return nil, status.Error(codes.ResourceExhausted, "query too large")
	}
	if out, handled, err := m.control(ctx, s, r); handled {
		return out, err
	}
	return m.query(ctx, r)
}
