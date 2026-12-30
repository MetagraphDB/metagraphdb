// Command workspace serves the MetagraphDB UI and a local gRPC gateway.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"metagraph-db/lib/config"
)

//go:embed web/*
var files embed.FS

func main() {
	port := flag.Int("port", 3000, "Workspace HTTP port")
	host := flag.String("host", "127.0.0.1", "Workspace HTTP bind address")
	readOnly := flag.Bool("read-only", false, "prohibit mutations for all Workspace connections")
	connection := os.Getenv("MDB_WORKSPACE_CONNECTION")
	flag.StringVar(&connection, "connection", connection, "initial gRPC connection string (default localhost and system.port)")
	flag.StringVar(&connection, "grpc", connection, "alias for -connection")
	flag.Parse()
	if connection == "" {
		// Use the same config.yaml, environment and fallback as cmd/main.go.
		cfg, err := config.LoadConfig("")
		if err != nil {
			log.Fatal(err)
		}
		connection = net.JoinHostPort("localhost", strconv.Itoa(cfg.System.Port))
	}
	target, err := parseConnection(connection)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(net.JoinHostPort(*host, strconv.Itoa(*port)), target, *readOnly); err != nil {
		log.Fatal(err)
	}
}

func routes(addr, target string, readOnly bool) http.Handler {
	ui, err := fs.Sub(files, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"connection": target, "readOnly": readOnly, "tls": os.Getenv("MDB_WORKSPACE_TLS") == "true"})
	})
	mux.HandleFunc("POST /connect", gateway(target, true, readOnly))
	mux.HandleFunc("POST /query", gateway(target, false, readOnly))
	_, port, _ := net.SplitHostPort(addr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Limit the gateway to the configured HTTP host and local browser aliases.
		if r.Host != addr && r.Host != "localhost:"+port && r.Host != "127.0.0.1:"+port {
			http.Error(w, "Откройте адрес сервиса Workspace", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/tab.html" {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		} else {
			w.Header().Set("X-Frame-Options", "DENY")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func run(addr, target string, readOnly bool) error {
	server := http.Server{Addr: addr, Handler: routes(addr, target, readOnly), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("MetagraphDB Workspace  http://%s  gRPC %s", addr, target)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(timeout); err != nil {
			server.Close()
		}
	}()
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		<-closed
		return nil
	}
	return err
}
