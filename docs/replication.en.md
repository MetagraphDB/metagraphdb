# Asynchronous replication

[Contents](README.en.md) · [Русский](replication.md)

One primary (`master`) accepts writes. Each replica (`slave`) opens its own bidirectional gRPC stream. The primary acknowledges local `pebble.Sync` and continues writing even if every replica disconnects.

**Losing the primary disk can lose acknowledged writes.** Lag has no time bound. Failover can reuse GraphIDs from lost history. This version provides no quorum, automatic election or automatic fencing.

## Replication with RBAC

With [security enabled](domain-rules.en.md) send clients to the primary. Permission revocations can lag too, so protected replicas return `Unavailable`. Replicas without RBAC also block reads if the snapshot contains a protected catalog. Replica reads below assume RBAC is off.

Before promotion, provision the new server’s `security` configuration, certificates, key, environment and rule files separately. Replication covers Pebble contents. Verify permissions before directing clients to it.

## Setup

Replication defaults to off. Set roles, identifiers, addresses and certificates. These examples use separate hosts. On one host use distinct client API ports and directories.

**Back up first.** The primary can start from an existing database. On first replicated open the server marks the directory format, making it incompatible with older versions and standalone mode. Restore the backup for rollback. A new replica requires an empty directory. Both roles prohibit `clear_on_start`.

### master.yaml

```yaml
system:
  port: 8000
  pebble_dirpath: /var/lib/metagraphdb/master
  pebble_layout: blocks
  pebble_entity_id_keys: false
  machine_id: 1
replication:
  role: master
  mode: async
  cluster_id: graph-prod
  instance_id: db-01
  epoch: 1
  listen: ":9001"
  log_retention_bytes: 1073741824
  ca_file: /etc/metagraphdb/replication-ca.pem
  cert_file: /etc/metagraphdb/db-01.pem
  key_file: /etc/metagraphdb/db-01.key
```

### slave.yaml

```yaml
system:
  port: 8000
  pebble_dirpath: /var/lib/metagraphdb/slave
  pebble_layout: blocks
  pebble_entity_id_keys: false
  machine_id: 1
replication:
  role: slave
  mode: async
  cluster_id: graph-prod
  instance_id: db-02
  epoch: 1
  master_address: "db-01.example.org:9001"
  ca_file: /etc/metagraphdb/replication-ca.pem
  cert_file: /etc/metagraphdb/db-02.pem
  key_file: /etc/metagraphdb/db-02.key
```

- Use a dedicated replication CA. Any valid client certificate from it can read the entire graph given matching cluster settings. Limit this port to the cluster network. Mutual TLS 1.3 protects this port only.
- Include the DNS name or IP from `master_address` in the server certificate SAN. The primary certificate needs server authentication and the replica certificate needs client authentication. Prepare a server certificate before promotion.
- Match `cluster_id`, `epoch`, `machine_id`, layout and key encoding across nodes. Give each process a unique persistent `instance_id`. GraphIDs remain unchanged.
- Environment variables such as `MDB_REPLICATION_MASTER_ADDRESS` override YAML. Only `async` mode is supported. An empty role keeps a regular database standalone.
- Run `docker pull daniknik/metagraph_db:6.0.0` on each host. Give each node a separate data volume and mount configuration, certificates and keys read-only. Pass `-config /etc/metagraphdb/master.yaml` or `-config /etc/metagraphdb/slave.yaml` to the server. Check image overrides in `MDB_*`. The supplied Compose file runs one server. For a cluster, allow mTLS between members on the replication port, default `9001`.

## Local status check

When security settings restrict client access on replicas, use the separate local operator socket for failover. It is disabled by default. On each node, create a private directory with mode 0700 owned by the server user before startup. Choose an absolute socket path inside the directory. OS permissions control access. The socket returns no graph data and leaves client access rules unchanged.

```yaml
replication:
  status_socket: /run/metagraphdb/status.sock
```

Add the setting to the existing `replication` section. For example, as the server user on the same host run

```bash
socat -u UNIX-CONNECT:/run/metagraphdb/status.sock STDOUT
```

Each connection receives a single JSON line before closing. It contains `Role`, `Cluster`, `Format`, `Instance`, `Epoch`, `History`, `LSN`, `Ready` and a UTC timestamp `ObservedAt`. For planned handover, stop new changes on the primary, drain accepted writes and poll both sides again. Compare distinct instances of the same cluster with matching format, epoch and nonempty history. Require `Ready=true` and equal LSNs. A missing or stale response means lag is unknown. After a primary failure its last observed position may omit recent writes.

## Guarantees and lag

Replica `WRITE` returns `FailedPrecondition`. Storage also blocks direct repository writes. Disconnected replicas serve the last fully applied state. During a full load new reads return `Unavailable` and existing snapshots stay consistent.

API v2 is unchanged. Inspect `metagraph-role`, `metagraph-ready`, `metagraph-epoch` and `metagraph-position` in `Metadata` trailers. Ready indicates a complete state. Check connectivity and lag separately.

