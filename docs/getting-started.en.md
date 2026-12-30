# Getting started

[Contents](README.en.md) · [Русский](getting-started.md)

Use Go 1.22.9 as specified in [go.mod](../go.mod). Run commands from the repository root. For containers, see [Docker](#docker).

> This example runs without authentication and binds gRPC to `127.0.0.1`. For [local password access](domain-rules.en.md#running-locally-without-certificates), use the separate guide. Configure TLS and RBAC before allowing [network access](operations.en.md#network-access).

**1. Build and start the server.** The repository configuration uses gRPC port `8001` and stores data in `./data/pebble`.

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
MDB_SYSTEM_HOST=127.0.0.1 ./build/out -config config.yaml
```

**2. Start Workspace** in another terminal and open [http://localhost:3000](http://localhost:3000/?lang=en). The binary includes the web interface.

```bash
./build/workspace -connection 127.0.0.1:8001
```

**3. Run a query** with Ctrl+Enter in the editor. This block creates two nodes and an edge in a single transaction.

```text
WRITE {
  CREATE NODE AS a SET a.name = 'A';
  CREATE NODE AS b SET b.name = 'B';
  CREATE EDGE FROM a TO b AS e SET e.weight = 10, e.active = true;
  RETURN a, e, b
}
```

The graph shows `A → B`. The table shows a row containing all three objects. Run a separate query to find edges with weight 10 or higher.

```text
FROM NODE AS a
MATCH (a)-[e]->(b)
WHERE e.weight >= 10
RETURN a, e, b
LIMIT 50
```

To try `>>` and `<<`, use a separate empty database. [Find and move a node inside an edge](nesting.en.md).

## Demo database

Run `go run ./cmd/workspace/demo -lang en` and connect to `localhost:8011` to try the shop example. The demo uses a temporary directory and removes it on graceful shutdown.

## Docker

Build both images from the current source. Containers communicate over gRPC on a Docker network. Only the [Workspace HTTP port](http://localhost:3000/?lang=en) is published to the host. Stop any local Workspace process on that port first.

```bash
docker build -t metagraphdb:local .
docker build -f cmd/workspace/Dockerfile -t metagraphdb-workspace:local .
docker network create mdb
docker volume create mdb-data

docker run -d --name metagraphdb --network mdb \
  -v mdb-data:/var/lib/metagraphdb metagraphdb:local

docker run -d --name workspace --network mdb \
  -p 127.0.0.1:3000:3000 \
  -e NO_PROXY=metagraphdb,localhost,127.0.0.1 \
  -e MDB_WORKSPACE_CONNECTION=metagraphdb:8000 metagraphdb-workspace:local
```

Inside the Workspace container, `localhost` refers to Workspace itself. Connect to the database by its container name `metagraphdb`. To allow host access too, add `-p 127.0.0.1:8001:8000` when creating the database container and connect from the host to `localhost:8001`.

Run `docker stop workspace metagraphdb` to stop both services. Use `docker start metagraphdb workspace` to reuse the data.

The server image sets `MDB_SYSTEM_PORT=8000` and `MDB_SYSTEM_PEBBLE_DIRPATH=/var/lib/metagraphdb`. To use your own YAML file, mount it with `-v "$PWD/config.yaml:/app/config.yaml:ro"` before the image name. The image omits the repository YAML. Environment variables retain precedence.

### Local container with password access

Use the image above and a fresh volume for RBAC. The Bash command binds the published port to the host loopback address only. Inside the container, `MDB_SYSTEM_HOST=0.0.0.0` allows forwarded traffic. Use a trusted container network.

```bash
read -rsp 'Administrator password: ' MDB_ADMIN_PASSWORD
printf '\n'
export MDB_ADMIN_PASSWORD
docker run --name mdb-local -p 127.0.0.1:8001:8000 \
  -e MDB_SYSTEM_HOST=0.0.0.0 \
  -e MDB_SECURITY_ENABLED=true -e MDB_SECURITY_TLS_ENABLED=false \
  -e MDB_ADMIN_USER=admin -e MDB_ADMIN_PASSWORD \
  -v mdb-local-data:/var/lib/metagraphdb metagraphdb:local
```

In [Workspace](workspace.en.md) on the host select `127.0.0.1:8001` and disable TLS when signing in to this local example. Docker retains environment variables in the container configuration. After catalog initialization you can recreate the container with the same volume and RBAC options and omit `-e MDB_ADMIN_PASSWORD`. File mode requires the password at every startup for an environment-defined user.

[All settings](configuration.en.md) · [Workspace](workspace.en.md) · [Verify via gRPC](grpc.en.md)
