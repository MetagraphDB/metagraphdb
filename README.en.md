![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the example](docs/payment.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

**[Network digital twin](docs/systems/twin.md#english)**. Two providers serve the same city. How can work on a single bridge take both links offline? Each link is an edge containing a graph of its physical route. Expand both edges and you’ll find the same bridge node in each.

[Check the entire backbone](docs/systems/backbone.md#english) · [Models with data and queries](docs/README.md#модели-прикладных-систем)

<p align="center">
  <a href="docs/systems/mdm.md#english"><img src="docs/brand/card-mdm.en.png" width="400" alt="Master data. The pump node contains a casing, a seal and a motor. The motor contains linked PLM and ERP records with ratings of 30 and 31 kW."></a>
  <a href="docs/systems/access.md#english"><img src="docs/brand/card-access.en.png" width="400" alt="Access. The read edge contains two paths from the employee to the log, one direct and one through a team and a role."></a>
</p>

<p align="center">
  <a href="docs/systems/knowledge.md#english"><img src="docs/brand/card-knowledge.en.png" width="400" alt="Knowledge graph. The guide’s context contains an attribution edge. Inside it, the catalog cites an excerpt from volume A."></a>
  <a href="docs/systems/release.md#english"><img src="docs/brand/card-release.en.png" width="400" alt="Releases. The deployment edge from the registry to EU contains the orders build, which in turn contains a dependency on runtime:17."></a>
</p>

<p align="center">
  <a href="docs/systems/biology.md#english"><img src="docs/brand/card-biology.en.png" width="400" alt="Bird migration. Flight edges T1 and T3 contain routes from the lake to the coast and from the ridge to the marsh. Both include the same delta node."></a>
  <a href="docs/systems/social.md#english"><img src="docs/brand/card-social.en.png" width="400" alt="Social networks. The Studio and Lab nodes contain people. Mira contacts Lee in Research and Ari in Design. Sam contacts Ari only in Design."></a>
</p>

These are just a few ways to model the internal structure of objects and relationships in MetagraphDB.

## What happens inside a payment?

The shop waited 84 ms for a response. How much of that time went into card verification? [Start the demo](docs/payment.md#english) and run this query in Workspace. It finds the payment edge and reads the calls inside its fragment. The demo uses Russian labels for payment (`платёж`) and verification (`проверка`).

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

[Find every fragment containing the bank](docs/payment.md#reverse) · [11 short MDB Query examples](docs/examples/README.md#english)

## Workspace

The [built-in demo](docs/payment.md#english) shows a shop and its bank. Expand the payment edge to see the verification call inside it. Use the [query editor](docs/workspace.md) to explore results as a graph or table. Expand a node or edge to inspect its fragment. Select an object to see its properties, relationships and memberships.

![Workspace showing the built-in shop demo with an expanded service and payment edge](docs/workspace.png)

## How MetagraphDB works

**Data model.** In a [metagraph](docs/model.md), nodes and directed edges can own graphs called fragments. The bank belongs to both the shop and the payment fragment, with the same ID in each.

**Queries.** [MDB Query 0.12](docs/query.md) lets you [traverse edges](docs/paths.md), filter by [fragment membership](docs/fragments.md) and [group results](docs/query-aggregation.md). Use [PROFILE](docs/query-profile.md) to inspect the work a read performs. A single [query](docs/query-paths.md) can also find a shortest path between two nodes.

**Types and access.** The [catalog](docs/query-catalog.md) defines [types](docs/query-types.md) and constraints for [properties](docs/attribute-types.md) such as latency. [Domains and roles](docs/domain-rbac.md) determine who can read or change the service map.

**Transactions and storage.** A single [transaction](docs/transactions.md) can update a service and its dependencies together. The leader syncs its local [Pebble](docs/operations.md) log before acknowledging a write. [Replication](docs/replication.md) is asynchronous. With role-based access enabled, direct client requests to the leader.

**Application access.** Applications run the same queries as Workspace through [gRPC API v2](docs/grpc.md). Replace `'M-0042'` with `$motor_id` in the [where-used query](docs/systems/mdm.md#применяемость-комплектующих) to pass a part number as a [parameter](docs/query-parameters.md). In Workspace, enter `{"motor_id":{"stringValue":"M-0042"}}` in the «Параметры» field.

[Build from source](docs/getting-started.md) · [Contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
