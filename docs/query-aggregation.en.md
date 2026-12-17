# Grouping, counting and deduplication

[MDB Query reference](query.en.md) · [GROUP BY](#group-by) · [HAVING](#having) · [DISTINCT](#distinct) · [COUNT](#count) · [SUM and AVG](#sum-and-avg) · [MIN and MAX](#min-and-max) · [COLLECT](#collect) · [COUNT with a pattern](#count-with-braces) · [Русский](query-aggregation.md)

An aggregate computes one value per group of input rows. Omit `GROUP BY` to count across the entire input. In `RETURN`, the aggregate result becomes the query output. In `WITH`, each group supplies one row to the next stage.

```ebnf
projection = ( RETURN | WITH ) [ DISTINCT ] column { "," column }
             [ GROUP BY key { "," key } ] [ HAVING condition ]
             [ ORDER BY sort_spec ] [ page ]
column     = expression [ AS name ] | aggregate AS name
aggregate  = COUNT "(" "*" ")"
           | ( COUNT | SUM | AVG | MIN | MAX | COLLECT )
             "(" [ DISTINCT ] expression ")"
```

Give each aggregate in the projection its own alias with `AS`. You can use the computed value in `HAVING`, `ORDER BY` or the next stage. You cannot nest aggregates, use an aggregate in `WHERE` or reference its alias from another column in the same projection. For further calculations, use [`WITH`](query-pipeline.en.md#with).

The examples use the [Moscow → Kazan route](model.en.md#create-a-route-in-one-transaction), created in an empty database with `machine_id = 1`. Two of the three edges have an `hours` property with values of 4 and 6. The Express edge lacks this property.

## Empty input and types

| Aggregate | Accepted input | Result type | Empty input without `GROUP BY` |
|---|---|---|---|
| `COUNT(*)` | All rows | Int64 | 0 |
| `COUNT(x)` | Values, including entities, paths and collections | Int64 | 0 |
| `SUM(x)` | Int64, float64 or decimal | Type of the summands | NULL |
| `AVG(x)` | Int64, float64 or decimal | float64 for the first two, decimal for decimal | NULL |
| `MIN(x)`, `MAX(x)` | Scalar values | Type of the selected value | NULL |
| `COLLECT(x)` | Values, including entities, paths and collections | List | `[]` |

All aggregates that take an expression skip NULL, including missing properties. If a nonempty group contains only NULL values in a column, the aggregate for that column yields the result in the last column of the table. `COUNT(*)` still counts the rows in that group.

On empty input, a query without `GROUP BY` produces one row. A query with `GROUP BY` produces none. After aggregation, `HAVING` and pagination can remove the row.

```text
FROM EDGE AS e WHERE e.hours > 24
RETURN COUNT(*) AS rowsSeen, COUNT(e.hours) AS observations,
       SUM(e.hours) AS total, AVG(e.hours) AS mean,
       MIN(e.hours) AS shortest, MAX(e.hours) AS longest,
       COLLECT(e.hours) AS durations
```

**Result** — `rowsSeen = 0, observations = 0, total = NULL, mean = NULL, shortest = NULL, longest = NULL, durations = []`.

## GROUP BY

`GROUP BY key [, key …]` creates one group for each combination of key values. A key can be an expression or an output column name. Aggregates cannot serve as keys. When grouping, include all non-aggregate projection columns in the keys. For global aggregation without `GROUP BY`, keep only aggregates in the projection.

A key can be absent from the projection. To group by an expression, repeat the expression or use its alias. Grouping by `n` alone does not allow you to project `n.name`. Even without aggregates, `GROUP BY` produces one row per key.

```text
FROM EDGE AS e
RETURN e._to AS destination, COUNT(*) AS arrivals,
       COUNT(e.hours) AS known, SUM(e.hours) AS hours
GROUP BY destination
ORDER BY destination
```

**Result** — `(node-2:1, 2, 1, 6)`, `(node-3:1, 1, 1, 4)`.

```text
FROM EDGE AS e
RETURN e._from AS origin, e._to AS destination, COUNT(*) AS parallel
GROUP BY origin, destination
ORDER BY origin, destination
```

**Result** — `(node-1:1, node-2:1, 1)`, `(node-1:1, node-3:1, 1)`, `(node-3:1, node-2:1, 1)`.

## HAVING

`HAVING condition` applies after the server computes each group. It can reference output names, grouped fields and aggregate calls. The server evaluates aggregate arguments in the scope of the input rows. An additional aggregate in `HAVING` creates no output column. Only groups for which the condition is TRUE pass the filter. `HAVING` requires either `GROUP BY` or an aggregate in the projection.

```text
FROM EDGE AS e
RETURN e._to AS destination, COUNT(*) AS arrivals
GROUP BY destination
HAVING arrivals >= 2 AND MAX(e.hours) <= 6
ORDER BY arrivals DESC
```

**Result** — `destination = node-2:1, arrivals = 2`.

### Continuing a query after grouping

After `WITH`, only the names in the projection remain available. If the group key is a node GraphID, you can pass it to `NODE(key)`.

```text
FROM EDGE AS e
WITH e._to AS destination, COUNT(*) AS arrivals
GROUP BY destination HAVING arrivals >= 2
RETURN SCALAR {
  FROM NODE(destination) AS n RETURN n.name
} AS city, arrivals
```

**Result** — `city = 'Kazan', arrivals = 2`.

## DISTINCT

A projection processes input rows and their `WHERE` filter first, followed by grouping and aggregation, `HAVING`, deduplication of the result, sorting, skipping rows with `OFFSET` and returning rows with `LIMIT`.

| Position | Unit of comparison | Scope |
|---|---|---|
| `RETURN DISTINCT x, y` | Pair `(x, y)` | Entire branch output |
| `WITH DISTINCT x` | Single-column row | Intermediate result |
| `COUNT(DISTINCT x)` and other aggregates that take an expression | Non-null argument value | This aggregate only, separately for each group |
| [`LIST_DISTINCT(xs)`](query-lambdas.en.md#distinct-and-list_distinct) | List element, including NULL | One cell |

After `DISTINCT` or aggregation, you can sort only by scalar output columns.

```text
FROM EDGE AS e
RETURN DISTINCT e._to AS destination
ORDER BY destination
```

**Result** — `(node-2:1)`, `(node-3:1)`.

### How keys are compared

The same rules apply to `GROUP BY`, `DISTINCT` and [row operations](query-pipeline.en.md#union-union-all-intersect-and-except).

- All NULL values share one key regardless of why the value is missing.
- Scalar types matter. The integer `1` and the string `'1'` are distinct.
- Entities are compared by GraphID, even if the available information about their connections differs. An entity and its separately projected identifier have different types.
- A path is identified by its sequences of nodes and edges. Parallel edges can distinguish paths through the same nodes.
- For a list, both element order and length matter. For a map, keys and values must match, regardless of field order.

Without `ORDER BY`, group order is unspecified.

```text
FROM NODE('node-1:1') AS n
UNWIND [1, '1', 1, NULL, NULL] AS x
RETURN x, COUNT(*) AS copies
GROUP BY x
```

**Result** — `(1, 2)`, `('1', 1)`, `(NULL, 2)`.

## COUNT

`COUNT(*)` counts rows, `COUNT(x)` counts non-null values and `COUNT(DISTINCT x)` counts distinct non-null values. `COUNT(DISTINCT *)` is invalid. To count distinct combinations of fields, first run `WITH DISTINCT a, b`.

After `MATCH`, each match for node `b` increments `COUNT(b)`. `COUNT(DISTINCT b)` counts each node once.

```text
FROM EDGE AS e
RETURN COUNT(*) AS edges, COUNT(e.hours) AS measured,
       COUNT(DISTINCT e._to) AS destinations
```

**Result** — `edges = 3, measured = 2, destinations = 2`.

## SUM and AVG

`SUM([DISTINCT] x)` adds values of a single numeric type within a group. `AVG([DISTINCT] x)` divides the sum by the number of values counted. `DISTINCT` removes duplicates first, which affects both the numerator and the denominator of the average.

- Integer overflow or a float64 sum that reaches infinity raises an error. For an Int64 or float64 average, the executor accumulates an exact ratio before converting it to float64.
- For decimal values, division rounds the result to 18 decimal places. See the [type reference](attribute-types.en.md) for conversions and limits.

```text
FROM NODE('node-1:1') AS n
UNWIND [4, 4, 6, NULL] AS h
RETURN SUM(h) AS total, SUM(DISTINCT h) AS uniqueTotal,
       AVG(h) AS mean, AVG(DISTINCT h) AS uniqueMean
```

**Result** — `total = 14, uniqueTotal = 10, mean = 4.666666666666667, uniqueMean = 5`.

### Mixed numeric types

Mixing numeric types in a group raises an error. Convert the values to one type before aggregation, for example with `SUM(decimal(x))` or `AVG(decimal(x))`.

```text
FROM NODE('node-1:1') AS n
UNWIND [1, decimal(2)] AS x
RETURN AVG(decimal(x)) AS mean
```

**Result** — `1.5`.

## MIN and MAX

`MIN([DISTINCT] x)` and `MAX([DISTINCT] x)` select the smallest and largest non-null scalar values according to the [sort order](query-results.en.md#order-by). The argument can be a number, string, date or GraphID, for example. Mixed dynamic types follow the type ordering. To find the numeric minimum across mixed data, convert all values to a common type. Removing duplicates requires extra memory and leaves the minimum and maximum unchanged.

The server computes aggregates independently. To retrieve the entire row containing the minimum value, filter out NULL and use `ORDER BY field, identifier LIMIT 1`.

```text
FROM EDGE AS e
RETURN MIN(e.hours) AS shortest, MAX(e.hours) AS longest,
       MIN(e._id) AS firstEdge
```

**Result** — `shortest = 4, longest = 6, firstEdge = edge-1:1`.

## COLLECT

`COLLECT([DISTINCT] x)` returns a list in input order. It skips NULL and keeps duplicates unless you specify `DISTINCT`. For a predictable order, sort the input explicitly. Sorting after `RETURN` orders the completed groups and leaves the order of list elements unchanged.

To retain NULL, use a [`COLLECT { … }` subquery](query-subqueries.en.md#collect-with-braces). You can expand the resulting list with [`UNWIND`](query-pipeline.en.md#unwind).

```text
FROM EDGE AS e
WITH e ORDER BY e._id
RETURN COLLECT(e.hours) AS durations, COLLECT(DISTINCT e._to) AS cities
```

**Result** — `durations = [4, 6], cities = [node-2:1, node-3:1]`.

## COUNT with braces

```ebnf
COUNT "{" MATCH ( fixed_pattern | fragment_pattern )
      [ WHERE condition ] "}"
```

`COUNT { MATCH … }` counts matches **for each current row**. The outer rows remain ungrouped. The block can reference outer names. Names introduced inside the block are local to it. A graph pattern must start at a bound node. An inner `WHERE` filters matches before counting. If there are no matches, the result is 0.

Use [`OPTIONAL MATCH`](query-pipeline.en.md#match-and-optional-match) to keep the matches themselves along with rows that have no matches. To count rows from a query with `WITH` or `GROUP BY`, use a [scalar subquery](query-subqueries.en.md#scalar-and-parentheses) with `COUNT(*)`.

```text
FROM NODE AS a
RETURN a.name AS city,
       COUNT { MATCH (a)-[e]->(b) WHERE e.hours IS NOT NULL } AS measured
ORDER BY city
```

**Result** — `('Kazan', 0)`, `('Moscow', 1)`, `('Nizhny Novgorod', 1)`.

```text
FROM FRAGMENT AS f
RETURN f._id, COUNT { MATCH MEMBER m IN FRAGMENT f } AS participants,
       COUNT { MATCH MEMBER EDGE e IN FRAGMENT f } AS legs
```

**Result** — `_id = fragment-1:1, participants = 5, legs = 2`.

## Limits

Grouping keys, sets of distinct values, accumulated lists and sorting count toward `query.sort_max_bytes`. For overall work and response size limits, see [configuration](configuration.en.md). An outer `LIMIT` restricts the number of groups returned. Computing a sum or average still requires processing every row in the corresponding group.
