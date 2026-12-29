# WRITE — creating, updating and deleting data

[MDB Query reference](query.en.md) · [MATCH, MERGE, MOVE, COPY and REWIRE](query-writes.en.md) · [Grammar](metagraph-query.en.ebnf) · [Русский](write.md)

`WRITE` applies changes in a single transaction. Each command sees the results of earlier commands in the block. To apply one operation to multiple objects, choose a form based on how you specify the targets.

| Source of targets | Form | Rows produced by `RETURN` |
|---|---|---|
| Known GraphID or object being created | [WRITE](#write-block) | One for the entire block |
| Rows supplied by the application | [WRITE FOR](#batch-writes) | One per input row |
| Condition or graph pattern in the database | [WRITE with MATCH](query-writes.en.md#updating-each-target-once) | One per distinct target, possibly zero |
| Single property key | [MERGE](query-writes.en.md#creating-objects-by-key) inside `WRITE` | As for the enclosing block. Two matches cause an error |

**Commands** · [LET and references](#referencing-existing-objects) · [CREATE NODE and EDGE](#creating-nodes-and-edges) · [SET and UPDATE](#setting-multiple-properties-in-one-command) · [REMOVE a property](#removing-a-property) · [CREATE FRAGMENT](#ownership-and-membership) · [ADD and REMOVE a member](#changing-membership) · [Types](#assigning-types) · [DELETE and CASCADE](#deletion) · [RETURN](#write-results) · [Limits](#limits-and-rollback)

**Sample data.** In a new database with `machine_id = 1`, run the [route creation block](model.en.md#create-a-route-in-one-transaction) once. Then run the examples in this chapter in order, each as a separate query. Before running a query that has a JSON map, paste the map into [Workspace parameters](query-parameters.en.md) and clear it afterward. For brevity, results show objects by GraphID. The numbers in your database may differ.

## Writing nested objects

Run this standalone example on a fresh database with MDB Query 0.13. See [nesting operators](fragments.en.md#nesting-operators) for the read queries.

```text
WRITE {
  CREATE NODE AS shop SET name='Shop';
  CREATE NODE IN shop AS checkout SET name='Checkout';
  CREATE NODE IN shop AS bank SET name='Bank';
  CREATE EDGE FROM checkout TO bank IN shop AS payment SET name='Pay';
  ADD [payment] >> (bank);
  CREATE EDGE FROM checkout TO bank IN payment AS step SET name='Step';
  CREATE NODE IN step AS event SET name='Sign';
  RETURN payment._id AS paymentId, step._id AS stepId
}
```

`IN` takes a bound owner, `NODE(id)` or `EDGE(id)`. The first inclusion creates the owner's fragment in the same transaction. Creating it requires `ALTER STRUCTURE`. Inclusion requires `EXPAND` and `INCLUDE` on the owner and `REFERENCES` on the member.

Within a block, use bound names for one direct pair. `ADD IF NOT EXISTS (bank) << [payment]` skips a duplicate. `REMOVE IF EXISTS [payment] >> (bank)` skips an absent inclusion and leaves the object intact. Strict forms fail on those conditions. `MOVE [step] << [payment] TO (shop)` requires an existing source inclusion and an absent destination inclusion. Removal requires `EXPAND` and `EXCLUDE` on the owner and a visible member. Failures roll back the entire block. A final `MATCH [payment] >>{1,2} (x) UPDATE x SET checked=TRUE` starts at the bound edge and updates each matched node once.

## WRITE block

```ebnf
WriteQuery = "WRITE" [ "FOR" Identifier "IN" parameter ]
             "{" { LetCommand ";" }
             ( Mutation ";" { WriteCommand ";" } [ MatchMutation ";" ]
             | MatchMutation ";" )
             [ "RETURN" WriteProjection { "," WriteProjection } [ ";" ] ] "}" [ ";" ] .
WriteCommand = LetCommand | Mutation .
Mutation = CreateCommand | UpdateCommand | AddCommand | RemoveCommand
         | DeleteCommand | MergeCommand | MoveCommand | CopyCommand | RewireCommand .
CreateCommand = CreateNode | CreateEdge | CreateFragment .
AddCommand = AddMember | AddType .
RemoveCommand = RemoveMember | RemoveType | RemoveAttribute .
MergeCommand = MergeNode | MergeEdge .
```

- End every mutation and `LET` command with `;`, including the last one before `}` or `RETURN`. The semicolon is optional after the `RETURN` projection and after the entire block.
- Include at least one mutation. A `LET` followed only by `RETURN` is invalid in a write block. Use [FROM](read.en.md) to read data.
- You can also use `LET` after creating an object. A block allows at most one `MATCH` command that modifies data, and it must be the last command. This restriction does not apply to a nested `WITH MEMBERS { MATCH … }` selection.
- You cannot nest another `WRITE` or a catalog declaration. Submit `CREATE TYPE`, `CREATE CONSTRAINT`, `CREATE VIEW` and `CREATE FUNCTION` as separate calls.

```text
WRITE {
  CREATE NODE AS n SET code = 'S1', seats = 20;
  UPDATE n SET seats = int(n.seats) - 2;
  RETURN n._id AS stationId, n.seats AS free
}
```

**Result** — `stationId = node-4:1, free = 18`.

## Referencing existing objects

```ebnf
LetCommand = "LET" Identifier "=" WriteLookup .
WriteLookup = ( "NODE" | "EDGE" | "FRAGMENT" | "FRAGMENT_BY_ID" ) "(" WriteID ")" .
WriteID = parameter | string | RowField | "GRAPH_ID" "(" FilterValue ")" .
RowField = Identifier "." word .
```

`LET` checks that the object exists and binds it to a name for the rest of the current iteration. A missing object yields `NotFound`. Use a new name on the left. The right side requires a lookup by ID. You cannot assign an existing alias or an arbitrary expression.

| Position in the syntax | Allowed reference |
|---|---|
| `NodeReference`, edge endpoints | Bound node name or `NODE(id)` |
| `EdgeReference`, edge to move | Bound edge name or `EDGE(id)` |
| `MetaReference`, owner, member or assignment target | Either of the preceding forms |
| `FragmentReference`, fragment | Fragment name, `FRAGMENT(id)` or `FRAGMENT_BY_ID(id)` |
| `EntityReference`, object to delete | Any of the above |

The compiler checks that the GraphID kind matches the function. For example, `NODE` rejects an edge ID. For a direct reference, use a canonical string, a typed GraphID, a constant such as `graph_id('node-1:1')` or a GraphID column in `WRITE FOR`. A dynamic field such as `NODE(e._from)` cannot serve as a write target. If the node is already bound, use its name. Parameter and binding names are case-sensitive.

```json
{"id":{"graphId":"node-1:1"}}
```

```text
WRITE {
  LET city = NODE($id);
  LET route = EDGE('edge-1:1');
  LET detail = FRAGMENT_BY_ID('fragment-1:1');
  UPDATE route SET origin = city.name;
  RETURN route.origin, detail._id AS detailId
}
```

**Result** — `origin = 'Moscow', detailId = fragment-1:1`.

## Creating nodes and edges

```ebnf
CreateNode = "CREATE" "NODE" [ OfType ] "AS" Identifier [ SetClause ] .
CreateEdge = "CREATE" "EDGE" [ OfType ] "FROM" NodeReference "TO" NodeReference
             "AS" Identifier [ SetClause ] .
OfType = "OF" "TYPE" TypeName { "," TypeName } .
```

`CREATE` allocates a new GraphID each time it runs. Two nodes can have identical properties and two edges can share both endpoints if the catalog rules allow it. To look up an object by key before creating it, use [MERGE](query-writes.en.md#creating-objects-by-key).

The required `AS` clause names the new object. The name must be unique within the block and is available even in the object's own `SET` clause. Both endpoint nodes must exist when you create an edge. The edge points from the node in `FROM` to the node in `TO`. Both endpoints can be the same node, forming a self-loop. If you omit `SET`, the object starts with no user-defined properties. To change the endpoints while keeping the edge ID, use [REWIRE](query-writes.en.md#rewire).

```text
WRITE {
  CREATE NODE AS station SET name = 'Station';
  CREATE EDGE FROM NODE('node-1:1') TO station AS way SET minutes = 15;
  CREATE EDGE FROM station TO station AS loop;
  RETURN station, way, loop
}
```

**Result** — `station = node-5:1, way = edge-4:1, loop = edge-5:1`.

## Setting multiple properties in one command

```ebnf
UpdateCommand = "UPDATE" [ "IF" "EXISTS" ] MetaReference SetClause .
SetClause = "SET" ( Assignment { "," Assignment } | WriteMap | parameter ) .
Assignment = [ Identifier "." ] AttributeName "=" AttributeValue .
WriteMap = "{" AttributeName ":" AttributeValue { "," AttributeName ":" AttributeValue } "}" .
AttributeName = word | string .
```

Use `SET` after `CREATE NODE`, `CREATE EDGE`, `MERGE`, `COPY` for a node or edge, or the target of `UPDATE`. Fragments have no properties. An assignment adds a missing key or replaces its value. Keys omitted from the list retain their values.

### Comma-separated assignments

Assignments run from left to right. Each expression sees the results of previous assignments. The prefix before the dot must match the target name. In `UPDATE NODE($id) SET qty = 10`, a prefix is invalid. A single `SET` cannot specify a key twice, even as `qty` and `n.qty`. A subsequent command can change the same key.

A value must be a scalar or `NULL`. You can use literals, parameters, batch columns, properties of bound objects, their `_id` fields, conversions and calculations that yield scalars. A property cannot store an object, list or map. The name `_id` is protected. Enclose names containing punctuation or spaces in single quotes. Avoid [system field names](model.en.md) for user-defined properties.

**Type of an existing value.** You cannot replace an integer with a string in a single assignment. An explicit `NULL` is compatible with any type. To change the type, first set the property to `NULL` or remove it, then set it again. The final value must satisfy the [catalog rules](query-catalog.en.md#property-constraints).
```text
WRITE {
  CREATE NODE AS n SET qty = 10, foo = 'bar';
  UPDATE n SET n.qty = 20, label = string(n.qty), 'place code' = 'A1';
  RETURN n.qty, n.foo, n.label, n.'place code' AS seat
}
```

**Result** — `qty = 20, foo = 'bar', label = '20', seat = 'A1'`.

### Maps and parameters

A map written in the query evaluates fields in the order given. A `mapValue` parameter applies fields in key name order. Both forms require at least one field. Omit the target prefix from map keys.

```json
{"attrs":{"mapValue":{"values":{"rank":{"integerValue":"2"},"active":{"boolValue":true}}}}}
```

```text
WRITE {
  CREATE NODE AS n SET {name: 'Terminal', rank: 1};
  UPDATE n SET $attrs;
  RETURN n.name, n.rank, n.active
}
```

**Result** — `name = 'Terminal', rank = 2, active = TRUE`.

### Conditional updates

`UPDATE IF EXISTS` skips a missing node or edge. A plain `UPDATE` aborts the block with `NotFound` in that case. An invalid GraphID or a conversion error while updating an existing target aborts either form. Without `RETURN`, the server returns no rows.
```text
WRITE {
  UPDATE IF EXISTS NODE('node-900000:1') SET status = 'new';
  UPDATE NODE(graph_id('node-2:1')) SET visited = TRUE;
}
```

**Result** — 0 rows. Node `node-2:1` now has `visited = TRUE`.

## Removing a property

```ebnf
RemoveAttribute = "REMOVE" [ "IF" "EXISTS" ] Identifier "." AttributeName .
```

This form requires a bound node or edge. First bind an existing object with `LET`. If the key is missing on an existing object, the command succeeds. `IF EXISTS` also allows a previously bound object to have been deleted by this point. The preceding `LET` still checks that the object exists.

`REMOVE` deletes the key, whereas `SET … = NULL` retains the key with the value `NULL`. `IS MISSING` is true only for a missing key. `IS NULL` is true in both cases. See [presence checks](query-predicates.en.md).
```text
WRITE {
  CREATE NODE AS n SET old = 7, spare = 8;
  REMOVE n.old;
  REMOVE IF EXISTS n.old;
  UPDATE n SET spare = NULL;
  RETURN n
}
```

**Result** — `node-8:1` with a single property, `spare = NULL`.

## Ownership and membership

```ebnf
CreateFragment = "CREATE" "FRAGMENT" [ "IF" "NOT" "EXISTS" ] "FOR" MetaReference
                 [ "WITH" "MEMBERS" ( parameter | MemberSelection ) ] "AS" Identifier .
MemberSelection = "{" WriteSelection "RETURN" Identifier "}" .
```

`FOR` specifies the owner, either a node or an edge. Each owner can have only one fragment. The owner does not automatically become a member. Without `WITH MEMBERS`, the new fragment is empty. The `AS` clause binds the fragment itself. Use `ADD`, `REMOVE` and `MOVE` to change membership. The `SET` clause is unavailable.

If the owner already has a fragment, plain creation fails. The `IF NOT EXISTS` form binds the existing fragment and preserves its membership. The `WITH MEMBERS` clause applies only when a new fragment is created. In both cases, the server checks syntax and parameter types before execution.

```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner AS f;
  CREATE FRAGMENT IF NOT EXISTS FOR owner AS same;
  RETURN f._id AS created, same._id AS reused
}
```

**Result** — `created = fragment-2:1, reused = fragment-2:1`.

### List of GraphIDs

The `graphIds` parameter lists existing nodes and edges. Adding an edge does not add its endpoints. A duplicate ID causes a membership error and rolls back the block. An empty list creates an empty fragment.
```json
{"ids":{"graphIds":{"ids":["node-1:1","edge-1:1"]}}}
```

```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS $ids AS f;
  RETURN f._id AS groupId
}
```

**Result** — `fragment-3:1`.

### Selecting members

The inner `MATCH` sees the changes already made in the block. Its `RETURN` selects exactly one bound node or edge name. Multiple matches with the same GraphID produce a single membership. See the [MATCH section](query-writes.en.md#updating-each-target-once) for selection rules.
```text
WRITE {
  CREATE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS {
    MATCH EDGE AS e WHERE e.hours IS NOT NULL RETURN e
  } AS f;
  RETURN owner, f
}
```

**Result** — `owner = edge-6:1, f = fragment-4:1`.

## Changing membership

```ebnf
AddMember = "ADD" [ "IF" "NOT" "EXISTS" ] MetaReference "TO" FragmentReference .
RemoveMember = "REMOVE" [ "IF" "EXISTS" ] MetaReference "FROM" FragmentReference .
```

`ADD` creates a direct membership and `REMOVE` removes it. Memberships in other fragments remain intact. To nest a fragment, add the node or edge that owns it.

Adding a member twice or removing a missing membership yields `FailedPrecondition`. `ADD IF NOT EXISTS` skips duplicate additions but requires both objects to exist. `REMOVE IF EXISTS` allows the membership, member or fragment to be missing. Use [MOVE](query-writes.en.md#move) to transfer a member.
```text
WRITE {
  CREATE NODE AS owner;
  CREATE NODE AS child;
  CREATE FRAGMENT FOR owner AS f;
  ADD child TO f;
  ADD IF NOT EXISTS child TO f;
  ADD EDGE('edge-1:1') TO f;
  REMOVE child FROM f;
  REMOVE IF EXISTS child FROM f;
  RETURN owner, f, child
}
```

**Result** — `owner = node-11:1, f = fragment-5:1, child = node-12:1`.

## Assigning types

```ebnf
AddType = "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" MetaReference .
RemoveType = "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" MetaReference .
```

`OF TYPE` accepts one or more comma-separated names. Nodes take node types and edges take edge types. Removing a type leaves the object and its properties intact.

- For an `EXPLICIT` type, the assignment is stored separately from the properties. By default, assigning the same type twice or removing an unassigned type fails. `IF NOT EXISTS` allows a repeated assignment to an existing object. `REMOVE IF EXISTS` also allows the target to be missing.
- For a computed type in `OF TYPE`, the server checks the condition immediately after the inline `SET`. The condition does not supply field values. `ADD TYPE` and `REMOVE TYPE` do not apply to computed types.
- The server checks required fields and field types at commit. After assigning a type, you can fill in missing fields with a subsequent command in the same block. To modify multiple objects, use [assignment by selection](query-writes.en.md#assigning-and-removing-types-by-selection).

Create two [explicit types](query-types.en.md) in separate queries.

```text
CREATE TYPE Stop ON NODE EXPLICIT (name string NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = STOP`.

```text
CREATE TYPE Service ON EDGE EXPLICIT (minutes int NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = SERVICE`.

```text
WRITE {
  CREATE NODE OF TYPE Stop AS a SET name = 'A';
  CREATE NODE AS b SET name = 'B';
  ADD TYPE Stop TO b;
  ADD IF NOT EXISTS TYPE Stop TO b;
  CREATE EDGE OF TYPE Service FROM a TO b AS e SET minutes = 15;
  REMOVE TYPE Stop FROM b;
  REMOVE IF EXISTS TYPE Stop FROM b;
  RETURN TYPES(a) AS firstTypes, TYPES(b) AS lastTypes, TYPES(e) AS edgeTypes
}
```

**Result** — `firstTypes = ['STOP'], lastTypes = [], edgeTypes = ['SERVICE']`.

## Deletion

```ebnf
DeleteCommand = "DELETE" [ "IF" "EXISTS" ] EntityReference [ "CASCADE" ] .
```

You can repeat a deletion by ID even without `IF EXISTS`. A preceding `LET n = NODE($id)` still requires the node to exist. Use a direct reference to make a deletion repeatable. In `RETURN`, the name of a deleted object yields `NULL`, while `_id` still gives its former GraphID.

| Target | Deleted without `CASCADE` | Preserved |
|---|---|---|
| Fragment | The fragment, its link to the owner and all direct memberships | The owner and member objects |
| Edge | The edge, its properties, type assignments, memberships in other fragments and its own fragment | The endpoints and other members of its own fragment |
| Node | The node, its properties, type assignments, memberships, its own fragment and all incident edges with their associated data | Neighboring nodes |

```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE EDGE FROM a TO b AS e;
  CREATE FRAGMENT FOR e AS f;
  ADD b TO f;
  DELETE a;
  DELETE IF EXISTS e;
  RETURN a._id AS oldId, a, b, e, f
}
```

**Result** — `oldId = node-15:1, a = NULL, b = node-16:1, e = NULL, f = NULL`.

### Cascading deletion

`CASCADE` also deletes members of the deleted fragments and continues through their own fragments. A shared member disappears from **all** other fragments, and deleting a node also deletes its incident edges. The server processes each object only once, even if it reaches the object multiple times. A cascading deletion that targets a fragment directly protects its owner. If the cascade reaches that owner, the entire block fails with `FailedPrecondition`.

```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE FRAGMENT FOR a AS f;
  ADD b TO f;
  DELETE f CASCADE;
  RETURN a, b, f
}
```

**Result** — `a = node-17:1, b = NULL, f = NULL`.

Before a cascading deletion, check [direct members and the fragments they belong to](fragments.en.md). [EXPLAIN](query-profile.en.md) builds a plan without running it, checking whether objects exist or listing the effects of the cascade.

```text
EXPLAIN WRITE {
  DELETE FRAGMENT('fragment-1:1') CASCADE;
}
```

**Result** — `logical = Write(DeleteEntity), physical = BeginIndexedBatch -> Write(DeleteEntity) -> ValidateResult -> Commit(sync)`.

## Write results

```ebnf
WriteProjection = Expression [ "AS" Identifier ] .
```

`RETURN` produces a row after the commands in the current iteration finish. You can use bound objects, their `_id` fields, user-defined properties, batch row values and expressions, including `TYPES(n)`. Use `AS` for calculations. Column names must be unique, as in `a._id AS sourceId, b._id AS targetId`. To get the endpoints of an edge or the owner of a fragment, return the entire object. A write block does not support a direct projection such as `RETURN e._from`.

This projection does not support aggregates over the rows of the block, `GROUP BY`, `ORDER BY`, `OFFSET` or `LIMIT`. To group or sort stored data, run a separate read after the write.

```text
WRITE {
  CREATE NODE AS n SET pieces = 3, price = decimal('19.95');
  RETURN n._id, n.pieces, decimal(n.pieces) * decimal(n.price) AS amount
}
```

**Result** — `_id = node-19:1, pieces = 3, amount = 59.85`.

## Batch writes

```ebnf
BatchHead = "WRITE" "FOR" Identifier "IN" parameter .
```

The parameter must be a `rowBatch` table. A regular block in braces follows the header. In each iteration, `r` denotes the current row. Access its fields as `r.name`, `r.age` and so on. Each iteration binds object names afresh. These names must differ from the row name. Changes from previous rows are already visible and remain part of the same [transaction](transactions.en.md).

An empty table with a valid schema produces zero rows. A conversion error in any row rolls back the entire batch. The `nullable(…)` function returns `NULL` on a conversion error.
```json
{
  "rows": {
    "rowBatch": {
      "columns": [
        {"name":"name","type":"QUERY_INPUT_TYPE_STRING"},
        {"name":"age","type":"QUERY_INPUT_TYPE_STRING"}
      ],
      "rows": [
        {"values":[{"stringValue":"Irina"},{"stringValue":"31"}]},
        {"values":[{"stringValue":"Anton"},{"stringValue":"?"}]}
      ]
    }
  }
}
```

```text
WRITE FOR r IN $rows {
  CREATE NODE AS n SET name = r.name, age = nullable(int(r.age));
  RETURN n.name, n.age
}
```

**Result** — `(name = 'Irina', age = 31)`, `(name = 'Anton', age = NULL)`.

### rowBatch schema

In Workspace, supply a JSON map. In gRPC, use the `typedParameters` field and omit `$` from the parameter name. Column names must be unique simple identifiers. Supply exactly one cell per column in each row, in schema order. Cells cannot contain lists, maps or objects. The [scalar parameter rules](query-parameters.en.md) apply to string representations of numbers, time values and bytes.

| Suffix after `QUERY_INPUT_TYPE_` | JSON cell field | Value |
|---|---|---|
| `GRAPH_ID` | `graphId` | `"node-1:1"` |
| `STRING` | `stringValue` | `"Moscow"` |
| `INT64` | `integerValue` | `"42"` |
| `FLOAT` | `floatValue` | `1.5` |
| `DECIMAL` | `decimalValue` | `"19.95"` |
| `BOOL` | `boolValue` | `true` |
| `DATE` | `dateValue` | `"2026-01-01"` |
| `DATETIME` | `datetimeValue` | `"2026-01-01T12:00:00Z"` |
| `DURATION` | `durationValue` | `"2h30m"` |
| `BYTES` | `bytesValue` | `"AQI="` in Base64 |
| `NULL` | `null` | `true` |

You can pass a `{"null":true}` cell in a column of any type. To identify a target, each row must supply a non-empty GraphID of the same expected kind. You cannot use the column for `NODE(r.id)` in `EDGE(r.id)` as well. A `graphIds` list cannot substitute for a table.

### Multiple changes to one object

The server processes repeated GraphIDs in input row order. `RETURN` captures the values at the end of each iteration. After commit, the database holds the result of the last iteration for each object.
```json
{
  "rows": {"rowBatch": {
    "columns": [
      {"name":"id","type":"QUERY_INPUT_TYPE_GRAPH_ID"},
      {"name":"delta","type":"QUERY_INPUT_TYPE_INT64"}
    ],
    "rows": [
      {"values":[{"graphId":"node-1:1"},{"integerValue":"3"}]},
      {"values":[{"graphId":"node-1:1"},{"integerValue":"2"}]}
    ]
  }}
}
```

```text
WRITE FOR r IN $rows {
  LET city = NODE(r.id);
  UPDATE city SET visits = COALESCE(int(city.visits), 0) + r.delta;
  RETURN city.name, city.visits
}
```

**Result** — `(name = 'Moscow', visits = 3)`, `(name = 'Moscow', visits = 5)`.

## Limits and rollback

| Setting | What it limits |
|---|---|
| `query.write_max_rows` | The number of input batch rows and, separately, the total number of selected targets across all iterations. The default is 4,096 for each check |
| `query.write_max_steps` | Total steps across all iterations. The default is 65,536 |
| `query.write_request_max_bytes` | Entire write message, including parameters. The default is 3 MiB |
| `query.attribute_record_max_bytes` | A single property record, including its header and name. The default is 64 KiB |
| `system.query_result_max_bytes` | Entire response. The default is 64 MiB |

`LET` consumes no write steps. Creating an object, setting each property in `SET`, specifying each name in `OF TYPE`, adding or removing a membership, assigning or removing a type, deleting an object and rewiring an edge each cost one step. `MOVE` costs two. A conditional skip also counts. At compile time, the server counts known operations for each row, including the `WITH MEMBERS $ids` list. At runtime, it also counts actual changes to selected targets, memberships, copied properties and writing a new `MERGE` key. A cascade affects many storage records and consumes a separate work budget. See the [full table of limits](configuration.en.md).

| gRPC code | Example and action |
|---|---|
| `InvalidArgument` | Unknown binding, incompatible batch schema or wrong GraphID kind. Correct the query or input data |
| `NotFound` | Missing required target of `LET` or `UPDATE`, or a missing edge endpoint. Check the ID |
| `FailedPrecondition` | Type rule violation, duplicate membership or ambiguous `MERGE` key. Check the graph state |
| `ResourceExhausted` | The batch, response or amount of work is too large. Reduce the row count or narrow the projection |
| `Aborted` | Transaction conflict or catalog change. Retry the entire query against the latest state |

The server checks [constraints](query-catalog.en.md#property-constraints) and response size before commit. If the last command fails or the response exceeds the limit, the server also rolls back earlier changes. If the client disconnects or times out before receiving confirmation, check the database state first. Retrying `CREATE` blindly can produce duplicates. If you split a batch, each part commits separately.

[Selection-based writes and edge operations](query-writes.en.md) · [Transactions and retries](transactions.en.md) · [MDB Query reference](query.en.md)

## Write timing

Set gRPC request metadata `metagraph-write-timing` to `1` for a successful commit breakdown. Trailer names start with `metagraph-write-`. Fields ending in `-ns` contain integer nanoseconds.

| Suffix | Interval |
| --- | --- |
| `attempts` | Number of storage write attempts |
| `storage-ns` | Total time in storage, including retries and cleanup |
| `execute-ns` | Transaction body, including lock acquisition |
| `finalize-ns` | Final checks and flushing pending updates into the batch |
| `publication-ns` | Publication, including queueing and sync completion |
| `admission-wait-ns` | Portion of publication spent waiting for group admission |
| `release-ns` | Releasing locks |
| `release-wait-ns` | Portion of release spent waiting for the lock table mutex |

The existing `commit-ns` and `commit-wait-ns` fields remain available. In standalone mode they describe Pebble commit time and the wait included in it. On a primary the first covers the entire coordinator call, the second is zero. Sum only execute, finalize, publication and release to avoid double counting. RPC duration also includes query parsing and transport.

### Snapshot publication

Ordinary reads pin the last published generation. During WAL sync new readers can immediately use the previous version. Following a successful write response, a new read on the same instance sees that write or a later state. Long reads retain older versions until the last reference is released.

Standalone groups admit up to 32 ready batches and 8 MiB combined. A larger single batch runs alone. If multiple queued batches together fit in 4 KiB, the server merges the selected group into a single Pebble commit. Otherwise each batch commits separately. Success responses follow publication of the whole group. There is no batching timer. For merged batches, `commit-ns` and `commit-wait-ns` describe the shared commit. [Replication](replication.en.md) preserves individual transaction positions.

For simple field projections by literal ID without parameters, catalog binding or an RBAC session, the server reuses up to 256 plans with at most 1,024 bytes of text each. Changed limits trigger recompilation. Each invocation reads its own snapshot. During write requests the service limits concurrent execution of these projections to half of GOMAXPROCS rounded down, with a minimum of one. Queued reads respect cancellation and deadlines.
