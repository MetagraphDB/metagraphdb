# Query plans, profiling, and errors

[MDB Query reference](query.en.md) · [Index](query-index.en.md) · [Sample data](model.en.md#create-a-route-in-one-transaction) · [Русский](query-profile.md)

[EXPLAIN](#explain) · [PROFILE](#profile-and-explain-analyze) · [Counters](#reading-a-profile) · [Limits](#limits) · [Errors](#error-codes)

| Mode | Accepts | Executes the query | Returns |
|---|---|---|---|
| `EXPLAIN` | Read or `WRITE` | No | Two plans in text form |
| `PROFILE` | Read | Yes | A table of measurements |
| `EXPLAIN ANALYZE` | Read | Yes | The same table of measurements |

Place the prefix once before the complete query. A read can start with `FROM` or a [typed MATCH](paths.en.md#node-and-edge-types). Catalog statements such as `SHOW` and `CREATE TYPE` have their own syntax and do not accept these prefixes.

## EXPLAIN

```ebnf
EXPLAIN ( read | write )
```

The server parses the query, resolves catalog names, and validates input parameters. Supply all parameters, including `rowBatch` for `WRITE FOR`. The gRPC response contains `explanation.logical` and `explanation.physical`. For a read query, start at the source on the right and follow the arrows to the projection.

The logical plan describes the query operations. The physical plan shows how the server will execute them. An equality test on `_id` lets the server read a single record and check any additional conditions against it. A query can compile successfully even if the object is missing.

```text
EXPLAIN FROM NODE AS n WHERE n._id = 'node-1:1' RETURN n.name
```

**Result** — two plans.

```plain
logical   Project(name=ReadAttribute(Binding)) <- Filter(FieldID(Binding) = GraphIDLiteral) <- ScanNodes
physical  Project(name=ReadAttribute(Binding)) <- SeekNode(GraphIDLiteral)
```

### Read operators

```text
EXPLAIN FROM NODE AS n WHERE n.name = 'Moscow' RETURN n._id
```

**Result** — the physical plan ends with `Filter(ReadAttribute(Binding) = Literal) <- ScanAttributes(NODE)`.

| Operator | Meaning |
|---|---|
| `ScanNodes`, `ScanEdges` | Scan objects of a given kind |
| `ScanAttributes` | Scan property records sequentially and retrieve owner IDs |
| `SeekNode`, `SeekEdge` | Look up a single object by a known ID |
| `ExpandOutbound`, `JoinBindings` | Traverse to neighboring nodes or join variable bindings in a graph pattern |
| `SeekMember`, `IntersectMembers` | Test a specific membership or intersect sets of direct members |
| `Filter`, `IsType` | Test a condition, including membership in a declared type |
| `Aggregate`, `Distinct` | Form groups or remove duplicates |
| `Sort`, `TopK` | Sort rows or retain the best candidates for a page |
| `Project`, `Limit` | Assemble the requested columns and limit the output |

Operator names reflect the current implementation. When analyzing a particular server, check its plan against its [storage settings](configuration.en.md) and the actual parameter types.

### Write plan

Read a physical write plan from left to right. `EXPLAIN WRITE` leaves data unchanged and consumes no IDs. The server checks target existence, uniqueness, and the effects of [cascading deletion](write.en.md#deletion) at execution time. The plan omits the number of objects that will be deleted.

```text
EXPLAIN WRITE {
  CREATE NODE AS n SET code = 3;
  RETURN n._id
}
```

**Result** — physical write plan.

```plain
BeginIndexedBatch -> Write(CreateNode -> SetAttribute -> Project) -> ValidateResult -> Commit(sync)
```

## PROFILE and EXPLAIN ANALYZE

```ebnf
( PROFILE | EXPLAIN ANALYZE ) read
```

The query runs in full under the usual read limits. The server returns a table of measurements. The examples below show only the `rows` values for selected operators. To retrieve the data itself, run the read without a prefix. The snapshot may change between the two calls.

```text
PROFILE FROM EDGE AS e
WHERE e.hours IS NOT NULL
RETURN e.hours ORDER BY e.hours DESC LIMIT 1
```

**Result** — `Source = 3`, `Filter = 2`, `Query = 1`.

```text
EXPLAIN ANALYZE FROM NODE AS a
MATCH (a)-[e]->(b)
RETURN a.name AS city, COUNT(*) AS trips
GROUP BY city
```

**Result** — `Match = 3`, `Query = 2`.

## Reading a profile

| Column | Meaning |
|---|---|
| `operator` | Operation kind. All calls of the same kind are grouped together |
| `calls` | Number of calls to the measured code |
| `rows` | Rows emitted or values processed, depending on the operation |
| `work` | Work budget units consumed, including nested operations |
| `elapsed_ns` | Execution time in nanoseconds, including nested calls. Excludes compilation and response encoding |
| `bytes` | Lower bound on result size for `Query`. Peak buffer usage tracked for `Sort` and `AggregateOrDistinct`. `NULL` for other rows |
| `physical_plan` | Physical plan text in the `Query` row and `NULL` elsewhere |

| Operation | What `rows` counts |
|---|---|
| `Query` | Final result rows before profiling wraps the response. Work and elapsed time include preparation |
| `Prepare` | Opening the snapshot and preparing the visible graph inside the executor. No output rows |
| `Source` | Rows emitted by sources, including nested sources |
| `Match` | Traversal matches |
| `Filter` | Successful checks. Compare with `calls` to estimate the fraction that passed |
| `ReadRows` | Rows passed on for further processing |
| `Sort`, `AggregateOrDistinct` | Rows emitted by the corresponding stage |
| `ProjectCell`, `LoadAttribute` | Cells produced and properties found, respectively |

The profile omits operations with no calls. For example, if the attribute scan checks the condition itself, there may be no separate `Filter` row. Read total `work` and `elapsed_ns` from `Query`. Summing across all rows counts some work more than once. The `bytes` field cannot tell you the total process memory usage or the exact protobuf size.

## Limits

The `Metadata` field shows the language version, maximum query text and response sizes, timeout, maximum write row count, and maximum number of IDs for reads. See the [running server's configuration](configuration.en.md) for other values. The keys below belong to the `query` section except for the explicitly qualified `system` key.

| Resource | Settings | How to reduce usage |
|---|---|---|
| Input | `grpc_request_max_bytes`, `text_max_bytes`, `write_request_max_bytes` | Split large batches and move values into parameters. Parameters still count toward the message size |
| Compilation | `expression_max_depth`, `match_max_depth` | Simplify nested expressions or specify a shorter path |
| Execution | `work_budget`, `timeout_ms` | Narrow the initial selection or make the step filter more selective. The client deadline can expire sooner |
| Sorting and grouping | `sort_max_bytes` | Reduce the number of candidates or groups, key size, or offset |
| Collections and batches | `read_max_ids`, `write_max_rows`, `write_max_steps` | Split the list or selection, keeping in mind that each block commits separately |
| Single property record | `attribute_record_max_bytes` | Shorten the value or property name, allowing for record overhead |
| Output | `system.query_result_max_bytes` | Return IDs or individual fields, or use [pagination](query-results.en.md#keyset-pagination) |

A query that returns no rows can still be expensive. For example, a sequential scan for a missing value may check every record. If the server exceeds a limit while building the response inside `WRITE`, it rolls back the block's changes. If the client loses its connection after the commit, it may be unable to determine the outcome of the write.

## Error codes

With [RBAC](query-access.en.md) enabled, plans and profiles require `monitor`. The `EXPLAIN ACCESS` command checks a specific permission and requires `audit`.

| gRPC status | Interpretation |
|---|---|
| `Unauthenticated` | Check the username, secret, and session expiration |
| `PermissionDenied` | Access to the domain or action is denied. Check roles, file-based rules, and the owner policy |
| `InvalidArgument` | Invalid query text, name, parameter type, or conversion. Check the reported position and expected type |
| `NotFound` | The target of a change is missing. In an ordinary read, an ID lookup that finds no match yields an empty source or `NULL` |
| `FailedPrecondition` | The operation violates a write precondition, a schema constraint, or a restriction imposed by the replication mode |
| `Aborted` | Transaction conflict or catalog change after compilation. Retry the entire query with the original parameters |
| `ResourceExhausted` | A limit was reached. Check `ErrorInfo` and the stage where the operation failed |
| `DeadlineExceeded`, `Canceled` | The call timed out or was canceled. Determine the outcome of a write before retrying it |
| `Unavailable` | A replica is still loading, a protected replica (`slave`) cannot serve queries, or the server could not reload access settings |
| `DataLoss` | Unexpected or missing related data. Also check the [kind of a dynamic GraphID](read.en.md#owners-of-unknown-kind) |
| `Internal` | Unexpected execution failure. Save the parameters needed to reproduce it and check the log |

For `ResourceExhausted`, the `Query` handler adds `google.rpc.ErrorInfo` with the domain `metagraph-db`, reason, and stage. If the specific budget is known, `limit`, `used`, and `requested` are available. Possible reasons include `WORK_BUDGET`, `REQUEST_COMPILE_LIMIT`, and `ATTRIBUTE_RECORD_BYTES`. A transport failure before the handler runs may omit these fields. For a batch error, correlate `write_row`, `write_operation`, and `write_offset` in the [server log](operations.en.md).

[Executor metrics](../lib/db/queryexec/profile.go) · [Server error codes](../service/metadb/query.go) · [Transactions](transactions.en.md)
