// Command demo runs an optional, isolated MetagraphDB server for the Workspace examples.
package main

import (
	"context"
	"embed"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb"
	"metagraph-db/service/metadb/pb"
)

//go:embed demo.mdb demo.en.mdb
var seeds embed.FS

func main() {
	port := flag.String("port", "8011", "local gRPC port for the temporary database")
	lang := flag.String("lang", "ru", "language of shop demo data (ru or en)")
	flag.Parse()
	var file string
	switch *lang {
	case "ru":
		file = "demo.mdb"
	case "en":
		file = "demo.en.mdb"
	default:
		log.Fatal("-lang must be ru or en")
	}
	seed, err := seeds.ReadFile(file)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(*port, string(seed)); err != nil {
		log.Fatal(err)
	}
}

func run(port, seed string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	dir, err := os.MkdirTemp("", "mdb-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: dir, PebbleLayout: "blocks", MachineID: 1}})
	if err != nil {
		return err
	}
	defer db.Close()
	service := &metadb.MetaDBService{Mdb: db}
	if _, err := service.Query(context.Background(), &pb.QueryRequest{Text: seed}); err != nil {
		return err
	}
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, service)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); server.Stop() }()
	log.Printf("Workspace demo gRPC  %s", listener.Addr())
	return server.Serve(listener)
}
