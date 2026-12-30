# Upgrade MetagraphDB 5.6.1 to 6.0.0

[6.0.0 release notes](release-6.0.0.en.md) · [Русский](upgrade-6.md)

Upgrade the server and Workspace, then verify data and permissions before resuming writes. You need access to the Pebble directory, the server configuration and an account that can inspect constraints.

**Test recovery before the first write.** The first `UNIQUE` index build adds the `/property-index-v1` marker. A 5.x server cannot open that directory even after you drop the constraints. Existing rules can trigger the build on the first write.

## Prepare the maintenance window

1. Run `SHOW CONSTRAINTS` as an administrator. Record the `UNIQUE` rules and a few checks with expected IDs, properties and node and edge memberships.
2. Stop new application writes and drain accepted requests. In a cluster, compare primary and replica positions within one history. Replicas reject client calls when RBAC is enabled.
3. Save configuration, version, startup options and access files. Protect backups like the live database. Take a [cold backup](operations.en.md) with the server stopped. Test a separate copy on an isolated 5.6.1 instance disconnected from the production cluster. Keep the original backup untouched.
4. Rehearse the first write on a separate copy with 6.0.0. Index installation validates the entire graph. Resolve any query budget or replication size errors before upgrading production.

## Upgrade and verify

1. For a standalone database, install 6.0.0. For Docker, check that `daniknik/metagraph_db:6.0.0` is available before scheduling downtime, or [build both images](getting-started.en.md#docker) from revision `1a5193e`. Preserve `machine_id`, key format and Pebble layout. Keep `clear_on_start` disabled.
2. For a cluster, upgrade **every replica first**, then the primary. Preserve history settings and roles. Keep `replication.attribute_deltas` disabled on existing v1 clusters. Format v2 requires a [separate cluster](replication.en.md).
3. Update Workspace. Check [Metadata](grpc.en.md) for `api_version = 2` and `query_language_version = 0.13`. Repeat your sample queries and verify access with a separate application account.
4. While application writes remain paused, perform an approved test write. Check that the next read sees it. For replication, compare history and LSN across all ready nodes. On 6.0.0, use a previously configured [local status socket](replication.en.md#local-status-check) when replica access is restricted.
5. Resume application writes once the checks pass. Existing fragment queries continue to work. To adopt the new syntax, try the [nesting tutorial](nesting.en.md) in an empty database.

## Recover from a failed check

Keep writes paused. If the outcome of a write is uncertain, check the stored data first. Preserve the 6.0.0 directory and logs for reconciliation. To roll back, restore a compatible backup to a separate directory on 5.6.1 and repeat the sample queries. Never edit the format marker manually.

Account for all writes acknowledged after the backup before switching clients. Migrate those changes separately. In a cluster, fence the former primary and follow the [failover procedure](replication.en.md). Two writable primaries can diverge.
