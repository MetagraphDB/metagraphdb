# MetagraphDB 6.0.0

[Documentation](README.en.md) · [Previous release](release-5.6.1.en.md) · [Русский](release-6.0.0.md)

**Back up your database and test restoration before upgrading.** The first `UNIQUE` index build writes the `/property-index-v1` marker. A 5.x server cannot open that directory afterward, even if you drop every uniqueness rule.

## Nested nodes and edges

[Find and move a node inside an edge](nesting.en.md).

[MDB Query 0.13](query.en.md) lets you follow `>>` into a node or edge and use `<<` to find its owners. This query lists the IDs of nodes one to three levels below an edge.

```text
FROM EDGE('edge-1:1') AS p
MATCH [p] >>{1,3} (n) WITH DEPTH AS d
RETURN n._id AS id, d AS depth
ORDER BY depth, id
```

[Writes](write.en.md) can create, add, remove and move members by owner. Explicit fragment queries remain supported. The gRPC API stays at v2.

## Query execution

- [Property indexes](query-catalog.en.md#unique) support `UNIQUE`, key lookups in `MERGE` and eligible equality predicates in `WHERE`.
- Readers use the last published snapshot during WAL sync. The server acknowledges writes after publishing the whole group. Replicas expose changes and the corresponding position together.
- During writes, the service limits short and full membership traversals separately. Load tests showed lower p99 write latency. Median read latency increased under sustained short reads.
- Fixes cover visibility inside `WRITE`, access checks, traversal, replication and Workspace export.

## Upgrading from 5.6.1

[Upgrade from 5.6.1 and verify rollback](upgrade-6.en.md).

1. Save your data and configuration. Pause writes during the upgrade. In a cluster, upgrade every replica before the primary. Keep `attribute_deltas` disabled on existing v1 clusters. Format v2 requires a [separate cluster](replication.en.md).
2. Upgrade the server and Workspace. You can [build the server and Workspace locally](getting-started.en.md#docker) from revision `1a5193e`. Check the query language version via [Metadata](grpc.en.md) and verify replica connections.
3. With existing `UNIQUE` rules, the first write may trigger an index build and full graph validation. Schedule this off peak and check write budgets and replication limits. Verify that replicas have caught up before resuming traffic.

To roll back, restore a compatible backup into a separate directory. Migrate writes acknowledged after the backup separately.
