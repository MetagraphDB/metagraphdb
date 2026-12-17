![MetagraphDB](docs/brand/header.png)

# Stop flattening your world.

MetagraphDB is an open-source, general-purpose metagraph database. **A node or a directed edge can contain a graph of its own.** We call it a fragment. Fragments can nest and share nodes and edges.

[Run the example](docs/systems/suppliers.md#english) · [Documentation in Russian](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [Русский](README.md)

## What can you build with MetagraphDB?

[Access management](docs/systems/access.md#english) · [Master data](docs/systems/mdm.md#english) · [AI knowledge base](docs/systems/knowledge.md#english) · [Networks](docs/systems/backbone.md#english) · [Cloud](docs/systems/release.md#english) · [Bird migration](docs/systems/biology.md#english)

A retailer moves returns from WH-07 to WH-12. Its portal, ERP and CRM each use their own supplier IDs. Support staff and an AI assistant need to give customers the correct address. [Load one sample graph](docs/systems/suppliers.md#english) with **1,000 suppliers, 3,000 source records and 2,000 saved replies** to explore all three systems.

### Identity and access management (IAM)

Anna can change the return warehouse on the supplier portal. While covering a shift, she can also approve changes in ERP. The two records belong to the same supplier. Anna can now approve her own change.

[![Anna can edit P-0040 via Buyers and approve E-0040 via Duty. Both records belong to S-0040.](docs/brand/access.en.png)](docs/systems/access.md#english)

[Audit the grants](docs/systems/access.md#english). The conflict affects **100 suppliers**. Assigning approvals to a separate review team removes the conflict and preserves Anna’s editing rights.

### Master data management (MDM)

A supplier reports a problem with portal record P-0040. Its master record groups the original records from all three systems and links the current warehouse to the contract that specifies it.

[![The contract specifies WH-12. Only CRM record C-0040 still lists WH-07.](docs/brand/mdm.en.png)](docs/systems/mdm.md#english)

[Reconcile the records](docs/systems/mdm.md#english). The support team needs to update C-0040 in CRM. Across the retailer, **200 CRM records** still point to the old warehouse.

### A knowledge base for an AI assistant

A customer needs to return an item. A saved chat reply sends them to WH-07. The website says WH-12. Each reply edge contains the facts and sources the assistant used at the time.

[![Chat reply A-0040 cites V1-0040. The current web reply cites V2-0040 and points to WH-12.](docs/brand/knowledge.en.png)](docs/systems/knowledge.md#english)

This [MDB Query](docs/systems/knowledge.md#english) retrieves the warehouse and the supporting clause from the supplier’s master record.

```text
FROM NODE AS v WHERE v.supplier_id = 'S-0040'
MATCH MEMBER EDGE proof IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
WHERE proof.evidence = 'returns' AND NODE(proof._to).in_force = true
RETURN NODE(proof._from).return_site AS depot, NODE(proof._to).clause AS source_id
```

| depot | source_id |
| --- | --- |
| WH-12 | V2-0040 |

The application can cite V2-0040 in the next reply. An audit of saved evidence finds **250 published chat replies** that still use the old terms.

### Other applications

| System | Task |
| --- | --- |
| [Backbone network](docs/systems/backbone.md#english) | Check 2,000 circuits before a bridge closure. Find the 250 cities that would lose both routes. [Inspect four cities](docs/systems/twin.md#english). |
| [Cloud deployments](docs/systems/release.md#english) | Regional deployments share service builds. Withdrawing one base image affects two builds and four live deployments. |
| [Bird migration atlas](docs/systems/biology.md#english) | Flight edges contain sequences of stopovers. One shared river delta connects tracks across two flyways and multiple seasons. |

[11 short MDB Query examples](docs/examples/README.md#english) · [Start the demo](docs/payment.md#english)

## Workspace

The [built-in demo](docs/payment.md#english) shows a shop and its bank. Expand the payment edge to see the verification call inside it. Use the [query editor](docs/workspace.md) to explore results as a graph or table. Expand a node or edge to inspect its fragment. Select an object to see its properties, relationships and memberships.

![Workspace showing the built-in shop demo with an expanded service and payment edge](docs/workspace.png)

## How MetagraphDB works

**Data model.** In a [metagraph](docs/model.md), nodes and directed edges can own graphs called fragments. The bank belongs to both the shop and the payment fragment, with the same ID in each.

**Queries.** [MDB Query 0.12](docs/query.md) lets you [traverse edges](docs/paths.md), filter by [fragment membership](docs/fragments.md) and [group results](docs/query-aggregation.md). Use [PROFILE](docs/query-profile.md) to inspect the work a read performs. A single [query](docs/query-paths.md) can also find a shortest path between two nodes.

**Types and access.** The [catalog](docs/query-catalog.md) defines [types](docs/query-types.md) and constraints for [properties](docs/attribute-types.md) such as latency. [Domains and roles](docs/domain-rbac.md) determine who can read or change the service map.

**Transactions and storage.** A single [transaction](docs/transactions.md) can update a service and its dependencies together. The leader syncs its local [Pebble](docs/operations.md) log before acknowledging a write. [Replication](docs/replication.md) is asynchronous, so a manual failover to a lagging replica can lose acknowledged writes. With role-based access enabled, direct client requests to the leader.

**Application access.** Applications run the same queries as Workspace through [gRPC API v2](docs/grpc.md). Replace `'S-0040'` with `$vendor` in the knowledge base query to pass the supplier ID as a [parameter](docs/query-parameters.md). In Workspace, enter `{"vendor":{"stringValue":"S-0040"}}` in the «Параметры» field.

[Build from source](docs/getting-started.md) · [Contribute](CONTRIBUTING.md#english) · [Report a bug](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Release notes](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
