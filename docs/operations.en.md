# Server internals and operations

[Contents](README.en.md) · [Configuration](configuration.en.md) · [Transactions](transactions.en.md) · [Replication](replication.en.md) · [Русский](operations.md)

## Request lifecycle

1. The browser submits text and parameters to [Workspace](workspace.en.md). Applications can call [gRPC API v2](grpc.en.md) directly. Both use the [MetagraphDB service](../service/metadb/query.go).
2. The server checks size, parameters and deadline. The [compiler](../lib/query) parses, resolves names, checks types and builds a plan. `EXPLAIN` returns here.
3. The [executor](../lib/db/queryexec) operates on a consistent snapshot or write transaction. Traversal work includes objects excluded from the result.
4. [Storage](../lib/storage) keeps entities, properties and indexes in local Pebble. Indexes support both edge directions, direct and reverse membership. Records and index changes commit together.
5. The server assembles the full `Query` response and checks its size before committing a write. New snapshots see changes after local log sync. [Asynchronous replicas](replication.en.md) may lag.

## Reading a plan

```text
EXPLAIN FROM NODE AS n WHERE n._id = 'node-1:1' RETURN n
```

See language operations in `logical` and implementation choices in `physical`. ID equality typically selects `SeekNode` or `SeekEdge`. Remaining conditions still apply.

```text
EXPLAIN FROM NODE AS n WHERE n.name = 'Moscow' RETURN n._id
```

The plan shows `ScanAttributes(NODE)` for a property scan. For a simple equality filter, the executor can use a ready [`UNIQUE` index](query-catalog.en.md#unique) to select candidates by value. Compare actual work with [`PROFILE`](query-profile.en.md) on the same data with the same permissions.

```text
EXPLAIN FROM EDGE AS e RETURN e._id, e.hours ORDER BY e.hours DESC, e._id LIMIT 10
```

For bounded sorts `TopK` can keep only candidates for the requested page. Large `OFFSET` increases that number. Search and sort can read many more objects than `LIMIT` returns. `EXPLAIN` neither executes nor times the query.

## Diagnostics

Check address and port against the [startup mode](getting-started.en.md) and call `Metadata`. Inside a Workspace container localhost means that container. For startup failures check working directory, Pebble permissions, other processes, directory format and replication marker.

| gRPC code | Checks |
| --- | --- |
| `InvalidArgument` | Text position, parameter name and type, conversions, assignment prefix and duplicate names |
| `NotFound` | Mutation target or member ID. A missing object in a point read produces zero rows |
| `FailedPrecondition` | Type compatibility, owner, duplicate membership, replica role and cascade eligibility |
| `ResourceExhausted` | `ErrorInfo` reason, request, property and response sizes, work and sort limits |
| `DeadlineExceeded`, `Canceled` | Client and server deadlines, search size and lock waits |
| `Aborted` | Transaction conflict. Retry the entire block with bounded attempts |
| `Unavailable` | Server, network and replica readiness. Verify write outcome before retrying |
| `DataLoss`, `Internal` | Keep logs, version, startup options and a copy of data. Test recovery separately |

For `ResourceExhausted` the Query handler returns `google.rpc.ErrorInfo` in domain `metagraph-db`, with applicable fields `stage`, `side`, `limit`, `used` and `requested`. Transport failures may precede the handler. Inspect [server logs](../service/metadb/query_failure.go) for `stage`, `reason`, `elapsed_ms` and, on writes, `write_row` and `write_operation`.

- `REQUEST_COMPILE_LIMIT` — check expression depth, pattern length and batch size.
- `ATTRIBUTE_RECORD_BYTES` — shorten property names or values and account for the header.
- `WORK_BUDGET` — narrow the source, depth or branching and inspect `EXPLAIN`.
- For oversized responses request individual fields and [pages](read.en.md#sorting-and-pagination). A client-side rejection can follow a successful commit.

## Backup and recovery

[Upgrade from 5.6.1 and verify rollback](upgrade-6.en.md).

To take a cold backup of a standalone database, follow these steps.

1. Stop application writes. Record the version, configuration, `MDB_*` overrides and sample IDs with expected properties.
2. Shut down gracefully and wait for Pebble to close. Copy all of `system.pebble_dirpath`, including internal files and the log. A live file copy can be inconsistent.
3. Restore a copy to a separate directory on an isolated instance of the same version. Preserve layout, key mode and `machine_id`. Disable `clear_on_start`. Never open your sole backup directly.
4. Check `Metadata`, sample objects, edges and fragment membership before switching clients.

For clusters consider the [replication marker and generation](replication.en.md). Never attach a restored primary alongside the current primary. Keep independent backups because replicas receive deletions too.

## Network access

Set the gRPC host with `MDB_SYSTEM_HOST`. [RBAC without TLS](domain-rules.en.md#running-locally-without-certificates) defaults to `127.0.0.1`, otherwise all interfaces. Fresh unprotected databases permit anonymous access. Enable RBAC and TLS for network access. Protect external Workspace HTTP access at the gateway. `-read-only` affects only this Workspace instance. Replication uses separate mTLS. Route protected clients to the primary as replicas reject calls to avoid serving stale permissions.
