package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/grpc"

	"metagraph-db/service/metadb/pb"
)

func TestConnectionString(t *testing.T) {
	for input, want := range map[string]string{
		"localhost:8001": "localhost:8001", " grpc://db.internal:8000 ": "db.internal:8000",
		"grpc://[::1]:8001": "[::1]:8001", "127.0.0.1:1234": "127.0.0.1:1234",
		"": "", "unix:///tmp/socket": "", "dns:///localhost:8000": "", "grpc://user:pw@host:80": "",
		"localhost": "", "localhost:0": "", "localhost:65536": "", "localhost:12/db": "", "https://host:443": "",
		"localhost:8001?foo=bar": "", "a\nb:42": "", "[localhost]:90": "", "host:abc": "",
	} {
		got, err := parseConnection(input)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q: got %q, %v; want %q", input, got, err, want)
		}
	}
}

type testDB struct {
	pb.UnimplementedMetagraphDBServer
	name  string
	calls atomic.Int32
}

func (db *testDB) Metadata(context.Context, *pb.NoOp) (*pb.MetadataResponse, error) {
	return &pb.MetadataResponse{ApiVersion: 2, QueryLanguageVersion: "0.2"}, nil
}
func (db *testDB) Query(_ context.Context, req *pb.QueryRequest) (*pb.QueryResponse, error) {
	db.calls.Add(1)
	return &pb.QueryResponse{Result: &pb.QueryResponse_Rows{Rows: &pb.QueryRows{Columns: []string{db.name, req.GraphIdFormat.String()}}}}, nil
}
func startDB(t *testing.T, db pb.MetagraphDBServer) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, db)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

const addr = "127.0.0.1:3000"
const read = "FROM NODE AS n RETURN n"

func TestWorkspaceConnections(t *testing.T) {
	a, b := &testDB{name: "first"}, &testDB{name: "second"}
	first, second := startDB(t, a), startDB(t, b)
	handler := routes(addr, first, false, workspaceOptions{})
	req := httptest.NewRequest("GET", "/config", nil)
	req.Host = "localhost:3000"
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var cfg map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &cfg); err != nil || cfg["connection"] != first {
		t.Fatal(res.Body.String())
	}
	for _, tc := range []struct{ path, target, want string }{
		{"/connect", "", "0.2"},
		{"/query", "", "first"},
		{"/connect", "grpc://" + second, "0.2"},
		{"/query", "grpc://" + second, "second"},
		{"/query", first, "first"},
		{"/query", "", "first"},
	} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(read))
		req.Host = addr
		req.Header.Set("X-MDB-Browser", "1")
		req.Header.Set("X-MDB-Connection", tc.target)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != 200 || !strings.Contains(res.Body.String(), tc.want) {
			t.Fatalf("%+v: %d %s", tc, res.Code, res.Body.String())
		}
		if tc.path == "/query" && !strings.Contains(res.Body.String(), "QUERY_GRAPH_ID_FORMAT_TEXT") {
			t.Error("expected text GraphIDs")
		}
	}
	if a.calls.Load() != 3 || b.calls.Load() != 1 {
		t.Fatal("misdirected requests")
	}
}

func TestLocalReadOnly(t *testing.T) {
	handler := routes(addr, "localhost:8000", true, workspaceOptions{})
	for _, tc := range []struct {
		path, text, host, header, target string
		want                             int
	}{
		{"/query", read, "other", "1", "", 403},
		{"/query", read, addr, "", "", 403},
		{"/connect", "", addr, "", "", 403},
		{"/connect", "", addr, "1", "unix:///tmp/data", 400},
		{"/query", read, addr, "1", "https://example.org", 400},
		{"/query", "// comment\nWRITE { CREATE NODE AS n; }", addr, "1", "", 403},
		{"/query", "FROM NODE AS n RETURN n; WRITE { CREATE NODE AS m; }", addr, "1", "", 400},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.text))
		req.Header.Set("X-MDB-Browser", tc.header)
		req.Header.Set("X-MDB-Connection", tc.target)
		req.Host = tc.host
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("%+v: got %d", tc, res.Code)
		}
	}
}

