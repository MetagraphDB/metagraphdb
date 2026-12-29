# Results, sorting and pagination

[MDB Query reference](query.en.md) · [Sources](read.en.md) · [Sample data](model.en.md#create-a-route-in-one-transaction) · [Русский](query-results.md)

[RETURN](#return) · [DISTINCT](#distinct) · [ORDER BY](#order-by) · [LIMIT and OFFSET](#limit-and-offset) · [Cursor](#keyset-pagination)

## RETURN

```ebnf
RETURN [ DISTINCT ] column { "," column }
       [ GROUP BY keys ] [ HAVING condition ]
       [ ORDER BY sort_spec ] [ page ]
column = expression [ AS name ] | aggregate AS name
```

Each read branch must end with a projection. Each expression produces one column. Without grouping, deduplication or pagination, each combination of input values produces one output row. If two rows yield identical values, both remain. MDB Query does not support `RETURN *`. To return all fields of an object, return its binding.

```text
FROM EDGE('edge-2:1') AS e
RETURN e, e._id AS link, e._properties AS props, e.hours, e.name
```

**Result** — `e` contains the edge from `node-1:1` to `node-3:1`, `link = edge-2:1`, `props = {hours: 4}`, `hours = 4`, `name = NULL`.

In [gRPC](grpc.en.md#example-request-and-response), the order of `columns` matches the order of values in each row. An empty result retains the column headers. In [Workspace](workspace.en.md), you can switch to the graph view if the result contains objects. To check the number of matches, use the table, which preserves duplicates.

### Column names

- `RETURN n` names the column `n`. A direct read with `RETURN n.name` uses the header `name`. After a graph pattern, `RETURN a.name, b.name` usually produces `a.name` and `b.name`. Specify aliases if your application expects fixed column names.
- `TYPES(n)` names the column `types`. Use `AS` for an aggregate, a calculation or a lookup function in the projection. Each output name must be unique, even for identical expressions.
- A `RETURN` alias is available in `GROUP BY`, `HAVING` and `ORDER BY` according to the rules of each clause. Other expressions in the same list cannot use it as a variable. To use the alias in a calculation, introduce a [WITH stage](query-pipeline.en.md#with).
- You cannot return `MEMBERS(f)` and `FRAGMENT_OCCURRENCES(f)` streams directly. Use `FROM` to produce individual rows or `SIZE` to count them. To build a list of IDs, use [COLLECT](query-aggregation.en.md#collect).

```text
FROM NODE('node-1:1') AS a MATCH (a)-[e]->(b)
RETURN a.name AS origin, b.name AS destination, e._id AS link
ORDER BY link
```

**Result** — 2 rows.

| origin | destination | link |
|---|---|---|
| Moscow | Kazan | edge-1:1 |
| Moscow | Nizhny Novgorod | edge-2:1 |

Within [WRITE](write.en.md), projection is optional and aggregates are unavailable. After deletion, the bound object returns `NULL` and its `_id` remains accessible.

## DISTINCT

```ebnf
RETURN DISTINCT expression [ AS name ] { "," expression [ AS name ] }
```

`DISTINCT` keeps one row for each unique combination of values across all output columns. Adding a unique row key to the projection preserves all rows.

```text
FROM NODE AS a MATCH (a)-[e]->(b)
RETURN DISTINCT a.name AS origin
ORDER BY origin
```

**Result** — `Moscow`, `Nizhny Novgorod`.

| Values | When they count as duplicates |
|---|---|
| Entities and occurrences | Same GraphID, even if the paths in the hierarchy differ |
| `NULL` | Both values are `NULL`. Duplicate elimination follows different rules from the comparison `NULL = NULL` |
| Scalars | Same type and value. The integer 1 and the string `'1'` are distinct |
| Lists | Same elements in the same order |
| Maps | Same keys and corresponding values, regardless of field order |
| Paths | Same sequences of node and edge IDs |

```text
FROM NODE AS n RETURN DISTINCT n._fragment
```

**Result** — One row with `_fragment = NULL`.

See also [DISTINCT within an aggregate](query-aggregation.en.md#distinct) and [DISTINCT for list elements](query-lambdas.en.md#distinct-and-list_distinct).

## ORDER BY

```ebnf
ORDER BY key [ ASC | DESC ] { "," key [ ASC | DESC ] }
```

A key can be a scalar expression, an output column name or a valid aggregate call. You can set the direction separately for each key. The default is `ASC`. The second key breaks ties on the first. `NULL` values come last in **both** directions. When both values are `NULL`, comparison continues with the next key.

```text
FROM EDGE AS e
RETURN e._id AS link, e.hours AS durationHours
ORDER BY durationHours DESC, link ASC
```

**Result** — 3 rows.

| link | durationHours |
|---|---:|
| edge-3:1 | 6 |
| edge-2:1 | 4 |
| edge-1:1 | NULL |

### Comparison rules

| Key | Order with ASC |
|---|---|
| GraphID | By packed numeric value. The kind comes first, followed by the object number and machine number. Object 2 precedes object 10 |
| Int64, Float64, Decimal | By numeric value within each type |
| Bool | `FALSE` before `TRUE` |
| Date, DateTime, Duration | By date, instant in UTC or duration in nanoseconds |
| String, Bytes | Lexicographically by byte, without locale-specific rules or case conversion |

When a property holds values of different types, the server first compares their internal type codes. For a single numeric ordering, convert values explicitly. For example, `ORDER BY nullable(int(n.rank))` places values that cannot be converted at the end. Whole objects, lists, paths and maps cannot serve as scalar keys. Use `n._id`, `LENGTH(xs)` or another scalar expression.

In a regular projection, the sort key can be absent from the output. After `DISTINCT` or aggregation, the key must match an **output** expression or its alias.

```text
FROM EDGE AS e
RETURN e._from AS origin, COUNT(*) AS trips
GROUP BY origin
ORDER BY trips DESC, origin
```

**Result** — `(node-1:1, 2)`, `(node-3:1, 1)`.

## LIMIT and OFFSET

```ebnf
page   = LIMIT number [ OFFSET number ] | OFFSET number [ LIMIT number ]
number = nonnegative_integer | Int64_parameter
```

`OFFSET k` skips the first `k` result rows and `LIMIT m` keeps up to `m` of the remaining rows. You can write these clauses in either order. Each may appear once per stage. Without `LIMIT`, the query returns all remaining rows subject to server limits.

`LIMIT 0` and an offset beyond the last row both produce an empty table. The pagination clauses reject negative values, `NULL`, fractions and strings. Without sorting, the query plan determines which rows come first. To break ties, add a column with a unique value for each result row.

```text
FROM NODE AS n RETURN n.name AS city
ORDER BY n._id OFFSET 1 LIMIT 1
```

**Result** — `city = Kazan`.

In a compound query, `LIMIT` applies to its own branch. To limit the combined result, wrap the branches in [CALL](query-subqueries.en.md#call) and apply pagination in the outer query.

## Keyset pagination

To fetch the next page, define an unambiguous sort order and pass the key of the last row as a [parameter](query-parameters.en.md) to the next query. Use a strict comparison, `>` for `ASC` or `<` for `DESC`, to avoid repeating the last row.

With two non-null keys sorted by `score DESC, id ASC`, the condition for the next page is `n.score < $score OR (n.score = $score AND n._id > $id)`. For a nullable key, handle the transition to the `NULL` group separately.

```text
FROM NODE AS n RETURN n._id, n.name
ORDER BY n._id LIMIT 2
```

**Result** — `(node-1:1, Moscow)`, `(node-2:1, Kazan)`.

```json
{"after":{"graphId":"node-2:1"},"size":{"integerValue":"2"}}
```

```text
FROM NODE AS n WHERE n._id > $after
RETURN n._id, n.name ORDER BY n._id LIMIT $size
```

**Result** — `(node-3:1, Nizhny Novgorod)`.

Each query gets a new snapshot. Inserts, deletions and changes to sort keys between pages can affect the results. For large offsets, a sort with `LIMIT` can retain up to `OFFSET + LIMIT` candidates, which count toward `query.sort_max_bytes`. With numeric primary keys, the server may use an ordered scan for a simple sort by ID. Use [EXPLAIN](query-profile.en.md#explain) to see the actual plan.

With numeric primary keys a plain `ORDER BY n._id DESC` can scan backwards. A predicate such as `n._id < $before` supplies an exclusive upper bound. On ordinary keys the sort queue can retain packed IDs for an ID-only page. Deep offsets still require scanning records. Use the last ID returned when fetching consecutive pages.
