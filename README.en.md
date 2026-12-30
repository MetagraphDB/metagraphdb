![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own**, called a [fragment](docs/model.en.md). Fragments can nest and share nodes and edges.

[Run the demo](#quick-start) · [MDB Query](#mdb-query) · [Documentation](docs/README.en.md) · [Models](docs/systems/README.en.md) · [Русский](README.md)

## Two paths from the API to the bank

<p align="center">
  <img src="docs/brand/shop.en.png" width="560" alt="One path runs from the API through Orders and Billing to the bank. The other enters the queue and database inside Orders, crosses the audit edge to Verification inside the payment edge, and reaches the same bank. The shop and Orders share the stock node.">
</p>

The API sends data directly to the queue inside the **Orders** node. The **audit** edge links the orders database to the verification service inside the **payment** edge. Both paths reach the same **Bank** node.

## Workspace

Open the [demo database](#quick-start) in [Workspace](docs/workspace.en.md) and run `FROM METAGRAPH AS x RETURN x`. Select **Intersections** to see why Stock belongs to both Shop and Orders. Use **Graph view** to switch between rectangular and circular fragments.

Open connections and domains in separate tabs. Choose **Read-only** in a connection’s context menu to protect its tabs. A lock marks each protected tab. Select rows in the table to graph just those results.

![Workspace showing the shop graph with Orders and payment expanded. Stock and Bank each appear once.](docs/workspace.en.png)

## MDB Query

**Path search.** A single `MATCH` finds both paths by following directed edges across fragment boundaries.

```text
FROM NODE AS api WHERE api.name = 'API'
MATCH p = ACYCLIC (api)-->{1,4}(bank)
WHERE bank.name = 'Bank'
RETURN LENGTH(p) AS hops,
       MAP(id IN NODES(p) | NODE(id).name) AS route
ORDER BY hops
```

| hops | route |
| ---: | --- |
| 3 | API → Orders → Billing → Bank |
| 4 | API → Queue → Orders DB → Verification → Bank |

**How long did card verification take?**

```text
FROM EDGE AS payment
WHERE payment.name = 'payment'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | verify | 41 |

[Which fragments contain the bank?](docs/payment.en.md#bank-membership) · [Nested nodes and edges](docs/nesting.en.md) · [MDB Query reference](docs/query.en.md) · [Fragment membership and nesting](docs/fragments.en.md) · [11 short examples](docs/examples/README.en.md)

## Quick start

With Git and Go 1.22.9 installed, start the demo server with the [shop graph](cmd/workspace/demo/demo.en.mdb) preloaded.

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo -lang en
```

In a second terminal, start Workspace from the `metagraphdb` directory.

```bash
go run ./cmd/workspace -connection localhost:8011
```

Open [localhost:3000](http://localhost:3000/?lang=en). Run the [queries](#mdb-query) one at a time with `Ctrl+Enter`. Restarting the demo server resets the graph.

[Start your own database](docs/getting-started.en.md) · [Docker](docs/getting-started.en.md#docker) · [Server configuration](docs/configuration.en.md)

## Features

[Node and edge types](docs/query-types.en.md) define property requirements. [Domains and roles](docs/domain-rbac.en.md) control who can see and modify data.

A [`WRITE`](docs/write.en.md) block applies changes in one [transaction](docs/transactions.en.md). The server persists data in [Pebble](docs/operations.en.md) and supports [asynchronous replication](docs/replication.en.md).

Applications can run the same queries as Workspace through the [gRPC API v2](docs/grpc.en.md) and pass values as [parameters](docs/query-parameters.en.md).

## What can you build with MetagraphDB?

Explore a few use cases in the [model catalog](docs/systems/README.en.md). Each model includes a diagram, sample data and queries.

[Master data](docs/systems/mdm.en.md) · [Access management](docs/systems/access.en.md) · [AI knowledge graphs](docs/systems/knowledge.en.md) · [Release management](docs/systems/release.en.md) · [Bird migration](docs/systems/biology.en.md) · [Social networks](docs/systems/social.en.md) · [Network digital twins](docs/systems/twin.en.md)

## Contributing

[How to contribute](CONTRIBUTING.en.md) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-6.0.0.en.md) · [Apache 2.0](LICENSE)