func TestWorkspaceAuthTransport(t *testing.T) {
	db := &testDB{name: "secure"}
	handler := routes(addr, startDB(t, db), false, workspaceOptions{})
	for _, tc := range []struct {
		tls  string
		want int
	}{
		{"", http.StatusBadGateway}, {"true", http.StatusBadGateway}, {"invalid", http.StatusBadRequest}, {"false", http.StatusOK},
	} {
		req := httptest.NewRequest("POST", "/query", strings.NewReader("SHOW CURRENT USER"))
		req.Host = addr
		req.Header.Set("X-MDB-Browser", "1")
		req.Header.Set("X-MDB-Authorization", "Basic example")
		req.Header.Set("X-MDB-TLS", tc.tls)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Fatalf("TLS=%q: got %d: %s", tc.tls, res.Code, res.Body.String())
		}
	}
	if db.calls.Load() != 1 {
		t.Fatal("unexpected cleartext retry")
	}
}

func TestWorkspacePublicURL(t *testing.T) {
	for _, tc := range []struct {
		address   string
		httpLogin bool
	}{
		{"http://workspace.example.org", true},
		{"https://workspace.example.org", false},
	} {
		t.Run(tc.address, func(t *testing.T) {
			publicURL, err := parsePublicURL(tc.address)
			if err != nil {
				t.Fatal(err)
			}
			target := startDB(t, &testDB{})
			handler := routes(addr, target, false, workspaceOptions{publicURL: publicURL})

			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tc.address+"/config", nil))
			var cfg map[string]any
			if err := json.Unmarshal(res.Body.Bytes(), &cfg); res.Code != 200 || err != nil ||
				cfg["allowHTTPLogin"] != tc.httpLogin || cfg["fixedConnection"] != true {
				t.Fatalf("config: %d %s", res.Code, res.Body.String())
			}

			for _, request := range []struct {
				host, origin, target string
				want                 int
			}{
				{publicURL.Host, tc.address, target, 200},
				{publicURL.Host, tc.address, "db.other:8000", 403},
				{publicURL.Host, "http://other.example.org", target, 403},
				{"other.example.org", tc.address, target, 403},
			} {
				req := httptest.NewRequest(http.MethodPost, "/connect", nil)
				req.Host = request.host
				req.Header.Set("Origin", request.origin)
				req.Header.Set("X-MDB-Browser", "1")
				req.Header.Set("X-MDB-Connection", request.target)
				res := httptest.NewRecorder()
				handler.ServeHTTP(res, req)
				if res.Code != request.want {
					t.Errorf("%+v: got %d %s", request, res.Code, res.Body.String())
				}
			}
		})
	}
}

func TestConfiguredConnectionTransport(t *testing.T) {
	target := startDB(t, &testDB{})
	for _, tc := range []struct {
		scheme, header, wantTLS string
		wantStatus              int
	}{
		{"grpc://", "true", "false", http.StatusOK},
		{"grpcs://", "false", "true", http.StatusBadGateway},
		{"", "false", "", http.StatusOK},
	} {
		address, tlsMode, err := parseConfiguredConnection(tc.scheme + target)
		if err != nil || address != target || tlsMode != tc.wantTLS {
			t.Fatalf("connection %q: %q %q %v", tc.scheme, address, tlsMode, err)
		}
		handler := routes(addr, address, false, workspaceOptions{connectionTLS: tlsMode})
		req := httptest.NewRequest(http.MethodPost, "/connect", nil)
		req.Host = addr
		req.Header.Set("X-MDB-Browser", "1")
		req.Header.Set("X-MDB-Connection", target)
		req.Header.Set("X-MDB-TLS", tc.header)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.wantStatus {
			t.Errorf("connection %q: got %d %s", tc.scheme, res.Code, res.Body.String())
		}
	}
}
