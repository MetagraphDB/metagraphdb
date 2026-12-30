![MetagraphDB](docs/brand/header.png)

# MetagraphDB 6.0.0

MetagraphDB stores graphs inside nodes and directed edges. For example, a payment connects a billing service to a bank. Inside that edge you can model card verification and measure how long it takes. Both levels share the same bank node.

[Quick start](#quick-start) · [MDB Query 0.13](#mdb-query) · [Documentation](docs/README.en.md) · [Release notes](docs/release-6.0.0.en.md) · [Русский](README.md)

> **Upgrading from 5.x?** [Test recovery from backup](docs/upgrade-6.en.md) first. Once the first `UNIQUE` index is built, a 5.x server cannot open the data directory.

## Quick start

With Git and Go 1.22.9 installed, start the demo server with the [shop graph](cmd/workspace/demo/demo.en.mdb) preloaded.

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo -lang en
```

In a second terminal, start Workspace from the `metagraphdb` directory.

```bash
go run ./cmd/workspace -connection 127.0.0.1:8011
```

Open [localhost:3000](http://localhost:3000/?lang=en). Run the [queries](#mdb-query) one at a time with `Ctrl+Enter`. Restarting the demo server resets the graph.

[Start your own database](docs/getting-started.en.md) · [Docker](docs/getting-started.en.md#docker) · [Server configuration](docs/configuration.en.md)

## MDB Query

Run these queries in the shop database. Parentheses identify nodes and brackets identify edges.

| Goal | Pattern | Meaning |
| --- | --- | --- |
| Find members | `[payment] >> [step]` | An edge inside the payment |
| Find owners | `(bank) << [payment]` | Edges that contain the bank |
| Find neighbors | `(a)-[e]->(b)` | A connection between two nodes |

### What the payment contains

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

### Which edge contains the bank

```text
FROM NODE AS bank WHERE bank.name = 'Bank'
MATCH (bank) << [payment]
RETURN payment.name AS operation
```

Expect one row with `operation = payment`. Change `[payment]` to `(payment)` to see the owner node, Shop. Bank is also an endpoint of the payment edge. You define the connection and the membership independently.

### Two paths from the API to the bank

<p align="center">
  <img src="docs/brand/shop.en.png" width="560" alt="One path runs from the API through Orders and Billing to the bank. The other enters the queue and database inside Orders, crosses the audit edge to Verification inside the payment edge, and reaches the same bank. The shop and Orders share the stock node.">
</p>

Follow directed edges to find both paths, including the audit edge from the orders database to verification inside the payment.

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

## Create an edge inside another edge

Run this block once in the sample database. It creates a packing step inside a delivery and a `Packed` event inside that step.

```text
WRITE {
  CREATE NODE AS store SET name = 'Warehouse';
  CREATE NODE AS buyer SET name = 'Buyer';
  CREATE EDGE FROM store TO buyer AS delivery SET name = 'Delivery';
  CREATE EDGE FROM store TO buyer IN delivery AS pack SET name = 'Pack';
  CREATE NODE IN pack AS event SET name = 'Packed';
  RETURN event._id AS eventId
}
```

Save the returned `eventId`. The next query goes up one or two levels from the event to its owners.

```text
FROM NODE AS event WHERE event.name = 'Packed'
MATCH (event) <<{1,2} [owner] WITH DEPTH AS d
RETURN owner.name AS operation, d AS depth
ORDER BY depth
```

| operation | depth |
| --- | ---: |
| Pack | 1 |
| Delivery | 2 |

Try [moving a node between levels](docs/nesting.en.md) in a separate empty database. Use [fragments](docs/fragments.en.md) to compare member sets or count distinct paths to the same internal graph.

## Workspace

Open the [demo database](#quick-start) in [Workspace](docs/workspace.en.md) and run `FROM METAGRAPH AS x RETURN x`. Select **Intersections** to see why Stock belongs to both Shop and Orders. Use **Graph view** to switch between rectangular and circular fragments.

Open connections and domains in separate tabs. Choose **Read-only** in a connection’s context menu to protect its tabs. A lock marks each protected tab. Select rows in the table to graph just those results.

![Workspace showing the shop graph with Orders and payment expanded. Stock and Bank each appear once.](docs/workspace.en.png)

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
