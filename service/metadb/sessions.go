package metadb

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/security"
)

type login struct {
	user       string
	expires    time.Time
	credential [32]byte
}

func (a *accessController) issue(u *security.User) (string, error) {
	now := time.Now()
	if a.sessions == nil {
		a.sessions = map[[32]byte]login{}
	}
	for key, item := range a.sessions {
		if !item.expires.After(now) {
			delete(a.sessions, key)
		}
	}
	if len(a.sessions) >= 4096 {
		return "", status.Error(codes.ResourceExhausted, "session limit")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(secret[:])
	a.sessions[sha256.Sum256([]byte(raw))] = login{u.Name, now.Add(time.Hour), sha256.Sum256([]byte(u.Hash))}
	return raw, nil
}

func (a *accessController) revoke(name string) {
	for k, t := range a.sessions {
		if t.user == name {
			delete(a.sessions, k)
		}
	}
}
