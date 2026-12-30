# MDB Query 0.13 catalog

[MDB Query reference](query.en.md) · [Node and edge types](query-types.en.md) · [Writes](write.en.md) · [Русский](query-catalog.md)

The catalog stores definitions in the same database as the graph. A function calculates a value, a view returns rows, a type groups objects and specifies field requirements, and a constraint checks a condition on writes. Use `SHOW PROPERTIES` to see which properties **actually occur in the data**.

With [RBAC enabled](query-access.en.md), a simple name resolves in the active domain. A qualified name such as `mdm.Person` selects the definition from `mdm`. The active domain still determines which instances are visible. Views and functions run with the caller's privileges. `SHOW` commands respect access to definitions and data.

| Construct | Result |
| --- | --- |
| [CREATE FUNCTION](#create-function) | A scalar expression you can call by name |
| [CREATE VIEW and FROM VIEW](#create-view) | A stored read query and access to its columns |
| [CREATE TYPE](#entity-types) | An explicit or computed node or edge type |
| [CREATE CONSTRAINT](#property-constraints) | A `NOT NULL`, `TYPE`, `UNIQUE` or `CHECK` rule |
| [SHOW SCHEMA, FUNCTIONS, VIEWS, TYPES, CONSTRAINTS](#inspecting-the-schema) | A list of definitions and their text |
| [SHOW PROPERTIES](#show-properties) | Counts of values of each type by property and object kind |
| [DROP](#drop) | Removal of a definition after checking dependencies |

[Errors and limits](#errors-and-limits) · [Compatibility and upgrades](#compatibility-and-upgrades)

## General rules

- Run each query block in this chapter as a separate `Query` call. Start with an empty database with `machine_id = 1` and run the queries in order. Catalog commands stand alone. You cannot wrap them in `WRITE`, prefix them with `EXPLAIN` or combine multiple commands in one call. A trailing semicolon is allowed.
- Definition names are case-insensitive. Both `twice` and `Twice` appear as `TWICE` in the result. Names must be unique within each kind of definition. Two functions cannot share a name even if they take different numbers of arguments. A function and a view can share a name.
- Names follow the [identifier rules](query.en.md#query-text), with an exception for the word `Order` as a type name. Argument, binding and property names are case-sensitive.
- `CREATE` and `DROP` each return one row with three string columns, `action`, `kind` and `name`. The server applies the change atomically after checking the definition, its dependencies, applicable rules and response size. On error, the catalog remains unchanged.
- To replace a definition, drop its dependent definitions first, then the original definition. Recreate them in reverse order. Each command commits separately. For explicit types, account for the [loss of assignments on DROP](query-types.en.md#catalog-and-limitations).

## CREATE FUNCTION

```ebnf
CreateFunction = "CREATE" "FUNCTION" Identifier
                 "(" [ Identifier { "," Identifier } ] ")" "AS" FilterValue .
Call = Identifier "(" [ FilterValue { "," FilterValue } ] ")" .
```

Arguments are positional and their names must be unique within the definition. You cannot specify argument types, a return type or default values. A call must supply the declared number of arguments. Parentheses are required even for a function with no arguments.

The body evaluates as an [expression](query-expressions.en.md). Its scope includes the arguments and previously created functions. Scalar calculations, conversions and `CASE` are allowed. You cannot access the graph, use global parameters such as `$x`, run subqueries, traverse the graph or use recursion. To perform a calculation on a node field, pass its value when calling the function. Reserved built-in function names are unavailable.

The function body determines how it handles NULL. Specific input values can trigger conversion or arithmetic errors.

```text
CREATE FUNCTION twice(x) AS x * 2
```

**Result** — `action = CREATE, kind = FUNCTION, name = TWICE`.

```text
CREATE FUNCTION baseQty() AS 3
```

**Result** — `action = CREATE, kind = FUNCTION, name = BASEQTY`.

```text
CREATE FUNCTION total(qty, extra) AS twice(COALESCE(qty, 0)) + extra
```

**Result** — `action = CREATE, kind = FUNCTION, name = TOTAL`.

## CREATE VIEW

```ebnf
CreateView = "CREATE" "VIEW" Identifier "AS" ReadQuery .
ViewSource = "FROM" "VIEW" "(" Identifier ")" "AS" Identifier .
```

The body starts with `FROM` or a [typed MATCH](query-types.en.md#finding-an-edge-by-type). It can reference existing views, functions and types. You cannot use `WRITE`, `PROFILE`, `EXPLAIN`, the calling query's parameters or its outer bindings in a view definition. Views take no arguments.

The server stores the query text and runs it on the calling query's snapshot each time the view is read. Each view row becomes a map keyed by column name. The outer query can access these keys. Internal bindings remain local to the view.

A plain view that only projects node or edge IDs without filtering or ordering can stream one row at a time. An outer `LIMIT` can end that scan early. Unvisited records are not checked. For views with computed expressions, joins, grouping or sorting an outer `LIMIT` does not bound the intermediate result.

```text
CREATE VIEW amounts AS
FROM NODE AS n WHERE n.kind = 'item'
RETURN n.title AS label, total(n.qty, 1) AS quantity
```

**Result** — `action = CREATE, kind = VIEW, name = AMOUNTS`.

### Example with expected results

```text
WRITE {
  CREATE NODE AS a SET kind = 'item', title = 'A', qty = twice(baseQty());
  CREATE NODE AS b SET kind = 'item', title = 'B', qty = NULL;
  CREATE NODE AS c SET title = 'C';
  CREATE EDGE FROM a TO b AS e SET qty = 'pair';
}
```

**Result** — write succeeded, no rows returned.

```text
FROM VIEW(amounts) AS v
RETURN v.label, v.quantity
ORDER BY v.label
```

**Result** — `('A', 13)`, `('B', 1)`.

```text
CREATE VIEW bulk AS
FROM VIEW(amounts) AS v WHERE v.quantity > 1
RETURN v.label, v.quantity
```

**Result** — `action = CREATE, kind = VIEW, name = BULK`.

```text
FROM VIEW(bulk) AS b RETURN b.label
```

**Result** — `label = 'A'`.

## Entity types

When you declare a computed type, the server checks all matching objects. An explicit type applies only after assignment.

A separate chapter covers the full syntax for [CREATE TYPE](query-types.en.md#create-type), [creation with OF TYPE](query-types.en.md#of-type), [changing assignments](query-types.en.md#assigning-or-removing-an-explicit-type) and [looking up objects by type](query-types.en.md#from-type).

```text
CREATE TYPE Item ON NODE AS n WHERE n.kind = 'item' (title string NOT NULL, qty int)
```

**Result** — `action = CREATE, kind = TYPE, name = ITEM`.

```text
CREATE TYPE Parcel ON EDGE EXPLICIT (weight decimal NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = PARCEL`.

## Property constraints

```ebnf
CreateConstraint = "CREATE" "CONSTRAINT" Identifier
                   "ON" ( "NODE" | "EDGE" ) "AS" Identifier
                   [ "WHERE" Predicate ] "REQUIRE" Rule .
Rule = Identifier "." AttributeName [ "IS" ]
       ( "NOT" "NULL" | "TYPE" ScalarType | "UNIQUE" )
     | "CHECK" "(" Predicate ")" .
```

Specify one rule per definition. Independent checks require distinct names. In the property form, put the binding name from `AS` on the left, followed by a user-defined field. You cannot use the system field `_id`. You can omit `IS` before a field requirement. The `CHECK` form requires parentheses.

`ON` specifies the object kind. `WHERE` selects the objects to check. Without it, the rule applies to every object of that kind. If the selection condition evaluates to `FALSE` or unknown, the server skips the object. If a property change brings an object into the selection, the object must satisfy the rule in that same transaction.

`WHERE` and `CHECK` can read the current object's properties and ID and use literals, scalar expressions and comparisons. Traversals, lookups of other objects by ID, subqueries, stored function calls and external parameters are unavailable. To filter by the criteria of a named type, write the local property condition directly.

### NOT NULL

The field must exist and contain a non-NULL value. Zero and the empty string pass this check. Specify the value type requirement separately.

```text
CREATE CONSTRAINT item_title ON NODE AS n
WHERE n.kind = 'item' REQUIRE n.title IS NOT NULL
```

**Result** — `action = CREATE, kind = CONSTRAINT, name = ITEM_TITLE`.

### TYPE

The server checks the stored type of the property. It does not automatically convert the string `'6'` to an integer. The rule skips missing properties and NULL values. Valid [scalar type names](attribute-types.en.md) are `bool`, `string`, `int` or `int64`, `float` or `float64`, `decimal`, `date`, `datetime`, `duration`, `graph_id` and `bytes`. Fields in `CREATE TYPE` use the same names.

```text
CREATE CONSTRAINT item_qty ON NODE AS n
WHERE n.kind = 'item' REQUIRE n.qty TYPE int
```

**Result** — `action = CREATE, kind = CONSTRAINT, name = ITEM_QTY`.

### UNIQUE

Try the worked example. [Import a product by key without duplicates](property-keys.en.md).

The server checks uniqueness among objects that pass `WHERE`. Values of different types are distinct, such as the number 1 and the string `'1'`. Missing fields and explicit NULL values are excluded from the comparison.

Creating `UNIQUE` builds a property index over all entities of that kind. Multiple rules on the same property share this index. A write updates the affected owners in the same batch, checks candidates within each rule's scope and holds value locks until the transaction ends. A swap within a single `WRITE` is allowed when the final state satisfies all rules. Two rules on different properties enforce uniqueness independently.

An equality lookup in `MERGE` sees intermediate changes. A lookup with two visible matching objects fails even if a later step would have resolved the ambiguity. A simple property equality filter in `WHERE` can use this index for IDs, other projected fields, and `COUNT(*)`. Ranges and reads requiring access projections retain their scan path.

**Existing data.** The first write with legacy constraints builds missing indexes and validates the final graph in full. A direct graph mutation through the repository invalidates index readiness atomically. Reads fall back to scanning until indexes are rebuilt. Allow enough time and batch space for installation and rebuilding. Schedule these operations off peak. Exceeding a budget or the replication size limit aborts the entire transaction.

The first installation adds `/property-index-v1` to the directory format marker. Older binaries cannot open that directory, even after the last rule is dropped. Back up the database and upgrade all replicas first. Rolling back requires a compatible copy with subsequent changes accounted for.

```text
CREATE CONSTRAINT distinct_title ON NODE AS n
WHERE n.kind = 'item' REQUIRE n.title IS UNIQUE
```

**Result** — `action = CREATE, kind = CONSTRAINT, name = DISTINCT_TITLE`.

### CHECK

`CHECK` rejects only a false result. An unknown result is allowed. An error evaluating the expression aborts the query.

| Item's `qty` value | `NOT NULL` | `TYPE int` | `UNIQUE` on `qty` | `CHECK (n.qty > 0)` |
| --- | --- | --- | --- | --- |
| Missing field | Fails | Passes | Skipped | Passes |
| Explicit NULL | Fails | Passes | Skipped | Passes |
| 0 | Passes | Passes | Depends on other rows | Fails |
| 6 | Passes | Passes | Depends on other rows | Passes |

```text
CREATE CONSTRAINT positive_qty ON NODE AS n
WHERE n.kind = 'item' REQUIRE CHECK (n.qty > 0)
```

**Result** — `action = CREATE, kind = CONSTRAINT, name = POSITIVE_QTY`.

```text
CREATE CONSTRAINT edge_label ON EDGE AS e
REQUIRE CHECK (e.qty IS NULL OR e.qty = 'pair')
```

**Result** — `action = CREATE, kind = CONSTRAINT, name = EDGE_LABEL`.

### When checks run

`CREATE CONSTRAINT` checks existing data. If the data violates the rule, the server leaves it out of the catalog. For [WRITE](write.en.md), the server checks the final state before committing the entire block, including all batch rows. A violation rolls back the entire block. Direct calls to repositories from Go bypass MDB Query rules.

```text
WRITE {
  LET n = NODE('node-1:1');
  UPDATE n SET qty = 0;
  UPDATE n SET qty = 7;
  RETURN n.qty
}
```

**Result** — `qty = 7`.

## Inspecting the schema

```ebnf
ShowDefinitions = "SHOW" ( "SCHEMA" | "FUNCTIONS" | "VIEWS" | "TYPES" | "CONSTRAINTS" ) .
```

The server returns one row per definition in creation order. If there are no definitions, the table is empty. The `kind`, `name` and `definition` columns contain strings. For a view, `definition` contains the query following `AS`. For all other kinds, it contains the full text of the creation command.

`SHOW SCHEMA` includes all kinds of definitions. The other commands select one kind and return the same columns. To get the types of a single node, use [TYPES(n)](query-types.en.md#types). `SHOW` does not accept a trailing `WHERE`, `ORDER BY` or `LIMIT`.

```text
SHOW SCHEMA
```

**Result** — 12 rows. The first is `kind = FUNCTION, name = TWICE, definition = 'CREATE FUNCTION twice(x) AS x * 2'`.

```text
SHOW FUNCTIONS
```

**Result** — 3 rows named `TWICE, BASEQTY, TOTAL`.

```text
SHOW VIEWS
```

**Result** — 2 rows named `AMOUNTS, BULK`.

```text
SHOW TYPES
```

**Result** — 2 rows named `ITEM, PARCEL`.

```text
SHOW CONSTRAINTS
```

**Result** — 5 rows named `ITEM_TITLE, ITEM_QTY, DISTINCT_TITLE, POSITIVE_QTY, EDGE_LABEL`.

## SHOW PROPERTIES

```ebnf
ShowProperties = "SHOW" "PROPERTIES" [ "NODE" | "EDGE" ] .
```

The server counts stored values on a single data snapshot. Each combination of owner kind, property name and value type produces a separate row. Rows are sorted by `kind`, then `property`, then `type`. The first three columns are strings and `count` is an integer.

Explicit NULL produces a separate `null` row. The count excludes missing fields, system fields and type assignments. `NODE` and `EDGE` limit the scan to the selected kind. `SHOW PROPERTIES FRAGMENT` is unsupported.

```text
SHOW PROPERTIES
```

**Result** — 5 rows. For `qty`, the entries are `(EDGE, string, 1)`, `(NODE, int, 1)` and `(NODE, null, 1)`.

```text
SHOW PROPERTIES NODE
```

**Result** — 4 `NODE` rows for `(kind, string, 2)`, `(qty, int, 1)`, `(qty, null, 1)` and `(title, string, 3)`.

```text
SHOW PROPERTIES EDGE
```

**Result** — `kind = EDGE, property = qty, type = string, count = 1`.

## DROP

```ebnf
Drop = "DROP" ( ( "VIEW" | "FUNCTION" | "CONSTRAINT" ) Identifier | "TYPE" TypeName ) .
```

The server rejects a drop if other catalog entries depend on the definition. Drop dependent definitions first. Nodes, edges and property values remain intact. `DROP … IF EXISTS` is unsupported.

```text
DROP VIEW bulk
```

**Result** — `action = DROP, kind = VIEW, name = BULK`.

```text
DROP VIEW amounts
```

**Result** — `action = DROP, kind = VIEW, name = AMOUNTS`.

```text
DROP FUNCTION total
```

**Result** — `action = DROP, kind = FUNCTION, name = TOTAL`.

```text
DROP FUNCTION twice
```

**Result** — `action = DROP, kind = FUNCTION, name = TWICE`.

```text
DROP FUNCTION baseQty
```

**Result** — `action = DROP, kind = FUNCTION, name = BASEQTY`.

```text
DROP CONSTRAINT positive_qty
```

**Result** — `action = DROP, kind = CONSTRAINT, name = POSITIVE_QTY`.

```text
DROP TYPE Item
```

**Result** — `action = DROP, kind = TYPE, name = ITEM`.

## Errors and limits

| gRPC code | Example | What to check |
| --- | --- | --- |
| `InvalidArgument` | A call to `twice(1, 2)`, a reference to a missing view or a recursive function | Argument count, names and declaration order |
| `FailedPrecondition` | Duplicate definition, dropping a definition with dependent definitions or a rule violation | `SHOW SCHEMA`, data and dependencies between definitions |
| `NotFound` | `DROP` with a name that does not exist for that kind | Catalog object name and kind |
| `Aborted` | The catalog changed between name resolution and execution | Retry the entire query against the latest catalog |
| `ResourceExhausted` | The catalog, result, nesting depth or amount of work is too large | [Configured limits](configuration.en.md) and data size |
| `DeadlineExceeded` | Checking existing records took too long | Query deadline and size of the selection being checked |

`query.write_request_max_bytes` limits the size of the serialized catalog. `query.read_max_ids` limits the number of arguments per function and fields per type. `query.expression_max_depth` limits the nesting depth of function and view calls. `SHOW PROPERTIES` and `UNIQUE` are subject to the `query.work_budget` work limit and the `query.sort_max_bytes` memory limit. `system.query_result_max_bytes` limits response size.

## Compatibility and upgrades

- The server reports MDB Query 0.13 and gRPC API v2 through [Metadata](grpc.en.md). Existing 0.11 types remain computed types. You can [migrate to an explicit type](query-types.en.md#assigning-a-type-to-existing-orders).
- Queries in 0.13 can use the 0.11 gRPC schema with `QueryParameter.list`, `QueryParameter.map_value` and `QueryValue.list`. Names from `TYPES(n)` are transmitted through `QueryValue.list`. At the start of a projection, distinguish between [DISTINCT(xs) and DISTINCT (xs)](query-lambdas.en.md).
- Upgrade Workspace along with the server. The local compiler checks syntax. The server resolves stored names. Read-only mode also blocks `CREATE` and `DROP`.
- The catalog and explicit assignments are stored in Pebble metadata in both the `keys` and `blocks` layouts. The record format for nodes, edges and attributes remains unchanged.

If you stored a custom `TYPES` function in 0.11, calls to it retain their previous meaning. To access the built-in `TYPES(n)`, recreate the custom function under another name, update dependent definitions and drop the old function. Version 0.12 prevents you from creating a new function with the same name as the built-in.

Make a backup before upgrading. Upgrade all servers, including replicas, then upgrade the clients. An older server does not enforce newly introduced constraints on writes. Before routing writes to an older server, verify the schema and data separately.
