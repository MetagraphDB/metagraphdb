package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
)

const prefix = "$argon2id$v=19$m=65536,t=3,p=1$"

func passwordParts(hash string) ([]byte, []byte, bool) {
	raw, ok := strings.CutPrefix(hash, prefix)
	if !ok {
		return nil, nil, false
	}
	a, b, ok := strings.Cut(raw, "$")
	salt, e1 := base64.RawStdEncoding.DecodeString(a)
	key, e2 := base64.RawStdEncoding.DecodeString(b)
	return salt, key, ok && e1 == nil && e2 == nil && len(salt) == 16 && len(key) == 32
}

func validHash(kind, hash string) bool {
	if kind == "service" {
		v, err := hex.DecodeString(hash)
		return err == nil && len(v) == 32
	}
	_, _, ok := passwordParts(hash)
	return ok
}

func Hash(kind, secret string) (string, error) {
	if secret == "" {
		return "", errors.New("empty credential")
	}
	if kind == "service" {
		if len(secret) < 32 {
			return "", errors.New("short service token")
		}
		k := sha256.Sum256([]byte(secret))
		return hex.EncodeToString(k[:]), nil
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return prefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(secret), salt, 3, 65536, 1, 32)), nil
}

func (u *User) Verify(secret string) bool {
	if u == nil || secret == "" || u.Enabled != nil && !*u.Enabled {
		return false
	}
	if u.Kind == "service" {
		k := sha256.Sum256([]byte(secret))
		v, _ := hex.DecodeString(u.Hash)
		return subtle.ConstantTimeCompare(k[:], v) == 1
	}
	salt, key, ok := passwordParts(u.Hash)
	return ok && subtle.ConstantTimeCompare(key, argon2.IDKey([]byte(secret), salt, 3, 65536, 1, 32)) == 1
}
