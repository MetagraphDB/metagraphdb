![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the network example](docs/systems/backbone.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

[Backbone network](docs/systems/backbone.md#english) · [Manufacturing](docs/systems/mdm.md#english) · [Cloud infrastructure](docs/systems/release.md#english) · [AI assistant](docs/systems/knowledge.md#english) · [Migration atlas](docs/systems/biology.md#english) · [Research networks](docs/systems/social.md#english)

### Two carriers, one bridge

A network operator is about to disconnect every cable on a bridge for repairs. **Which cities need a temporary route?** Each of the 1,000 cities has two circuits from different carriers. The service map alone makes every city look covered.

[![Both northern circuits use the bridge. East has a backup through a tunnel.](docs/brand/twin.en.png)](docs/systems/backbone.md#english)

Each circuit is an edge. Its fragment records the cable and the crossing it uses. North (`city-0000`) loses both circuits. East (`city-0001`) keeps its tunnel route.

[Load the 2,000 circuits in Workspace](docs/systems/backbone.md#english). Start at the bridge and find every fragment that contains it. The edge that owns each fragment identifies the city and the circuit’s role. Keep cities that lose both roles.

```text
FROM NODE AS bridge WHERE bridge.access_point = 'Bridge'
MATCH FRAGMENT f CONTAINING bridge DIRECTLY
RETURN EDGE(f._owner).circuit AS city,
       COUNT(DISTINCT EDGE(f._owner).path_role) AS lost
GROUP BY city HAVING lost = 2
ORDER BY city
LIMIT 5
```

| city | lost |
| --- | ---: |
| city-0000 | 2 |
| city-0004 | 2 |
| city-0008 | 2 |
| city-0012 | 2 |
| city-0016 | 2 |

These are the first five of **250 cities** in the generated data. [Reroute their backups](docs/systems/backbone.md#english) to the rail crossing and repeat the query. The list is now empty.

[Inspect the four-city model](docs/systems/twin.md#english) · [Run the full example](docs/systems/backbone.md#english)

### Other applications

| System | What the graph captures |
| --- | --- |
| [Battery recall](docs/systems/mdm.md#english) | Shipments contain serialized packs. Packs contain references to cell lots. Trace one recalled lot to individual packs across three warehouses. |
| [Cloud deployments](docs/systems/release.md#english) | Regional deployments share service builds. Withdrawing one base image affects two builds and four live deployments. |
| [Airline knowledge base](docs/systems/knowledge.md#english) | Each assistant response holds a graph of claims and sources. When the baggage allowance drops from 23 to 20 kg, editors can locate outdated replies in three languages. |
| [Bird migration atlas](docs/systems/biology.md#english) | Flight edges contain sequences of stopovers. One shared river delta connects tracks across two flyways and multiple seasons. |
| [Research collaboration](docs/systems/social.md#english) | A paper by three institutes appears in three partner reports. The consortium counts it once while preserving all three collaborations. |

[11 short MDB Query examples](docs/examples/README.md#english) · [Start the demo](docs/payment.md#english)

## Workspace

The [built-in demo](docs/payment.md#english) shows a shop and its bank. Expand the payment edge to see the verification call inside it. Use the [query editor](docs/workspace.md) to explore results as a graph or table. Expand a node or edge to inspect its fragment. Select an object to see its properties, relationships and memberships.

![Workspace showing the built-in shop demo with an expanded service and payment edge](docs/workspace.png)

## How MetagraphDB works

**Data model.** In a [metagraph](docs/model.md), nodes and directed edges can own graphs called fragments. The bank belongs to both the shop and the payment fragment, with the same ID in each.

**Queries.** [MDB Query 0.12](docs/query.md) lets you [traverse edges](docs/paths.md), filter by [fragment membership](docs/fragments.md) and [group results](docs/query-aggregation.md). Use [PROFILE](docs/query-profile.md) to inspect the work a read performs. A single [query](docs/query-paths.md) can also find a shortest path between two nodes.

**Types and access.** The [catalog](docs/query-catalog.md) defines [types](docs/query-types.md) and constraints for [properties](docs/attribute-types.md) such as latency. [Domains and roles](docs/domain-rbac.md) determine who can read or change the service map.

**Transactions and storage.** A single [transaction](docs/transactions.md) can update a service and its dependencies together. The leader syncs its local [Pebble](docs/operations.md) log before acknowledging a write. [Replication](docs/replication.md) is asynchronous, so a manual failover to a lagging replica can lose acknowledged writes. With role-based access enabled, direct client requests to the leader.

**Application access.** Applications run the same queries as Workspace through [gRPC API v2](docs/grpc.md). Replace `'Bridge'` with `$name` in the network query to pass the crossing name as a [parameter](docs/query-parameters.md). In Workspace, enter `{"name":{"stringValue":"Bridge"}}` in the «Параметры» field.

[Build from source](docs/getting-started.md) · [Contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
