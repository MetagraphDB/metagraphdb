package replication

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"metagraph-db/lib/storage"
)

// ServeStatus exposes only a single atomic observation per local connection.
// A private parent directory protects the socket even before chmod.
func ServeStatus(path string, r *storage.Replication) (func(), error) {
	if path == "" {
		return func() {}, nil
	}
	if r == nil || !filepath.IsAbs(path) {
		return nil, errors.New("status_socket requires replication and an absolute path")
	}
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return nil, errors.New("status_socket requires a private directory (0700)")
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		l.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			pos, ready := r.Status()
			c.SetWriteDeadline(time.Now().Add(time.Second))
			_ = json.NewEncoder(c).Encode(struct {
				storage.Position
				Role       string
				Ready      bool
				ObservedAt time.Time
			}{pos, r.Role(), ready, time.Now().UTC()})
			c.Close()
		}
	}()
	return func() { l.Close(); <-done }, nil
}
