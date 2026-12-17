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
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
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
	target, connectionTLS, err := parseConfiguredConnection(connection)
	if err != nil {
		log.Fatal(err)
	}
	publicURL, err := parsePublicURL(os.Getenv("MDB_WORKSPACE_PUBLIC_URL"))
	if err != nil {
		log.Fatal(err)
	}
	// In local Workspace, grpc:// has historically been an alias for host:port.
	if publicURL == nil && connectionTLS == "false" {
		connectionTLS = ""
	}
	options := workspaceOptions{publicURL: publicURL, connectionTLS: connectionTLS}
	if err := run(net.JoinHostPort(*host, strconv.Itoa(*port)), target, *readOnly, options); err != nil {
		log.Fatal(err)
	}
}

func parsePublicURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("MDB_WORKSPACE_PUBLIC_URL: укажите http:// или https:// и адрес Workspace без пути")
	}
	u.Path = ""
	u.Host = strings.ToLower(u.Host)
	if u.Scheme == "http" && u.Port() == "80" || u.Scheme == "https" && u.Port() == "443" {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return u, nil
}

// An explicit scheme configures the transport for the default database.
func parseConfiguredConnection(raw string) (address, tlsMode string, err error) {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(raw, "grpc://"):
		tlsMode = "false"
		raw = strings.TrimPrefix(raw, "grpc://")
	case strings.HasPrefix(raw, "grpcs://"):
		tlsMode = "true"
		raw = strings.TrimPrefix(raw, "grpcs://")
	}
	address, err = parseTCPAddress(raw)
	return address, tlsMode, err
}

type workspaceOptions struct {
	publicURL     *url.URL
	connectionTLS string
}

func routes(addr, target string, readOnly bool, options workspaceOptions) http.Handler {
	publicURL := options.publicURL
	ui, err := fs.Sub(files, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"connection": target, "connectionTLS": options.connectionTLS, "readOnly": readOnly, "fixedConnection": publicURL != nil,
			"allowHTTPLogin": publicURL != nil && publicURL.Scheme == "http" && strings.EqualFold(r.Host, publicURL.Host),
		})
	})
	mux.HandleFunc("POST /connect", gateway(target, true, readOnly, options.connectionTLS))
	mux.HandleFunc("POST /query", gateway(target, false, readOnly, options.connectionTLS))
	_, port, _ := net.SplitHostPort(addr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicHost := publicURL != nil && strings.EqualFold(r.Host, publicURL.Host)
		if !publicHost && r.Host != addr && r.Host != "localhost:"+port && r.Host != "127.0.0.1:"+port {
			http.Error(w, "Откройте адрес сервиса Workspace", http.StatusForbidden)
			return
		}
		if publicURL != nil && r.Method == http.MethodPost {
			if origin := r.Header.Get("Origin"); publicHost && origin != "" && origin != publicURL.String() {
				http.Error(w, "Откройте адрес сервиса Workspace", http.StatusForbidden)
				return
			}
			if requested := r.Header.Get("X-MDB-Connection"); requested != "" && requested != target {
				http.Error(w, "Используйте настроенный адрес MetagraphDB", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func run(addr, target string, readOnly bool, options workspaceOptions) error {
	server := http.Server{Addr: addr, Handler: routes(addr, target, readOnly, options), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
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
