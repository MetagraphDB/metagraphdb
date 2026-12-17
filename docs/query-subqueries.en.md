# Subqueries and outer variables

[MDB Query reference](query.en.md) · [Read stages](query-pipeline.en.md) · [Quantifiers](query-lambdas.en.md) · [Aggregates](query-aggregation.en.md) · [Русский](query-subqueries.md)

A subquery is a read query nested inside another query. The outer row can pass values to it. The form of the subquery determines how its rows are used and what happens when there are no matches.

| Form | Subquery columns | No rows | One row | Multiple rows |
|---|---|---|---|---|
| [`EXISTS { … }`](#exists-and-not-exists) | One or more | FALSE | TRUE | TRUE |
| [`x IN (FROM …)`](#in-and-not-in) | One scalar column | FALSE | Comparison | Search for a match |
| [`SCALAR { … }` or `(FROM …)`](#scalar-and-parentheses) | One | NULL | The single value | Error |
| [`COLLECT { … }`](#collect-with-braces) | One | `[]` | Single-element list | List of all values |
| [`CALL { … }`](#call) | One or more | Drops the outer row | Extends the row | Produces one row per combination |

The examples use the [Moscow → Kazan route](model.en.md#create-a-route-in-one-transaction), created in an empty database with `machine_id = 1`. Moscow has two outgoing edges, the direct Express route with no `hours` field and a four-hour leg. Nizhny Novgorod has one outgoing leg that takes six hours. Kazan has no outgoing edges.

## Scope and correlation

```ebnf
read        = branch { row_operation branch }
branch      = from_branch | typed_match
from_query  = from_branch { row_operation branch }
```

A `from_branch` begins with `FROM … AS …` and a `typed_match` begins with `MATCH (name:Type)`. Both forms require `RETURN`. The `from_query` rule requires the first branch to begin with `FROM`. You can use read stages, grouping, sorting, pagination and [row operations](query-pipeline.en.md#union-union-all-intersect-and-except). Omit the semicolon before the closing delimiter. The body cannot contain write, catalog or profiling commands.

A **correlated subquery** references at least one name in the outer scope. For example, `e._from = n._id` links an inner edge to the current outer node. The server computes the value separately for each outer row. Correlation works across multiple levels of nesting.

```text
FROM NODE AS n
RETURN n.name AS city,
       SCALAR { FROM EDGE AS e WHERE e._from = n._id RETURN COUNT(*) AS c } AS outgoing,
       SCALAR { FROM EDGE AS e RETURN COUNT(*) AS c } AS allEdges
ORDER BY city
```

**Result** — `('Kazan', 0, 3)`, `('Moscow', 2, 3)`, `('Nizhny Novgorod', 1, 3)`.

### Referencing an outer name after WITH

Names resolve in the nearest enclosing scope. An inner `FROM NODE AS n` hides an outer `n`. An inner `WITH` changes the local bindings and leaves outer names accessible. Local names go out of scope at the closing delimiter. To pass several values back to the outer query, use `CALL` and the output column names.

```text
FROM EDGE AS e
RETURN e._id AS leg,
       SCALAR {
         FROM NODE AS n
         WITH n WHERE n._id = e._to
         RETURN n.name
       } AS destination
ORDER BY leg
```

**Result** — `(edge-1:1, 'Kazan')`, `(edge-2:1, 'Nizhny Novgorod')`, `(edge-3:1, 'Kazan')`.

## EXISTS and NOT EXISTS

```ebnf
[ NOT ] EXISTS "{" from_query "}"
[ NOT ] EXISTS "{" MATCH pattern [ WHERE condition ] "}"
```

`EXISTS` checks whether any rows remain after the subquery applies filters, grouping and limits. Even a row containing a single NULL yields TRUE. `NOT EXISTS` reverses the result. Multiple matches never duplicate the outer row.

```text
FROM NODE AS n
WHERE EXISTS {
  FROM EDGE AS e WHERE e._from = n._id RETURN e.hours, e._id
}
RETURN n.name AS city ORDER BY city
```

**Result** — `('Moscow')`, `('Nizhny Novgorod')`.

In the short form, a regular graph pattern starts from an already bound node. This form omits `RETURN`. You can also use membership patterns, hierarchy patterns and [`EXISTS { IN FRAGMENT … { MATCH … } }`](query-fragment-patterns.en.md).

```text
FROM NODE AS n
WHERE NOT EXISTS { MATCH (n)-->(b) }
RETURN n.name AS terminal
```

**Result** — `'Kazan'`.

A global `COUNT(*)` returns a row even for empty input. To check whether input rows exist, return an object field or use a short pattern.

```text
FROM NODE AS n
WHERE n.name = 'Kazan'
RETURN EXISTS {
         FROM EDGE AS e WHERE e._from = n._id RETURN COUNT(*) AS total
       } AS hasCountRow,
       EXISTS {
         FROM EDGE AS e WHERE e._from = n._id RETURN e._id
       } AS hasEdge
```

**Result** — `hasCountRow = TRUE, hasEdge = FALSE`.

## IN and NOT IN

```ebnf
scalar [ NOT ] IN "(" from_query ")"
```

The query compares the value on the left with the single cell in each result row. Use compatible types. To compare entities, use `_id` on both sides. A GraphID and its string representation have different types once projected into a column.

Duplicate values in the subquery do not duplicate the outer row.

```text
FROM NODE AS n
WHERE n._id IN (FROM EDGE AS e WHERE e.hours IS NOT NULL RETURN e._to)
RETURN n.name AS destination ORDER BY destination
```

**Result** — `('Kazan')`, `('Nizhny Novgorod')`.

| Comparison outcome | `IN` | `NOT IN` |
|---|---|---|
| A match exists, even if NULL also occurs | TRUE | FALSE |
| No match and all comparisons yield FALSE | FALSE | TRUE |
| No match and at least one comparison yields an unknown result | NULL | NULL |
| No rows to compare | FALSE | TRUE |

A comparison with NULL yields an unknown result. The same can happen when comparing dynamic values of different types. `WHERE` keeps only rows for which the condition is TRUE.

```text
FROM NODE AS n
WHERE n.name NOT IN (FROM EDGE AS e RETURN e.name)
RETURN n.name AS city
```

**Result** — 0 rows.

To exclude NULL values from the subquery, filter them out with `IS NOT NULL`.

```text
FROM NODE AS n
WHERE n.name NOT IN (
  FROM EDGE AS e WHERE e.name IS NOT NULL RETURN e.name
)
RETURN n.name AS city ORDER BY city
```

**Result** — `('Kazan')`, `('Moscow')`, `('Nizhny Novgorod')`.

## SCALAR and parentheses

```ebnf
SCALAR "{" read "}" | "(" from_query ")"
```

Both forms expect one column and at most one row. The column expression determines the value type. A row containing NULL and an empty result both yield NULL. If the distinction matters, use `EXISTS` to report whether a row is present.

Two or more rows cause `InvalidArgument`, even if all values are identical. To select one row for each outer binding, specify `ORDER BY` with an unambiguous order and `LIMIT 1` inside the subquery. A row limit on the outer query does not apply to the subquery.

```text
FROM NODE AS n
RETURN n.name AS city,
       (FROM EDGE AS e
        WHERE e._from = n._id AND e.hours IS NOT NULL
        RETURN e.hours ORDER BY e.hours, e._id LIMIT 1) AS shortestLeg
ORDER BY city
```

**Result** — `('Kazan', NULL)`, `('Moscow', 4)`, `('Nizhny Novgorod', 6)`.

## COLLECT with braces

```ebnf
COLLECT "{" read "}"
```

The result is a list of all values from one column, including duplicates and NULL. To guarantee a specific order, put `ORDER BY` inside the subquery. An outer sort orders the rows after the lists have been built.

The [`COLLECT(x)` aggregate](query-aggregation.en.md#collect) skips NULL. For distinct values that retain a single NULL, specify `RETURN DISTINCT x` inside the block.

```text
FROM NODE AS n
RETURN n.name AS city,
       COLLECT {
         FROM EDGE AS e WHERE e._from = n._id
         RETURN e.hours ORDER BY e._id
       } AS durations
ORDER BY city
```

**Result** — `('Kazan', [])`, `('Moscow', [NULL, 4])`, `('Nizhny Novgorod', [6])`.

### Finding fragments

`CONTAINS ALL` checks whether all selected GraphIDs are present. With an empty list, the condition is true for every existing fragment. To check connections, use [pattern matching](query-fragment-patterns.en.md).

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL COLLECT {
  FROM NODE AS n WHERE n.name IN ('Moscow', 'Kazan') RETURN n._id
}
RETURN f._id
```

**Result** — `fragment-1:1`.

## CALL

```ebnf
CALL "{" read "}" [ WHERE condition ]
```

`CALL` appends all subquery columns to each current row. A result with `k` rows produces `k` rows for that binding. Each output column must have a name that is free in the outer scope. Give compound field names short aliases. After the block, you can filter on both new and original columns.

To preserve the outer row when the result is empty, use a scalar subquery or a global aggregate inside `CALL`.

```text
FROM NODE AS n
CALL {
  FROM EDGE AS e WHERE e._from = n._id
  RETURN e._id AS leg, e.hours AS duration
}
WHERE duration IS NOT NULL
RETURN n.name AS city, leg, duration
ORDER BY duration
```

**Result** — `('Moscow', edge-2:1, 4)`, `('Nizhny Novgorod', edge-3:1, 6)`.

## Snapshots, writes and limits

Subqueries share a snapshot, work budget and deadline. They inherit bindings from the outer scope. An `IN FRAGMENT` restriction on the outer traversal does not automatically apply to a new `FROM`. Specify it explicitly inside the subquery if needed.

`query.expression_max_depth` limits nesting. For an independent read, the executor may cache the value until the end of the query. Large `COLLECT { … }` lists, `CALL` results and sorting consume memory subject to `query.sort_max_bytes`. The inner result is also subject to [size limits](configuration.en.md). In a single-branch query, `EXISTS` needs only the first row and `SCALAR` detects a violation on the second row. Sorting and grouping may require reading the entire input before producing the first row.

An error in a subquery aborts the entire write. Subqueries are prohibited in the body of a function defined with `CREATE FUNCTION`.

During a write, a subquery sees earlier changes in the same block. This example adds two nodes, so run it last in a separate practice database.

```text
WRITE {
  CREATE NODE AS a SET name = 'Test';
  CREATE NODE AS b SET found = SCALAR {
    FROM NODE AS n WHERE n.name = 'Test' RETURN COUNT(*) AS total
  };
  RETURN b.found
}
```

**Result** — `1`.
