# Server configuration

[Contents](README.en.md) · [Русский](configuration.md)

The server reads [config.yaml](../config.yaml) in the working directory or the file supplied with `-config`. Environment variables override YAML. Prefix the uppercase key with `MDB_` and replace periods with underscores.

In [Docker Compose](getting-started.en.md#docker) both services use `metagraphdb:8000`. Set server options in `compose.override.yaml` next to `compose.yaml`. This example enables informational logging.

```yaml
services:
  metagraphdb:
    environment:
      MDB_LOGGING_LEVEL: info
```

Apply changes with `docker compose up -d --wait` and check `docker compose logs --tail 30 metagraphdb`. The image does not include the repository’s `config.yaml` by default.

## Access

Set `MDB_SECURITY_ENABLED=true` to enable RBAC without YAML. TLS defaults to on with RBAC. See [security variables and fields](domain-rules.en.md#server-configuration) and [first local sign-in](domain-rules.en.md#sign-in-with-docker-compose). Store users, service accounts, roles and assignments in the catalog or separate YAML files across directories. JSON rules support `file` and `combined` modes.

## System and logging

| Key | With [config.yaml](../config.yaml) | Without file | Purpose |
| --- | --- | --- | --- |
| `system.host` | empty | empty | With RBAC and no TLS an empty host means `127.0.0.1`, otherwise all interfaces |
| `system.port` | `8001` | `8000` | Public gRPC port |
| `system.pebble_dirpath` | `./data/pebble` | `./data/pebble` | Data directory |
| `system.pebble_layout` | `blocks` | `blocks` | Index layout, `blocks` or `keys` |
| `system.pebble_entity_id_keys` | `false` | `false` | Use numeric entity keys in storage in place of full GraphIDs |
| `system.pebble_cache_mib` | `64` | `64` | Pebble cache in MiB |
| `system.pebble_batch_min` | `1` | `1` | Minimum batch for ordered snapshot reads. Zero disables the optimization |
| `system.machine_id` | `1` | `1` | Machine number in GraphID |
| `system.clear_on_start` | `false` | `false` | Clear data on startup if true |
| `system.enable_locks` | `true` | `true` | Command locks. Leave enabled for normal use |
| `system.query_result_max_bytes` | 64 MiB | 64 MiB | Maximum `Query` response |
| `logging.level` | `error` | `info` | Log level |
| `logging.path` | `-` | `-` | Standard error or file path |

**Compatibility.** Only one server can open a Pebble directory. Use a new directory for a different layout or key encoding. Changing a flag cannot convert existing data. Legacy Bitcask directories use another format.

A missing explicit `-config` file fails startup. With neither file nor flag, built-in defaults apply. Relative paths resolve from the process working directory. Restart to apply changes. Use `-help` for options and `-cpuprofile cpu.prof` for CPU profiling.

- **Layout.** `blocks` groups list entries in blocks. `keys` stores a key per item. Layout affects read volume and write contention.
- **IDs.** Keep `machine_id` stable in 1–254. With `pebble_entity_id_keys: true` it becomes part of the directory format. External GraphIDs stay unchanged.
- **Memory.** `pebble_cache_mib: 0` uses Pebble defaults. Cache size and batch threshold must be nonnegative. Allow extra memory for queries, snapshots and responses.
- **Reset.** `clear_on_start: true` deletes data on every startup. Reserve it for disposable directories. Replication forbids it.
- **Logging.** Use `info` or `debug` for diagnostics. Info logs configuration except security. A file stays open in append mode until shutdown. Use `logging.path: "-"` for stderr.

## Query limits

`_bytes` denotes bytes. `query.*` and `system.query_result_max_bytes` accept 1–1,073,741,824. Zero selects the built-in value. For example `MDB_QUERY_WORK_BUDGET=0` selects one million even with the repository file.

| Key | With config.yaml | Without file | Limit |
| --- | ---: | ---: | --- |
| `query.work_budget` | 20 000 000 | 1 000 000 | Operator work per query including internal retries |
| `query.timeout_ms` | 30 000 | 30 000 | Milliseconds per query. Earlier client deadlines still apply |
| `query.grpc_request_max_bytes` | 4 194 304 | 4 194 304 | Inbound gRPC message |
| `query.text_max_bytes` | 65 536 | 65 536 | UTF-8 query text |
| `query.write_request_max_bytes` | 3 145 728 | 3 145 728 | Entire write request including parameters |
| `query.write_max_rows` | 4 096 | 4 096 | Rows per `WRITE FOR` |
| `query.write_max_steps` | 65 536 | 65 536 | Mutating steps across rows including assignments and initial memberships. Excludes `LET` |
| `query.read_max_ids` | 4 096 | 4 096 | Input ID list length for reads |
| `query.sort_max_bytes` | 67 108 864 | 67 108 864 | Accounted sort memory |
| `query.expression_max_depth` | 64 | 64 | Expression nesting depth |
| `query.match_max_depth` | 64 | 64 | Graph pattern depth. Fixed patterns still have a syntax limit of 64 hops |
| `query.attribute_record_max_bytes` | 65 536 | 65 536 | One attribute record including its 32-byte header, UTF-8 name and encoded value |

Limits apply together. 4,096 rows with long descriptions can exceed 3 MiB before hitting the step limit. The server builds the complete response. Raising `system.query_result_max_bytes` leaves client limits unchanged. [Workspace](workspace.en.md) accepts 64 MiB and times out at 35 seconds. [Metadata](grpc.en.md) reports some active limits.

## Replication

Omit this section for standalone mode. See [configuration and startup](replication.en.md). Defaults below match the repository file.

| Key | Default | Purpose |
| --- | --- | --- |
| `replication.role` | empty | Empty for standalone, `master` for the writer, `slave` for a replica |
| `replication.mode` | empty | Only `async` when set |
| `replication.cluster_id` | empty | Shared cluster name |
| `replication.instance_id` | empty | Unique instance name |
| `replication.epoch` | `1` | Positive cluster generation |
| `replication.promote_from_epoch` | `0` | Previous generation on promotion, below the new `epoch` |
| `replication.listen` | `:9001` | Dedicated replication listener on the primary |
| `replication.master_address` | empty | Primary replication endpoint for replicas, `host:port` |
| `replication.ca_file` | empty | Trusted certificate authority |
| `replication.cert_file` | empty | Instance certificate |
| `replication.key_file` | empty | Instance private key |
| `replication.log_retention_bytes` | `1073741824` | Positive replication log retention limit in bytes |

Cluster and instance names use 1–128 characters. Start with an ASCII letter or digit, then allow dots, hyphens and underscores as well. Both roles require all three mTLS files. If present, `replication.enabled` must agree with the role. Setting the role and required fields suffices.

[YAML loader](../lib/config/config.go) · [Query limits](../lib/config/query.go) · [Replication validation](../lib/config/replication.go) · [Diagnostics](operations.en.md)
