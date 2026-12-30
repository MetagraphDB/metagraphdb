package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"metagraph-db/lib/config"
)

func TestLogLifetime(t *testing.T) {
	file := filepath.Join(t.TempDir(), "server.log")
	for _, word := range []string{"first", "second"} {
		closeLog, err := setupLogging(&config.Config{Logging: config.LoggingConfig{Level: "info", Path: file}})
		if err != nil {
			t.Fatal(err)
		}
		log.Info(word)
		if err = closeLog(); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "first") || !strings.Contains(string(b), "second") {
		t.Fatalf("%q, %v", b, err)
	}
}

type pausedServer struct {
	finished chan struct{}
	forced   bool
}

func (s *pausedServer) GracefulStop() { <-s.finished }
func (s *pausedServer) Stop()         { s.forced = true; close(s.finished) }
func TestDrain(t *testing.T) {
	s := &pausedServer{finished: make(chan struct{})}
	drain(s, time.Millisecond)
	if !s.forced {
		t.Fatal("stalled RPC left alive")
	}
	s = &pausedServer{finished: make(chan struct{})}
	close(s.finished)
	drain(s, time.Hour)
	if s.forced {
		t.Fatal("unnecessary force")
	}
}
