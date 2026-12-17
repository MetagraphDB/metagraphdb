![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the example](docs/payment.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

These six models are a starting point. Open any diagram to try two queries on sample data.

<table>
  <tr>
    <td width="33%" valign="top">
      <a href="docs/systems/release.md"><img src="docs/brand/release.png" alt="Release management"><br><strong>Release management</strong></a><br>
      Which check is blocking the orders deployment?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/knowledge.md"><img src="docs/brand/knowledge.png" alt="AI knowledge graph"><br><strong>AI knowledge graph</strong></a><br>
      Which answers still cite a retired policy?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/mdm.md"><img src="docs/brand/mdm.png" alt="Master data"><br><strong>Master data</strong></a><br>
      How do two customers use the same address in CRM and ERP?
    </td>
  </tr>
  <tr>
    <td width="33%" valign="top">
      <a href="docs/systems/twin.md"><img src="docs/brand/twin.png" alt="Digital twins"><br><strong>Digital twins</strong></a><br>
      Which circuits depend on the same pump seal?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/biology.md"><img src="docs/brand/biology.png" alt="Biological networks"><br><strong>Biological networks</strong></a><br>
      Where did researchers see bee B7 visit clover?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/social.md"><img src="docs/brand/social.png" alt="Social networks"><br><strong>Social networks</strong></a><br>
      Which project still connects the teams without Mira?
    </td>
  </tr>
</table>

[Run in Workspace](docs/payment.md#english) · [Short MDB Query examples](docs/examples/README.md#english)

## What happens inside a payment?

On the shop’s service map, a single payment edge connects the payment service to the bank. The demo assigns 84 ms to that edge. Which calls does it contain, and how long do they take?

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

The [built-in demo](docs/payment.md#english) returns one row. The Russian labels match the sample data.

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

The verification service calls the same bank inside the payment. Both durations come from the sample data. [Start at the bank](docs/payment.md#reverse) to see how one node belongs to both graphs.

## Workspace

Use the [query editor](docs/workspace.md) to explore results as a graph or table. Expand a node or edge to inspect its fragment. Select an object to see its properties, relationships and memberships.

![Workspace showing the built-in shop demo with an expanded service and payment edge](docs/workspace.png)

## How MetagraphDB works

**Data model.** In a [metagraph](docs/model.md), nodes and directed edges can own graphs called fragments. The bank belongs to both the shop and the payment fragment, with the same ID in each.

**Queries.** [MDB Query 0.12](docs/query.md) lets you [traverse edges](docs/paths.md), filter by [fragment membership](docs/fragments.md) and [group results](docs/query-aggregation.md). Use [PROFILE](docs/query-profile.md) to inspect the work a read performs. A single [query](docs/query-paths.md) can also find a shortest path between two nodes.

**Types and access.** The [catalog](docs/query-catalog.md) defines [types](docs/query-types.md) and constraints for [properties](docs/attribute-types.md) such as latency. [Domains and roles](docs/domain-rbac.md) determine who can read or change the service map.

**Transactions and storage.** A single [transaction](docs/transactions.md) can update a service and its dependencies together. The leader syncs its local [Pebble](docs/operations.md) log before acknowledging a write. [Replication](docs/replication.md) is asynchronous, so a manual failover to a lagging replica can lose acknowledged writes. With role-based access enabled, direct client requests to the leader.

**Application access.** Applications run the same queries as Workspace through [gRPC API v2](docs/grpc.md). Replace `'платёж'` with `$name` to pass the operation name as a [parameter](docs/query-parameters.md). In Workspace, enter `{"name":{"stringValue":"платёж"}}` in the «Параметры» field.

[Build from source](docs/getting-started.md) · [Contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
