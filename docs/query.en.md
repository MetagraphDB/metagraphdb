# MDB Query 0.13 · Language reference

[Documentation](README.en.md) · [Command and function index](query-index.en.md) · [EBNF grammar](metagraph-query.en.ebnf) · [Language contract](query-contract.en.md) · [Русский](query.md)

The [read query grammar](#clause-order-in-read-queries) shows the order of clauses. Each chapter covers syntax, usage rules and examples with expected results.

Use `>>` and `<<` for nested nodes and edges. [Find and move a node inside an edge](nesting.en.md).

## Language constructs

| Section | Syntax and rules |
|---|---|
| 01 · [Query text](#query-text) | Unit of execution, clause order, names, comments, literals, precedence |
| 02 · [Parameters](query-parameters.en.md) | `$name`, Workspace and gRPC values, lists, maps, tables |
| 03 · [Sources and fields](read.en.md) | `FROM`, `AS`, `NODE`, `EDGE`, `FRAGMENT`, `METAGRAPH`, `ENTITIES`, `TYPE`, `VIEW`, GraphID |
| 04 · [Results and pagination](query-results.en.md) | `RETURN`, column names, `DISTINCT`, `ORDER BY`, `OFFSET`, `LIMIT` |
| 05 · [Value types](attribute-types.en.md) | Constructors, conversions, precision, `nullable`, `NULL` |
| 06 · [Expressions and functions](query-expressions.en.md) | Arithmetic, strings, time, value selection, `CASE` |
| 07 · [Conditions](query-predicates.en.md) | `WHERE`, comparisons, logic, missing properties, string search |
| 08 · [Graph patterns](paths.en.md) | `MATCH`, directions, name reuse, types, property maps, `EXISTS`, `COUNT { … }` |
| 09 · [Paths](query-paths.en.md) | `WALK`, `ACYCLIC`, `TRAIL`, `CYCLE`, `SHORTEST`, weights, step filters and path functions |
| 10 · [Membership and nesting](fragments.en.md) | `>>`, `<<`, `MEMBER`, `IN FRAGMENT`, `NESTED`, `OCCURRENCE`, `CONTAINING`, depth |
| 11 · [Fragment operations](query-fragments.en.md) | Boundaries, `SUBGRAPH`, ancestors, chains, cycles, comparing and combining member sets |
| 12 · [Set predicates](query-sets.en.md) | `CONTAINS ALL / ANY / NONE / EXACTLY`, `SUBSET OF`, `INTERSECTS` |
| 13 · [Patterns inside fragments](query-fragment-patterns.en.md) | `CONTAINS PATTERN`, `EXISTS { IN FRAGMENT … }`, transitive search |
| 14 · [Read stages and row operations](query-pipeline.en.md) | `OPTIONAL MATCH`, `WITH`, `UNWIND`, `CALL`, `UNION`, `INTERSECT`, `EXCEPT` |
| 15 · [Collections](query-lambdas.en.md) | Lists, maps, quantifiers, `FILTER`, `MAP`, `REDUCE`, `FLATTEN`, deduplication |
| 16 · [Subqueries](query-subqueries.en.md) | Outer names, `IN`, `EXISTS`, `SCALAR`, `COLLECT { … }`, row count |
| 17 · [Groups and aggregates](query-aggregation.en.md) | `GROUP BY`, `HAVING`, `COUNT`, `SUM`, `AVG`, `MIN`, `MAX`, `COLLECT(…)` |
| 18 · [Writes](write.en.md) | `WRITE`, `FOR`, `LET`, `CREATE`, `UPDATE`, `SET`, `ADD`, `REMOVE`, `DELETE`, `CASCADE` |
| 19 · [Writes from query results](query-writes.en.md) | `MATCH` in writes, `MERGE`, `MOVE`, `COPY`, `REWIRE`, conditional changes |
| 20 · [Node and edge types](query-types.en.md) | `CREATE TYPE`, `EXPLICIT`, `OF TYPE`, `IS TYPE`, `TYPES`, `:Type`, assigning and removing types |
| 21 · [Catalog and constraints](query-catalog.en.md) | `FUNCTION`, `VIEW`, `CONSTRAINT`, `REQUIRE`, `CHECK`, `UNIQUE`, `SHOW`, `DROP` |
| 22 · [Query plans and diagnostics](query-profile.en.md) | `EXPLAIN`, `PROFILE`, `EXPLAIN ANALYZE`, cost, limits and errors |
| 23 · [Access control](query-access.en.md) | `LOGIN`, `GRANT`, `REVOKE`, `DOMAIN`, `POLICY`, `EXPOSE`, `UNEXPOSE`, `EXPLAIN ACCESS` |

## How to read this reference

Keywords appear in uppercase in syntax descriptions. For example, `RETURN [ DISTINCT ] expression` allows both `RETURN n.name` and `RETURN DISTINCT n.name`.

| Notation | Meaning |
|---|---|
| `RETURN`, `"RETURN"` | Case-insensitive keyword. Omit the double quotes shown in the grammar |
| `name`, `Identifier`, `ReadQuery` | Supply a name or construct that follows the corresponding [grammar rule](metagraph-query.en.ebnf) |
| `[ … ]` | Optional part |
| `{ … }` | Repeat zero or more times |
| `( … )`, `A \| B` | Grouping and a choice between alternatives |
| `"("`, `"{"`, `","` | Include the literal character in the query |

You can copy a complete example query as written. Any JSON preceding it supplies the [parameters](query-parameters.en.md). The **Result** line lists values in `RETURN` column order. Parentheses delimit rows with multiple columns. Objects, plans and large results may be abbreviated. Without `ORDER BY`, row order is generally unspecified.

The read examples use the [route graph](model.en.md#create-a-route-in-one-transaction). To reproduce the exact IDs, [start the server from source and open Workspace](getting-started.en.md) with a fresh database and `machine_id = 1`. Run **one** route creation block from the data model chapter. The demo database contains different data. For examples that modify the graph or catalog, follow the prerequisites at the start of the relevant section.

Nesting operators are available from MetagraphDB 6.0.0 (MDB Query 0.13). MetagraphDB 5.6.1 supports 0.12. [Metadata](grpc.en.md) reports the language version. [Access control commands](query-access.en.md) are available when RBAC is enabled.

## Query text

Each `Query` call accepts one top-level statement. Line breaks do not separate commands. A single trailing semicolon is optional. Inside `WRITE`, end each modification command with its own semicolon. `WRITE` blocks cannot be nested.

| Form | Operation | Result |
|---|---|---|
| `FROM … RETURN …` or `MATCH (n:Type) … RETURN …` | Read from one snapshot, including all subqueries | Table of zero or more rows |
| `WRITE [FOR …] { … }` | Apply all changes in the block in one transaction | `RETURN` projection or an empty result |
| `CREATE` / `DROP` a definition | Modify the catalog | Row with the action, object kind and name |
| `SHOW …` | Read the catalog or discover properties | Table of definitions or counts |
| [Access control command](query-access.en.md) | Manage users, roles, domains and policies | Rows with a `result` column |
| `EXPLAIN` before a read or write | Compile without executing | Logical and physical plans |
| `PROFILE` or `EXPLAIN ANALYZE` before a read | Execute and collect measurements | Statistics table |

To create **data**, use `WRITE { CREATE NODE AS n; }`. A standalone `CREATE TYPE …` defines a **catalog rule**. If a write depends on rules, create them first in separate calls.

### Clause order in read queries

```ebnf
read   = branch { row_operation branch }
branch = start { stage } RETURN [ DISTINCT ] columns
         [ GROUP BY keys ] [ HAVING condition ]
         [ ORDER BY sort_spec ] [ page ]
start  = FROM source AS name [ WHERE condition ] [ fragment_scope ]
       | MATCH typed_pattern [ WHERE condition ]
stage  = [ OPTIONAL ] MATCH pattern [ WHERE condition ]
       | WITH [ DISTINCT ] columns [ GROUP BY keys ] [ HAVING condition ]
         [ ORDER BY sort_spec ] [ page ] [ WHERE condition ]
       | UNWIND expression AS name [ WHERE condition ]
       | CALL "{" read "}" [ WHERE condition ]
page = LIMIT number [ OFFSET number ] | OFFSET number [ LIMIT number ]
row_operation = UNION [ ALL ] | INTERSECT | EXCEPT
```

In the query text, `RETURN` precedes `GROUP BY`. The engine processes rows in the following order.

- `FROM` or a typed `MATCH` creates the initial bindings. Each stage receives rows from the preceding stage. A `WHERE` condition applies within its own stage.
- [WITH](query-pipeline.en.md#with) passes only selected columns to the next stage. [RETURN](query-results.en.md) defines the branch's output columns.
- During [grouping](query-aggregation.en.md), the engine computes aggregates for each group. `HAVING` filters groups. `DISTINCT` removes duplicate rows from the projection.
- `ORDER BY`, `LIMIT` and `OFFSET` apply within their own stage or branch. [Row operations](query-pipeline.en.md#union-union-all-intersect-and-except) combine branch results from left to right.

```text
FROM NODE AS a
MATCH (a)-[e]->(b)
WHERE e.hours IS NOT NULL
WITH a.name AS city, int(e.hours) AS hours
RETURN city, SUM(hours) AS total
GROUP BY city
HAVING total >= 4
ORDER BY total DESC, city
LIMIT 1
```

**Result** — `city = Nizhny Novgorod`, `total = 6`.

### Names and scope

- A name starts with a Latin letter or `_`. Subsequent characters may also include digits. Keywords, functions and catalog definition names are case-insensitive. Variable, column, property and parameter names are case-sensitive. The binding `AS n` does not define `N`.
- After a source, `AS` names the value in each row. In a pattern, a new name binds to a matching entity and a repeated name requires the same object. In a projection, `AS` names an output column. [WITH](query-pipeline.en.md#with) sets the scope for the next stage.
- A field after a dot can be a word or a string. Both `n.'city name'` and `n.'order'` access properties. Quoted names cannot replace variables or provide arbitrary aliases in `AS`.
- A subquery can access [outer bindings](query-subqueries.en.md). Each branch of `UNION`, `INTERSECT` or `EXCEPT` starts its own query. Only the target name is visible outside a [selection for a write](query-writes.en.md).

The following **reserved words** cannot serve as ordinary identifiers. The parser recognizes other keywords by context. It also accepts `Order` as a type name.

```plain
EXPLAIN FROM AS MATCH ACYCLIC TRAIL WALK FOR IN WHERE FRAGMENT SET
RETURN DISTINCT COUNT SUM MIN MAX GROUP BY ORDER ASC DESC SKIP LIMIT
OR AND NOT IS NULL EXISTS TRUE FALSE DIRECT TRANSITIVE INCLUDE_SELF
```

For example, `AS order` raises an error. Use `AS o` for the row binding. A type declaration can use `CREATE TYPE Order ON NODE EXPLICIT (price decimal)`. For pagination, use `OFFSET` to skip rows. The reserved word `SKIP` has no pagination function.

### Literals and comments

| Notation | Value and context |
|---|---|
| `42`, `-7` | Signed Int64 integer |
| `decimal('19.95')`, `float64(1.25)` | Fractional values require a constructor. A comma separates arguments |
| `TRUE`, `FALSE`, `NULL` | Boolean values and the absence of a value. Use `IS NULL` to test for NULL |
| `'Moscow'` | String in a condition, argument or assignment. For a standalone column, use `string('Moscow') AS city` |
| `'node-1:1'` | In ID lookups and comparisons with a GraphID, the string is parsed as an identifier. In a string field it is plain text |
| `[1, 2, NULL]`, `{city: 'Moscow'}` | [List and map](query-lambdas.en.md#lists-and-maps) |

Query text must use UTF-8. Spaces, tabs and line breaks separate tokens. Outside a string, `//` starts a comment that runs to the end of the line. Strings support `\'`, `\\`, `\n`, `\r`, `\t` and `\uXXXX` with four hexadecimal digits. Surrogate code points are invalid in `\u` escapes. Write characters outside the Basic Multilingual Plane directly in UTF-8.

```text
from NODE('node-1:1') as n  // keywords are case-insensitive
RETURN n.'name' AS city, string('A\'B') AS label, 2 + 3 * 4 AS value
```

**Result** — `city = Moscow`, `label = A'B`, `value = 14`.

### Operator precedence

From highest to lowest precedence, the operators are function calls and field access, unary minus, `* / %`, `+ -`, comparisons or tests, `NOT`, `AND`, `OR`. Binary arithmetic operators at the same precedence level evaluate from left to right. Use parentheses to set an explicit order. For a range, use `BETWEEN` or two comparisons joined by `AND`. The parser does not interpret `1 < n.x < 5` as two tests.

At the start of a projection, whitespace has a special meaning. `RETURN DISTINCT(xs) AS ys` removes duplicate **list elements**. `RETURN DISTINCT (xs) AS ys` removes duplicate **rows**. The [collections chapter](query-lambdas.en.md#distinct-and-list_distinct) gives details and examples.

## Passing values from an application

A [parameter](query-parameters.en.md) of the form `$name` passes a value separately from the query text. In [Workspace](workspace.en.md), enter the JSON in the Parameters panel and the query in the editor.

```json
{"city":{"stringValue":"Moscow"},"size":{"integerValue":"2"}}
```

```text
FROM NODE AS n WHERE n.name = $city
RETURN n._id AS cityId, n.name
ORDER BY cityId LIMIT $size
```

**Result** — `cityId = node-1:1`, `name = Moscow`.

[Back to the index](query-index.en.md) · [Back to the section list](#language-constructs)
