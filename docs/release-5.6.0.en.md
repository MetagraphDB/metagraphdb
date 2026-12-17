# MetagraphDB 5.6.0

[Documentation](README.en.md) · [Version](../VERSION) · [Setup](getting-started.en.md) · [Русский](release-5.6.0.md)

Version 5.6.0 adds explicit node and edge types, domains and role-based access. Several systems can share a master record with one GraphID and different sets of visible fields.

## Changes

- **MDB Query 0.12.** Assign [explicit types](query-types.en.md) at creation or later. Use `FROM TYPE`, `IS TYPE`, `TYPES` and typed patterns. Computed types retain their 0.11 behavior.
- **Domains and RBAC.** The [owner](domain-rbac.en.md) controls object lifetime and exposure limits. The receiving domain can further restrict role access. Fragments inherit their owner’s context.
- **Administration.** Store [users, service accounts, roles and assignments](domain-rules.en.md) in the catalog or YAML. Apply JSON rules alone or alongside role grants. The server reloads files from multiple directories.
- [Workspace](workspace.en.md) adds sign-in and domain selection.

## Client compatibility

**The Dump RPC and DumpResponse type were removed.** gRPC API v2 provides `Metadata` and `Query`. Old calls return `Unimplemented`. Regenerate stubs from the [server schema](../service/metadb/pb/metadb.proto). In Go, use `GraphID.Text()` to format an ID.

Use `FROM METAGRAPH AS x RETURN x` to inspect a small visible graph and [stable pagination](query-results.en.md) for larger ones. Permissions and response limits apply. Keep a [Pebble backup](operations.en.md) for recovery.

## Upgrading from 5.5.0

1. Stop writes and back up the database. Start with a copy, the same Pebble layout and `machine_id`, and `clear_on_start` disabled.
2. Upgrade the server and Workspace together. Omitting `security` preserves anonymous access. In 5.6.0, RBAC requires [TLS and a bootstrap account](domain-rules.en.md).
3. Existing objects and definitions without domains belong to `public` on first protected startup. Compare them with the original database. Create roles and test [Query](query-access.en.md) as a regular user.
4. With security enabled, route requests to the [primary](replication.en.md#replication-with-rbac). Test revocation within an active session and file loading on each server.

After initializing the protected catalog, 5.6.0 refuses to open it without security. For rollback restore the previous backup in a separate directory. Older servers ignore the protection marker. Migrate later writes separately.

## Before production

Protected queries execute serially. Computing graph visibility scans data even for ID lookups. Check [latency and memory](domain-rbac-plan.en.md) at realistic scale.
