![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the example](docs/payment.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

**A network digital twin.** A city has two providers. How can a single bridge repair take both links offline? Expand the two edges to trace the cables. Both routes cross the same bridge.

[Find cities at risk](docs/systems/twin.md#english) · [Check the entire backbone](docs/systems/backbone.md#english)

These are just a few applications. Teal marks what two graphs share. Pick a question to explore the model, sample data and queries.

| [![Pump A and Pump B share Motor M-0042](docs/brand/card-mdm.en.png)](docs/systems/mdm.md#english)<br>**[Master data](docs/systems/mdm.md#english)**<br>Which pump designs need a review if the supplier discontinues this motor? | [![Employee and Service share Reader role](docs/brand/card-access.en.png)](docs/systems/access.md#english)<br>**[Access management](docs/systems/access.md#english)**<br>You revoked a direct grant. Why can the employee still read the log? |
| --- | --- |
| [![Guide and Curator share Attribution](docs/brand/card-knowledge.en.png)](docs/systems/knowledge.md#english)<br>**[AI knowledge graph](docs/systems/knowledge.md#english)**<br>The museum corrected an artist’s name. Which AI contexts rely on the old attribution? | [![orders and pay share runtime:17](docs/brand/card-release.png)](docs/systems/release.md#english)<br>**[Release management](docs/systems/release.md#english)**<br>A base image was recalled. Which services need a rebuild and where are they running? |
| [![West flyway and Central flyway share River delta](docs/brand/card-biology.en.png)](docs/systems/biology.md#english)<br>**[Bird migration](docs/systems/biology.md#english)**<br>Which flyways share a stopover in the delta across two seasons of tracking? | [![Research and Design share Mira](docs/brand/card-social.en.png)](docs/systems/social.md#english)<br>**[Social network analysis](docs/systems/social.md#english)**<br>Which project still has a recorded exchange if you filter out Mira’s messages? |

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
