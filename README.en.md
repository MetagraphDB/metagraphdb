![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own**, called a [fragment](docs/model.md). Fragments can nest and share nodes and edges.

[Run the demo](#quick-start) · [MDB Query](#mdb-query) · [Docs in Russian](docs/README.md) · [Models](docs/systems/README.en.md) · [Русский](README.md)

## What happens inside a payment?

<p align="center">
  <img src="docs/brand/shop.en.png" width="620" alt="The shop graph. The Orders node contains a queue and an order database that updates the shared stock node. The 84 ms payment edge contains a 41 ms verification call. Both calls reach the same bank.">
</p>

The shop graph contains two nested fragments. Inside the **Orders node**, the database syncs with the same stock system that the catalog queries. Inside the **payment edge**, the verification service calls the same bank as Billing.

## Workspace

Run `FROM METAGRAPH AS x RETURN x` in [Workspace](docs/workspace.md) on the [demo database](#quick-start). The demo uses Russian labels. Expand the shop (`Магазин`), then the orders node (`Заказы`) and the payment edge (`платёж`). Solid outlines mark expanded nodes and dashed outlines mark expanded edges.

![Workspace showing the shop graph with Orders and payment expanded. Stock and Bank each appear once.](docs/workspace.png)

## MDB Query

**How long did card verification take?** Find the payment edge and read the edges in its fragment.

```text
FROM EDGE AS payment
WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step
  IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

**Which fragments contain the bank?** Start at the shared bank node (`Банк`) and look up the owners of both fragments.

```text
FROM NODE AS bank
WHERE bank.name = 'Банк'
MATCH FRAGMENT f CONTAINING bank DIRECTLY
RETURN f._owner AS owner,
       bank._id AS bank_id
```

Both rows have the same `bank_id`. One `owner` is the shop node and the other is the payment edge.

[MDB Query reference](docs/query.md) · [Fragment membership and nesting](docs/fragments.md) · [11 short examples](docs/examples/README.md#english)

## Quick start

With Git and Go 1.22.9 installed, start the demo server with the [shop graph](cmd/workspace/demo/demo.mdb) preloaded.

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo
```

In a second terminal, start Workspace from the `metagraphdb` directory.

```bash
go run ./cmd/workspace -connection localhost:8011
```

Open [localhost:3000](http://localhost:3000). Run the [queries](#mdb-query) one at a time with `Ctrl+Enter`. Restarting the demo server resets the graph.

[Start your own database](docs/getting-started.md) · [Docker](docs/getting-started.md#docker) · [Server configuration](docs/configuration.md)

## Features

[Node and edge types](docs/query-types.md) define property requirements. [Domains and roles](docs/domain-rbac.md) control who can see and modify data.

A [`WRITE`](docs/write.md) block applies changes in one [transaction](docs/transactions.md). The server persists data in [Pebble](docs/operations.md) and supports [asynchronous replication](docs/replication.md).

Applications can run the same queries as Workspace through the [gRPC API v2](docs/grpc.md) and pass values as [parameters](docs/query-parameters.md).

## What can you build with MetagraphDB?

Explore a few use cases in the [model catalog](docs/systems/README.en.md). Each model includes a diagram, sample data and queries.

[Master data](docs/systems/mdm.md#english) · [Access management](docs/systems/access.md#english) · [AI knowledge graphs](docs/systems/knowledge.md#english) · [Release management](docs/systems/release.md#english) · [Bird migration](docs/systems/biology.md#english) · [Social networks](docs/systems/social.md#english) · [Network digital twins](docs/systems/twin.md#english)

## Contributing

[How to contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