```bash
grpcurl -plaintext -v -proto service/metadb/pb/metadb.proto \
  -d '{}' localhost:8000 MetagraphDB/Metadata
```

Compare `history/LSN` positions only within one history. Subtract LSNs on two ready nodes to estimate lag in transactions at polling time.

Take `metagraph-position` from successful `WRITE` trailers. It may include other completed writes. Send it in the next replica read header for read-your-writes consistency.

```go
var trailer metadata.MD
_, err := master.Query(ctx, write, grpc.Trailer(&trailer))
if err != nil {
    return err
}
positions := trailer.Get("metagraph-position")
if len(positions) != 1 {
    return errors.New("missing write position")
}
readCtx := metadata.AppendToOutgoingContext(ctx, "metagraph-min-position", positions[0])
result, err := slave.Query(readCtx, read)
```

The snapshot opens once the position is reached. A different history returns `FailedPrecondition`. On `DeadlineExceeded` try the primary. Without the header results may be stale.

## Log and recovery

Transactions execute concurrently. After physical index blocks form, the coordinator assigns LSNs and commits grouped batches, log and position atomically. Groups hold up to 32 transactions and 8 MiB of source batches. Larger transactions commit separately. Replication limits each physical batch and log entry to 128 MiB. Excess returns `ResourceExhausted`. Log records increase disk writes.

A new replica streams physical key-value pairs and the LSN from one consistent Pebble snapshot, including primary records, both index directions and reserved ID ranges. Writes can continue. An incomplete snapshot is marked on disk and reloaded after restart.

Physical transaction operations follow in LSN order in chunks up to 256 KiB. SHA-256 checks the header and data. The replica commits changes and position atomically and acknowledges persistence in its next window request. After a disconnect it reconnects in one second with the persisted LSN.

The master publishes a snapshot of graph, indexes and journal after local WAL sync. Each transaction in a group keeps its own LSN. The slave applies entries sequentially and publishes each completed change with its position. Ordinary reads during sync use the previous published snapshot. To read on a slave after a master write, pass `metagraph-min-position`. A master acknowledgement alone cannot guarantee slave freshness.

`log_retention_bytes` caps retained payload, keeping at least the last group. Actual disk usage depends on WAL and compaction. Missing history triggers a fresh snapshot. Size the log to cover writes during full transfer and loading to avoid repeated reloads.

## Manual failover

1. For planned handover stop writes and wait for positions to match. In an emergency select the ready replica with the highest LSN in the same history and assess potential loss.
2. **Fence the old primary** and prevent automatic restart. Epoch validation at connection time cannot stop isolated writes.
3. Stop the selected replica. Keep its directory, `instance_id` and `cluster_id`. For generation 1 to 2 set `role: master`, `epoch: 2`, `promote_from_epoch: 1`, configure `listen` and the server certificate, then start. This creates a new history and reloads GraphID reservations. Remove `promote_from_epoch` after successful startup.
4. Stop other replicas and set the new address and `epoch: 2`. They reload on restart. Old read tokens expire. Rejoin the old primary as a replica only with an empty directory. Keep its old data for reconciliation.
5. Verify positions via local sockets or `Metadata` (when client access is allowed) and redirect writes to the new primary.

See [replication.proto](../service/replication/pb/replication.proto). Use `service/replication/generate.sh` with protoc, protoc-gen-go and protoc-gen-go-grpc. Run `go test ./...` and `go test -race -run 'Replication|TestPebbleSnapshotDuringWAL|TestPublishedSnapshot' ./lib/... ./service/...`.

## Journal size and record format

Within a single WRITE the journal retains the last mutation of each physical key, including deletions and empty values. To bound temporary memory, the encoder may send all mutations in large batches. Each LSN starts a new record. A sync group preserves individual transaction positions.

Version 1 is the default. For a **new** cluster, set `replication.attribute_deltas: true` on every node before starting replication to select v2. When only the header of an attribute record of at least 4,096 bytes changes, the journal carries the new header and a checksum of the resulting record. A replica reconstructs the value from the previous version, verifies the checksum and applies the update atomically with its LSN. A mismatch rejects the transaction without advancing its position. Full snapshots still send entire values.

This reduces traffic when appending a property after a large value. It introduces an additional read of large attributes on the master. Compare initial load and update costs before choosing the format. Both versions use the same rules for repeated keys and the same limits on the original WRITE.

Version 1 and version 2 require matching replication directories and peer formats. Changing the flag on an existing replication directory is rejected. Switching formats requires a data transfer to a separate cluster and new replica snapshots. Preserve the original directories and configuration before migrating. Existing clusters can leave the option disabled.

### Property index compatibility

Upgrade cluster nodes, starting with replicas, before the first write with `UNIQUE`. A replica advertises index support when it opens a stream. Once an index is installed the master rejects transfers to older clients with `FailedPrecondition`, even with `attribute_deltas` disabled. Index data and readiness changes share the graph transaction's LSN. A full snapshot remains unavailable until transfer completes. Account for the [directory format change](query-catalog.en.md#unique) in backup and rollback plans.
