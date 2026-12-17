# Read stages and row operations

[MDB Query reference](query.en.md) · [Sources](read.en.md) · [RETURN](query-results.en.md#return) · [Grouping](query-aggregation.en.md) · [Subqueries](query-subqueries.en.md) · [Русский](query-pipeline.md)

```ebnf
read   = branch { row_operation branch }
branch = start { stage } RETURN projection [ sort_spec ] [ page ]
stage  = [ OPTIONAL ] MATCH pattern [ WHERE condition ]
       | WITH projection [ sort_spec ] [ page ] [ WHERE condition ]
       | UNWIND list AS name [ WHERE condition ]
       | CALL "{" read "}" [ WHERE condition ]
```

`start` is a `FROM … AS …` source with an optional `WHERE` or a standalone [typed `MATCH`](query-types.en.md). Each stage receives the current rows and passes zero, one or more rows to the next stage for each input row. A row binds names to objects and values. `RETURN` selects the output columns and ends the branch.

| Stage | Names available afterward | Effect on one input row |
|---|---|---|
| [`MATCH`](#match-and-optional-match) | Existing names and names bound by the pattern | One row per match, possibly none |
| [`OPTIONAL MATCH`](#match-and-optional-match) | Same as for `MATCH`, but new names can be NULL | Preserves one row if there are no matches |
| [`WITH`](#with) | Only the output names of the projection | Computes values and can group rows, remove duplicates or limit the result |
| [`UNWIND`](#unwind) | Existing names and the element name | One row per list element |
| [`CALL`](#call) | Existing names and the subquery column names | One row per subquery row |

Once the stages have run, you can [combine results from several branches](#union-union-all-intersect-and-except). The examples use the [Moscow → Kazan route](model.en.md#create-a-route-in-one-transaction), created once in an empty database with `machine_id = 1`.

## MATCH and OPTIONAL MATCH

```ebnf
[ OPTIONAL ] MATCH ( graph_pattern | fragment_pattern ) [ WHERE condition ]
```

A regular graph pattern starts a traversal from a bound node. In later stages, this can be the target of a previous hop, a fragment member known to be a NODE or a node from an intermediate list. New names are available in the `WHERE` clause of the same stage. Reusing a bound name in a fixed pattern checks object identity.

Each match produces a separate row for the next stage. To check whether a match exists, use [`EXISTS`](query-subqueries.en.md#exists-and-not-exists).

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-->(b)
MATCH (b)-->(c)
RETURN a.name AS origin, b.name AS via, c.name AS destination
```

**Result** — `origin = 'Moscow', via = 'Nizhny Novgorod', destination = 'Kazan'`.

### Filtering within an optional stage

In `OPTIONAL MATCH`, `WHERE` tests each match. If none pass, the stage preserves one input row with NULL in all new columns. If any matches pass, the stage emits only the matching rows.

```text
FROM NODE AS a
OPTIONAL MATCH (a)-[e]->(b) WHERE e.hours >= 5
RETURN a.name AS city, b.name AS nextCity, e.hours AS hours
ORDER BY city
```

**Result** — `('Kazan', NULL, NULL)`, `('Moscow', NULL, NULL)`, `('Nizhny Novgorod', 'Kazan', 6)`.

A regular `MATCH` starting from NULL produces no rows. To preserve the row, make this stage optional too.

A filter after `WITH` applies to all rows, including those without matches.

```text
FROM NODE AS a
OPTIONAL MATCH (a)-[e]->(b)
WITH a.name AS city, b.name AS nextCity, e.hours AS hours
WHERE hours >= 5
RETURN city, nextCity, hours
```

**Result** — `city = 'Nizhny Novgorod', nextCity = 'Kazan', hours = 6`.

### Neighbors of fragment members

`COUNT(*)` counts a row without a match. `COUNT(DISTINCT b)` skips NULL. `MATCH MEMBER NODE` checks only the starting node for membership. Neighbors and edges can lie outside the fragment. To constrain every hop, use [`IN FRAGMENT`](fragments.en.md).

```text
FROM FRAGMENT AS f
MATCH MEMBER NODE n IN FRAGMENT f
OPTIONAL MATCH (n)-->(b)
RETURN n.name AS city, COUNT(*) AS rowsSeen, COUNT(DISTINCT b) AS neighbors
GROUP BY city ORDER BY city
```

**Result** — `('Kazan', 1, 0)`, `('Moscow', 2, 2)`, `('Nizhny Novgorod', 1, 1)`.

## WITH

```ebnf
WITH [ DISTINCT ] column { "," column }
     [ GROUP BY keys ] [ HAVING condition ]
     [ ORDER BY sort_spec ] [ page ] [ WHERE condition ]
```

`WITH` builds an intermediate table. All expressions in the same projection can access the input names. Only the output names remain available afterward. To reference a computed column in a new expression, start another `WITH` or a `RETURN`. To continue a traversal from a node, pass the binding itself, for example `WITH n, n.name AS city`. The city name alone is a string and cannot serve as the starting node for `MATCH (n)…`.

- Use `AS` to give fields short aliases if their output names contain a dot. Each name in a projection list must be unique.
- Grouping, `HAVING`, deduplication, sorting and pagination apply to the current table **before** the subsequent `WHERE`. You can write `LIMIT` and `OFFSET` in either order.
- A simple `WITH` can pass rows on immediately. Grouping, `DISTINCT`, sorting or pagination causes the server to materialize the intermediate result separately. Size limits apply to that result.

```text
FROM EDGE AS e WHERE e.hours IS NOT NULL
WITH e AS leg, e.hours * 60 AS minutes
WITH leg._id AS id, minutes, minutes + 15 AS withStop
RETURN id, minutes, withStop ORDER BY minutes
```

**Result** — `(edge-2:1, 240, 255)`, `(edge-3:1, 360, 375)`.

```text
FROM EDGE AS e WHERE e.hours IS NOT NULL
WITH e.hours AS h ORDER BY h DESC LIMIT 1
WHERE h < 6
RETURN h
```

**Result** — 0 rows.

```text
FROM EDGE AS e
WITH DISTINCT e._to AS destination
RETURN COUNT(*) AS cities
```

**Result** — `2`.

## UNWIND

```ebnf
UNWIND list AS name [ WHERE condition ]
```

A list of length `k` produces `k` rows with the existing bindings and one additional column. A NULL element produces a row with NULL. Duplicate elements produce separate rows. An empty list or a list expression that evaluates to NULL produces no rows. Maps, scalars and the literal `NULL` without a list type fail argument validation.

```text
FROM NODE('node-1:1') AS n
UNWIND [4, NULL, 4, 6] AS h
RETURN n.name AS city, COUNT(*) AS rowsSeen, COUNT(h) AS hoursKnown,
       COUNT(DISTINCT h) AS durations
GROUP BY city
```

**Result** — `city = 'Moscow', rowsSeen = 4, hoursKnown = 3, durations = 2`.

With multiple `UNWIND` stages, each row from one stage becomes input to the next. To flatten a nested list in one stage, use [`FLATTEN`](query-lambdas.en.md#flatten).

```text
FROM NODE('node-1:1') AS n
UNWIND [1, 2] AS x
UNWIND [10, 20] AS y WHERE x + y > 11
RETURN x, y ORDER BY x, y
```

**Result** — `(1, 20)`, `(2, 10)`, `(2, 20)`.

A list of nodes retains the kind of its elements. For direct members of a fragment, use `MATCH MEMBER`. You cannot pass the `MEMBERS(f)` source directly to `UNWIND`.

```text
FROM NODE AS n
WITH COLLECT(n) AS cities
UNWIND cities AS city
MATCH (city)-->(target)
RETURN city.name AS origin, target.name AS destination
ORDER BY origin, destination
```

**Result** — `('Moscow', 'Kazan')`, `('Moscow', 'Nizhny Novgorod')`, `('Nizhny Novgorod', 'Kazan')`.

## CALL

```ebnf
CALL "{" read "}" [ WHERE condition ]
```

`CALL` joins the current row with each row from a nested read query. The inner query can access outer bindings. Each output column name must be unused in the outer scope. An independent two-row subquery combined with three input rows produces six rows. An empty subquery drops the outer row. MDB Query does not support `OPTIONAL CALL`. See also [subquery scope](query-subqueries.en.md).

```text
FROM NODE AS n
CALL {
  FROM EDGE AS e WHERE e._from = n._id
  RETURN COUNT(*) AS departures
}
WHERE departures > 0
RETURN n.name AS city, departures
ORDER BY departures DESC
```

**Result** — `('Moscow', 2)`, `('Nizhny Novgorod', 1)`.

## UNION, UNION ALL, INTERSECT and EXCEPT

```ebnf
read = branch { row_operation branch }
row_operation = UNION [ ALL ] | INTERSECT | EXCEPT
```

Each branch has its own source, bindings, `RETURN` and optional sorting and pagination. Columns match **by position**. Branches must have the same number of columns and compatible types. Statically known types must match, with exceptions for NULL and dynamic fields. The first branch supplies the result column names. Row comparisons use [every cell in the row](query-aggregation.en.md#distinct), including the type of each value.

| Operator | Result for left branch `[1, 1, 2]` and right branch `[2, 3]` |
|---|---|
| `UNION` | Distinct rows from both branches — 1, 2, 3 |
| `UNION ALL` | All five rows, including two 1s and two 2s |
| `INTERSECT` | Distinct rows common to both branches — 2 |
| `EXCEPT` | Distinct rows in the left branch that are absent from the right — 1 |

Row operations do not guarantee result order. For intersections of list elements or fragment memberships, use [set operations](query-sets.en.md).

```text
FROM NODE('node-1:1') AS n UNWIND [1, 1, 2] AS x RETURN x
UNION
FROM NODE('node-1:1') AS m UNWIND [2, 3] AS y RETURN y
```

**Result** — `(1)`, `(2)`, `(3)`.

### Evaluation order and global sorting

Operations run from left to right. `INTERSECT` has the same precedence as the other operators. For example, `A UNION ALL B EXCEPT C` first combines all rows from `A` and `B`, then removes duplicates and excludes rows from `C`. An `ORDER BY` or `LIMIT` on the last branch applies only to that branch. To sort the combined result, pass it to the outer query through `CALL`.

```text
FROM NODE('node-1:1') AS anchor
CALL {
  FROM NODE('node-1:1') AS n UNWIND [1, 1, 2] AS x RETURN x
  UNION ALL
  FROM NODE('node-1:1') AS m UNWIND [2, 3] AS y RETURN y
  EXCEPT
  FROM NODE('node-1:1') AS k UNWIND [2] AS z RETURN z
}
RETURN x ORDER BY x DESC
```

**Result** — `(3)`, `(1)`.

```text
FROM EDGE AS e RETURN e._from AS city
INTERSECT
FROM EDGE AS e RETURN e._to AS city
```

**Result** — `node-3:1`.

## Troubleshooting read stages

| Symptom | Cause | How to adjust the query |
|---|---|---|
| Unknown name after `WITH` | The projection omitted or renamed the column | Pass the original binding or use the new name |
| Duplicate name in `CALL` or `UNWIND` | The new name is already in use | Choose an unused name in the subquery's `RETURN … AS …` or after `UNWIND … AS` |
| `UNWIND` requires a list | The expression is a source, a scalar or a dynamic field | Materialize the result with `COLLECT` or pass a `list` parameter |
| Row count increases after a second `MATCH` | Each first-stage row has multiple matches in the next stage | Use `EXISTS` to check for a match or `WITH DISTINCT` to obtain unique values |
| `UNION` rejected | Branches differ in column count or types | Align columns by position and convert values explicitly if necessary |

## Limits

Read stages share a snapshot, deadline and work budget. `query.match_max_depth` limits the number of consecutive stages and `query.expression_max_depth` limits the number of operations on branches. Intermediate results, deduplication keys and sorting are subject to the [limits](configuration.en.md) `query.sort_max_bytes` and `system.query_result_max_bytes`. Apply selective filters before expanding large collections or traversing edges whenever doing so preserves the meaning of the query.
