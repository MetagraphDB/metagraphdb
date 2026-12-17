![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the example](docs/payment.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

[Access management](docs/systems/access.md#english) · [Master data](docs/systems/mdm.md#english) · [AI knowledge base](docs/systems/knowledge.md#english) · [Networks](docs/systems/backbone.md#english) · [Cloud](docs/systems/release.md#english) · [Bird migration](docs/systems/biology.md#english)

### Cloud identity and access management (IAM)

An IAM system inventories employee and service permissions across an organization. Teams use it to trace inherited permissions, review exceptions and assess the impact of a policy change.

**Each effective access edge contains a graph of grants.** It records every path from an account to a resource. The same role grant can appear in many such graphs. Starting at that grant reveals the people and services that rely on it.

[![The two read edges share a role grant. The employee also has an individual grant.](docs/brand/access.en.png)](docs/systems/access.md#english)

[Explore permissions across 1,000 cloud projects](docs/systems/access.md#english)

### Industrial master data management (MDM)

Manufacturers reconcile engineering specifications, plant records and product catalogues. MDM connects part numbers across systems, preserves the source of each attribute and tracks where components are used.

**A product node expands into its bill of materials.** Several products can include the same motor node. Inside the motor, a graph maps product lifecycle management (PLM) records to enterprise resource planning (ERP) records. Start with a plant part number and trace it back to every product and family that uses the part.

[![Two pumps in F-0042 share seal X and motor M-0042. The motor contains the PLM and ERP source records.](docs/brand/mdm.en.png)](docs/systems/mdm.md#english)

[Browse 1,000 product families and 2,000 equipment models](docs/systems/mdm.md#english)

### Knowledge bases for AI assistants

Applications assemble context for different audiences, retrieve passages for language models, explain the sources behind an answer and identify material to review when a source changes.

**A context node holds a graph of facts. Each claim can contain its own evidence graph.** In a museum archive, a visitor guide and a curator need different facts about the same work. They share an attribution edge. Expand that edge to follow a citation from a catalogue entry to a passage in an archive volume.

[![Guide and curator share one attribution edge. Its evidence graph connects the catalogue entry, quotation and archive volume.](docs/brand/knowledge.en.png)](docs/systems/knowledge.md#english)

[Trace 1,000 claims across 2,000 contexts](docs/systems/knowledge.md#english)

### Digital twins of telecommunications networks

Network operators plan redundancy, schedule maintenance and assess outages by linking the service map to the physical infrastructure.

**Each circuit edge contains a graph of its physical route.** All routes that cross a bridge share one bridge node. The operator can trace a single point of failure across contracts with different carriers.

[![North loses both circuits. East keeps its tunnel route.](docs/brand/twin.en.png)](docs/systems/backbone.md#english)

[Inspect four cities](docs/systems/twin.md#english) · [Check redundancy across 2,000 circuits](docs/systems/backbone.md#english)

### And beyond

In a [cloud platform](docs/systems/release.md#english), regional deployments share service builds. In a [bird migration atlas](docs/systems/biology.md#english), different flyways share stopover sites. The same model applies wherever an object or relationship has internal structure and parts of that structure participate in other graphs.

Each example includes an independent synthetic dataset, a diagram, queries and expected results.

[11 short MDB Query examples](docs/examples/README.md#english) · [Start the demo](docs/payment.md#english)

## Workspace

The [built-in demo](docs/payment.md#english) shows a shop and its bank. Expand the payment edge to see the verification call inside it. Use the [query editor](docs/workspace.md) to explore results as a graph or table. Expand a node or edge to inspect its fragment. Select an object to see its properties, relationships and memberships.

![Workspace showing the built-in shop demo with an expanded service and payment edge](docs/workspace.png)

## How MetagraphDB works

**Data model.** In a [metagraph](docs/model.md), nodes and directed edges can own graphs called fragments. The bank belongs to both the shop and the payment fragment, with the same ID in each.

**Queries.** [MDB Query 0.12](docs/query.md) lets you [traverse edges](docs/paths.md), filter by [fragment membership](docs/fragments.md) and [group results](docs/query-aggregation.md). Use [PROFILE](docs/query-profile.md) to inspect the work a read performs. A single [query](docs/query-paths.md) can also find a shortest path between two nodes.

**Types and access.** The [catalog](docs/query-catalog.md) defines [types](docs/query-types.md) and constraints for [properties](docs/attribute-types.md) such as latency. [Domains and roles](docs/domain-rbac.md) determine who can read or change the service map.

**Transactions and storage.** A single [transaction](docs/transactions.md) can update a service and its dependencies together. The leader syncs its local [Pebble](docs/operations.md) log before acknowledging a write. [Replication](docs/replication.md) is asynchronous, so a manual failover to a lagging replica can lose acknowledged writes. With role-based access enabled, direct client requests to the leader.

**Application access.** Applications run the same queries as Workspace through [gRPC API v2](docs/grpc.md). Replace `'M-0042'` with `$motor_id` in the [where-used query](docs/systems/mdm.md#применяемость-комплектующих) to pass a part number as a [parameter](docs/query-parameters.md). In Workspace, enter `{"motor_id":{"stringValue":"M-0042"}}` in the «Параметры» field.

[Build from source](docs/getting-started.md) · [Contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
