![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own**, called a [fragment](docs/model.md). Fragments can nest and share nodes and edges.

[Run the demo](#quick-start) · [MDB Query](#mdb-query) · [Docs in Russian](docs/README.md) · [Models](docs/systems/README.en.md) · [Русский](README.md)

## Two paths from the API to the bank

<p align="center">
  <img src="docs/brand/shop.en.png" width="560" alt="One path runs from the API through Orders and Billing to the bank. The other enters the queue and database inside Orders, crosses the audit edge to Verification inside the payment edge, and reaches the same bank. The shop and Orders share the stock node.">
</p>

The API sends data directly to the queue inside the **Orders** node. The **audit** edge links the orders database to the verification service inside the **payment** edge. Both paths reach the same **Bank** node.

## Workspace

Run `FROM METAGRAPH AS x RETURN x` in [Workspace](docs/workspace.md) on the [demo database](#quick-start). The demo uses Russian labels. Expand the shop (`Магазин`), then the orders node (`Заказы`) and the payment edge (`платёж`).

![Workspace showing the shop graph with Orders and payment expanded. Stock and Bank each appear once.](docs/workspace.png)

## MDB Query

**Path search.** A single `MATCH` finds both paths by following directed edges across fragment boundaries.

```text
FROM NODE AS api WHERE api.name = 'API'
MATCH p = ACYCLIC (api)-->{1,4}(bank)
WHERE bank.name = 'Банк'
RETURN LENGTH(p) AS hops,
       MAP(id IN NODES(p) | NODE(id).name) AS route
ORDER BY hops
```

| hops | route |
| ---: | --- |
| 3 | API → Заказы → Оплата → Банк |
| 4 | API → Очередь → Заказы БД → Проверка → Банк |

**How long did card verification take?**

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

[Which fragments contain the bank?](docs/payment.md#reverse) · [MDB Query reference](docs/query.md) · [Fragment membership and nesting](docs/fragments.md) · [11 short examples](docs/examples/README.md#english)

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
