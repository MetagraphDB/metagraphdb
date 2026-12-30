![MetagraphDB](docs/brand/header.png)

# MetagraphDB 6.0.0

MetagraphDB stores graphs inside nodes and directed edges. For example, a payment connects a billing service to a bank. Inside that edge you can model card verification and measure how long it takes. Both levels share the same bank node.

[Deploy with Docker](#docker-compose) · [MDB Query 0.13](#mdb-query) · [Documentation](docs/README.en.md) · [Release notes](docs/release-6.0.0.en.md) · [Русский](README.md)

> **Upgrading from 5.x?** [Test recovery from backup](docs/upgrade-6.en.md) first. Once the first `UNIQUE` index is built, a 5.x server cannot open the data directory.

## Docker Compose

Docker Compose pulls `daniknik/metagraph_db:6.0.0` and `daniknik/metagraph_workspace:6.0.0` from Docker Hub. On a Linux x86-64 host, install Docker Engine with Compose v2, curl, sh and OpenSSL 1.1.1 or later. Run these commands once in a new directory. The two configuration files are pinned to one revision. The database starts empty and stores data in a named volume.

```sh
mkdir -m 700 metagraphdb && cd metagraphdb &&
mkdir deploy &&
base=https://raw.githubusercontent.com/MetagraphDB/metagraphdb/0786a8281d94b58f6abd8144b13ef1ea8acdb3c6 &&
curl -fsSL "$base/compose.yaml" -o compose.yaml &&
curl -fsSL "$base/deploy/init.sh" -o deploy/init.sh &&
docker compose pull &&
sh deploy/init.sh &&
docker compose up -d --wait &&
docker compose ps
```

1. Open [Workspace](http://localhost:3000/?lang=en) on the host or through an SSH tunnel. Select **Sign in…** for `metagraphdb:8000`. Leave TLS enabled.
2. Sign in as `admin` in the `public` domain with the password in `.metagraphdb/admin-password`. Save it in a password manager. Give your application a [separate account](docs/domain-rules.en.md).
3. Run `SHOW CURRENT USER` in the editor. Expect `admin`. Then run the following query with **Ctrl+Enter**.

```text
FROM NODE AS n RETURN COUNT(*) AS nodes
```

A new volume returns `nodes = 0`. Use `docker compose up -d` to restart the deployment. Reuse the existing keys. Running `docker compose down -v` deletes the data.

The server accepts gRPC within the Docker network. Workspace serves HTTP only on `127.0.0.1:3000`. Configure HTTPS and access controls before allowing external access. See [connections and maintenance](docs/getting-started.en.md) and [backups](docs/operations.en.md#backup-and-recovery).

## MDB Query

Parentheses identify nodes and brackets identify edges. Use `>>` to list members and `<<` to find owners. This query returns the operations inside each payment.

```text
FROM EDGE AS payment WHERE payment.name = 'payment'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

An empty graph returns no rows. In the [payment model](docs/payment.en.md), verification takes 41 ms out of 84 ms. Run write examples in a [separate database](docs/getting-started.en.md#fresh-database).

| Task | Pattern |
| --- | --- |
| Find edges that contain the bank | `MATCH (bank) << [payment]` |
| Find nodes one to three levels down | `MATCH [payment] >>{1,3} (n) WITH DEPTH AS d` |
| Retrieve both endpoints | `MATCH (a)-[payment]->(b)` |

[Write and move members](docs/nesting.en.md) · [Data model](docs/model.en.md) · [Workspace](docs/workspace.en.md)

## Writes, access and replication

| Task | What to check |
| --- | --- |
| [Import by key](docs/property-keys.en.md) | `MERGE` looks up a record by key. `UNIQUE` prevents duplicates across concurrent writes. The index can also speed up equality filters in `WHERE`. |
| [Read consistent data](docs/transactions.en.md) | Each query uses one snapshot. During log sync, readers see the previous snapshot. The server acknowledges writes after publishing the whole group. |
| [Read from a replica](docs/replication.en.md) | Replication is asynchronous. Pass `metagraph-min-position` to wait for a write. With RBAC enabled, use the primary. |
| [Set permissions](docs/domain-rules.en.md) | Check object visibility and `EXPAND` on each owner along the path. |
| [Connect an application](docs/grpc.en.md) | Call `Metadata` and check for gRPC API v2 and MDB Query 0.13. Pass values as [parameters](docs/query-parameters.en.md). |

[Language reference](docs/query.en.md) · [Node and edge types](docs/query-types.en.md) · [11 examples](docs/examples/README.en.md) · [Application models](docs/systems/README.en.md)

## Contributing

[How to contribute](CONTRIBUTING.en.md) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-6.0.0.en.md) · [Apache 2.0](LICENSE)
