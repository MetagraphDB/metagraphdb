# gRPC API

[Contents](README.en.md) · [Русский](grpc.md)

[metadb.proto](../service/metadb/pb/metadb.proto) defines the public API contract. Version 2 of the `MetagraphDB` service provides two methods.

| Method | Purpose |
| --- | --- |
| `Metadata` | Check the API and language versions, deadline, size limits for query text and responses, and limits on rows per write and GraphIDs per read |
| `Query` | Submit query text and parameters and receive rows of typed values or an `EXPLAIN` plan |

In 6.0.0, `Metadata` returns `api_version = 2` and `query_language_version = 0.13`. Check the language version before sending [`>>` or `<<`](nesting.en.md). Clients that still use `Dump` need to [migrate to Query](release-5.6.0.en.md#client-compatibility).

In [Docker Compose](getting-started.en.md#docker), gRPC is available only inside the `database` network at `metagraphdb:8000` with TLS. The `localhost:8001` commands below assume a separate server configured with that address.

## Protected calls

With [RBAC enabled](domain-rules.en.md), both methods require exactly one `authorization` value. Use TLS by default. For a local server with `MDB_SECURITY_TLS_ENABLED=false`, pass `-plaintext` to grpcurl. This sends passwords and tokens in plaintext. Use `Basic <base64(username:password)>` for a user and `Bearer name:token` for a service account. The `metagraph-domain` metadata entry selects one domain per call. If you omit the header, the server uses the account’s default domain, which is `public` unless configured otherwise. The caller needs USAGE on the selected domain.

```bash
grpcurl -cacert ca.crt -proto service/metadb/pb/metadb.proto \
  -H "authorization: Bearer crm_sync:$CRM_TOKEN" \
  -H "metagraph-domain: crm" -d '{"text":"SHOW CURRENT ROLES"}' \
  localhost:8001 MetagraphDB/Query
```

For repeated calls, send `LOGIN` through Query with the original credentials. The first value in the first row is a random session key. Send it as `Bearer <key>` without a username. The server keeps the session in memory for one hour. Sending `LOGOUT` with that key ends the session. The server rechecks roles and permissions on every call and supports up to 4,096 concurrent sessions. `SHOW CURRENT USER`, `SHOW CURRENT DOMAIN` and `SHOW CURRENT ROLES` show the current context.

Invalid credentials return `Unauthenticated`. An inaccessible domain or a forbidden change returns `PermissionDenied`. A failure to load rules returns `Unavailable`. Reading a hidden entity yields the same result as reading a missing one.

## Examples without RBAC

To test the server without a browser, install [grpcurl](https://github.com/fullstorydev/grpcurl). With the server running under `config.yaml`, run these commands from the repository root.

```bash
grpcurl -plaintext -proto service/metadb/pb/metadb.proto \
  -d '{}' localhost:8001 MetagraphDB/Metadata

grpcurl -plaintext -proto service/metadb/pb/metadb.proto \
  -d '{"text":"FROM NODE AS n RETURN n LIMIT $size","typedParameters":{"size":{"integerValue":"5"}}}' \
  localhost:8001 MetagraphDB/Query
```

In a `Query` JSON request, parameters go inside `typedParameters`. In the Workspace parameters panel, enter only the contents of that map. To receive scalar GraphIDs as text such as `node-1:1`, include `"graphIdFormat":"QUERY_GRAPH_ID_FORMAT_TEXT"` in the request. Scalar GraphIDs use the numeric format by default.

## Query parameters

In ProtoJSON, each `QueryParameter` sets exactly one `oneof` variant. Send Int64 and UInt64 values as decimal strings to avoid precision loss. A text GraphID and its packed numeric form represent the same ID. Converting a packed value to a JavaScript `Number` can lose precision.

| Value | Example parameter | Batch column type after `QUERY_INPUT_TYPE_` |
| --- | --- | --- |
| GraphID | `{"graphId":"node-1:1"}` | `GRAPH_ID` |
| String | `{"stringValue":"Moscow"}` | `STRING` |
| Integer | `{"integerValue":"42"}` | `INT64` |
| Boolean | `{"boolValue":false}` | `BOOL` |
| Floating-point number | `{"floatValue":0.25}` | `FLOAT` |
| Decimal | `{"decimalValue":"12.50"}` | `DECIMAL` |
| Date | `{"dateValue":"2026-01-01"}` | `DATE` |
| Timestamp | `{"datetimeValue":"2026-01-01T00:00:00Z"}` | `DATETIME` |
| Duration | `{"durationValue":"4h"}` | `DURATION` |
| Base64-encoded bytes | `{"bytesValue":"YWJj"}` | `BYTES` |
| NULL | `{"null":true}` | `NULL` or a missing value in a typed column |
| List of values | `{"list":{"values":[{"integerValue":"1"}]}}` | Parameter only |
| Map | `{"mapValue":{"values":{"active":{"boolValue":true}}}}` | Parameter only |
| List of IDs | `{"graphIds":{"ids":["node-1:1","edge-1:1"]}}` | Parameter only |
| Table | [rowBatch example](write.en.md#batch-writes) | Parameter only |

The legacy `parameters` map accepts packed IDs in `entityId`. Parameter names must be unique across `parameters` and `typedParameters`. New clients can use `typedParameters` alone. The server checks syntax and typed parameter values before evaluating expressions. To convert unvalidated input inside `nullable`, pass a string.

## Example request and response

This request looks up the first node in the [route example](model.en.md#create-a-route-in-one-transaction) on a fresh database with machine ID 1.

```json
{
  "text": "FROM NODE($id) AS n RETURN n._id AS cityId, n.name",
  "typedParameters": {"id": {"graphId": "node-1:1"}},
  "graphIdFormat": "QUERY_GRAPH_ID_FORMAT_TEXT"
}
```

The expected ProtoJSON response follows.

```json
{
  "rows": {
    "columns": ["cityId", "name"],
    "rows": [
      {"values": [{"graphIdText":"node-1:1"}, {"stringValue":"Moscow"}]}
    ]
  }
}
```

## Reading a response

First identify the active `QueryResponse.result` variant. `EXPLAIN` returns `explanation` with `logical` and `physical` fields. For an executed query, pair each name in `rows.columns` with the value at the same position in `rows.rows[i].values`. ProtoJSON can omit an empty list of rows.

- `QueryValue.list.values` holds a list. Each element is itself a `QueryValue`. To read lists, regenerate client types from the [v2 schema](../service/metadb/pb/metadb.proto).
- `QueryValue` stores an integer in `integer`. The input parameter field is `integerValue`. `{"null":true}` represents an empty cell. Check the `oneof` variant to distinguish an empty cell from `0` or `false`.
- For a scalar GraphID, the response contains `graphId` or `graphIdText`. IDs in objects and paths always use text. A `path` stores `nodeIds` and `edgeIds` in traversal order. For each edge, `directions` records the step relative to the stored orientation. `FORWARD` goes from source to target, `REVERSE` from target to source. `UNKNOWN` or a missing array from a legacy server leaves the direction unspecified.
- A `node` or `edge` stores its properties in `properties.values`. `fragmentId` identifies the fragment it owns. `memberOfId` identifies the specific direct membership in the current match. An edge also has `fromId` and `toId`.
- A `fragment` has an `ownerId`. Depending on the pattern, `depth`, `parentId` and `matchedMemberId` may also be available. The full query `FROM METAGRAPH AS x RETURN x` returns direct member IDs in `memberIds` and sets the `rows.completeMetagraph` flag. For general membership queries, use [MATCH MEMBER](fragments.en.md#direct-membership).

Set a client receive limit and deadline large enough for the expected response and runtime. If the connection drops after a `WRITE`, check whether the write committed before retrying. To read your own writes from a replica, use the [log position](replication.en.md#guarantees-and-lag).

[Error codes](operations.en.md#diagnostics) · [Type compatibility](attribute-types.en.md)
