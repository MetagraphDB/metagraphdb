# Lists, maps, and quantifiers

[MDB Query reference](query.en.md) · [UNWIND](query-pipeline.en.md#unwind) · [Subqueries](query-subqueries.en.md) · [Sets](query-sets.en.md) · [Русский](query-lambdas.md)

[Literals](#lists-and-maps) · [Parameters](#collection-parameters) · [Quantifiers](#any-all-none-and-single) · [FILTER and MAP](#filter-and-map) · [REDUCE](#reduce) · [FLATTEN](#flatten) · [DISTINCT](#distinct-and-list_distinct)

A collection occupies one cell in a row. For example, `MAP` returns a list in that cell. Use `UNWIND` to produce one row per element. In the reverse direction, `COLLECT(x)` gathers values from the rows of a group and skips NULLs, while `COLLECT { … }` keeps rows with NULLs as well.

The examples use the [Moscow → Kazan route](model.en.md#create-a-route-in-one-transaction) created once in an empty database with `machine_id = 1`. The node `node-1:1` supplies a single input row for evaluating expressions. In your own database, substitute the ID of an existing node.

## Lists and maps

```ebnf
list  = "[" [ value { "," value } ] "]"
map   = "{" [ pair { "," pair } ] "}"
pair  = ( name | string ) ":" value
field = map "." ( name | string )
```

- A **list** preserves order, duplicates, and NULLs. Elements can have different types. Version 0.12 does not support indexing with `xs[0]`.
- A **map** associates unique string keys with values. `city` and `'city'` denote the same key, while `City` denotes a different one. Map comparisons ignore field order. Enclose keys containing spaces or punctuation in single quotes.
- A **value** can be a scalar, an object, a path, or a collection. Row sources such as `MEMBERS`, `ENTITIES`, and `FRAGMENT_OCCURRENCES` cannot appear directly inside a literal. To build a list of objects from a source, use a [COLLECT subquery](query-subqueries.en.md#collect-with-braces).

Reading a map field returns NULL both for a missing key and for a key whose value is NULL. The `IS MISSING` test applies to user-defined properties of entities.

```text
FROM NODE('node-1:1') AS n
WITH {city: n.name, 'trips per day': 2, times: [4, 6]} AS info
RETURN info.city AS city, info.'trips per day' AS daily,
       info.times AS times, info.unknown AS absent
```

**Result** — `city = 'Moscow', daily = 2, times = [4, 6], absent = NULL`.

`LENGTH(xs)` counts top-level elements, including NULLs. For `[]` it returns zero. Use `SIZE` for streams of members and occurrences. Both `LENGTH(MEMBERS(f))` and `SIZE(MEMBERS(f))` count direct members.

```text
FROM NODE('node-1:1') AS n
RETURN LENGTH([n, NULL, [4, 6]]) AS items, [] AS emptyList, {} AS emptyMap
```

**Result** — `items = 3, emptyList = [], emptyMap = {}`.

## Collection parameters

| Input | Accepted values | Usage |
|---|---|---|
| `list.values` | Sequence of scalar `QueryInputValue` entries | `UNWIND $hours AS h`, `x IN $hours`, `MAP(h IN $hours …)` |
| `mapValue.values` | Scalar `QueryInputValue` entries by key | `$policy.maxHours`, [`UPDATE n SET $fields`](query-writes.en.md) |
| `graphIds.ids` | List of GraphIDs | `ENTITIES($ids)` and identifier checks |

The `list` and `mapValue` input formats cannot encode nested collections. The response fields `QueryValue.list.values` and `QueryValue.properties.values` allow nesting. JSON represents `int64` as a string. For example, `{"integerValue":"4"}` passes the integer 4.

In [Workspace](workspace.en.md), enter the following map in the parameters panel. In gRPC, this corresponds to the [`typedParameters` map](query-parameters.en.md#list-and-mapvalue). Clear the parameters after running the query.

```json
{
  "hours": {"list":{"values":[{"integerValue":"4"},{"integerValue":"6"}]}},
  "policy": {"mapValue":{"values":{"maxHours":{"integerValue":"5"}}}}
}
```

```text
FROM NODE('node-1:1') AS n
RETURN FILTER(h IN $hours WHERE h <= $policy.maxHours) AS shortLegs
```

**Result** — `[4]`.

## Variables and element types

In the examples below, `xs` is a list expression and `x` is the local name of an element. The list is evaluated in the scope of the outer row. The local name is available only in the condition after `WHERE` or the expression after `|`. The initial value in `REDUCE` also uses the outer scope. The element and accumulator must have distinct names that are both unused in the current scope.

Nested expressions can access variables from enclosing scopes. You cannot reuse those names.

```text
FROM NODE('node-1:1') AS n
RETURN MAP(x IN [1, 2] | MAP(y IN [10, 20] | x + y)) AS sums
```

**Result** — `[[11, 21], [12, 22]]`.

For a list of nodes that includes NULLs, you can still access properties. For a mixed list such as `[n, 1]`, the compiler rejects property access on an element. For a dynamic map field, the function checks the list type at runtime.

In a list context, `MEMBERS(f)` yields the GraphIDs of direct members. In `FROM MEMBERS(f) AS m`, the variable `m` refers to the object itself.

To find fragments by a set of members, see also [`CONTAINS ALL`](query-sets.en.md).

```text
FROM FRAGMENT AS f
RETURN ALL(id IN [graph_id('node-1:1'), graph_id('edge-2:1')]
           WHERE id IN MEMBERS(f)) AS containsBoth,
       LENGTH(MEMBERS(f)) AS directCount
```

**Result** — `containsBoth = TRUE, directCount = 5`.

## ANY, ALL, NONE, and SINGLE

```ebnf
( ANY | ALL | NONE | SINGLE ) "(" x IN xs WHERE condition ")"
```

The result is Bool or NULL. Each element is tested against a [predicate](query-predicates.en.md) that can reference outer variables. Duplicate elements are tested separately.

| Quantifier | When the result is TRUE | When evaluation can stop |
|---|---|---|
| `ANY` | At least one TRUE | First TRUE |
| `ALL` | All results are TRUE | First FALSE |
| `NONE` | No TRUE or unknown results | First TRUE |
| `SINGLE` | Exactly one TRUE and all others FALSE | Second TRUE |

Early termination applies to element checks. An error while building the input list still aborts the query. If an unknown value could change the answer, the quantifier returns NULL. `WHERE` keeps only rows that evaluate to TRUE.

The table shows the results for the condition `x > 0`.

| `xs` | `ANY` | `ALL` | `NONE` | `SINGLE` |
|---|---|---|---|---|
| `[]` | FALSE | TRUE | TRUE | FALSE |
| `[0, 0]` | FALSE | FALSE | TRUE | FALSE |
| `[1, 0]` | TRUE | FALSE | FALSE | TRUE |
| `[1, NULL]` | TRUE | NULL | FALSE | NULL |
| `[0, NULL]` | NULL | FALSE | NULL | NULL |
| `[1, 1, NULL]` | TRUE | NULL | FALSE | FALSE |
| `NULL` | NULL | NULL | NULL | NULL |

```text
FROM NODE('node-1:1') AS n
WITH [1, NULL] AS xs
RETURN ANY(x IN xs WHERE x > 0) AS somePositive,
       ALL(x IN xs WHERE x > 0) AS allPositive,
       NONE(x IN xs WHERE x > 0) AS noPositive,
       SINGLE(x IN xs WHERE x > 0) AS onePositive
```

**Result** — `somePositive = TRUE, allPositive = NULL, noPositive = FALSE, onePositive = NULL`.

To treat a missing property as a nonmatch, use `COALESCE` to supply a fallback value. Without it, `SINGLE` can return NULL even with one TRUE result.

```text
FROM FRAGMENT AS f
WHERE SINGLE(v IN COLLECT {
    FROM MEMBERS(f) AS m RETURN m
} WHERE v.name = 'Kazan')
RETURN f._id
```

**Result** — 0 rows.

## FILTER and MAP

```ebnf
FILTER "(" x IN xs WHERE condition ")"
MAP    "(" x IN xs "|" value ")"
```

`FILTER` keeps the original elements for which the condition is TRUE. It discards elements for which the result is FALSE or NULL. `MAP` computes a value for each element, including NULLs. Both functions preserve order, return `[]` for an empty list, and return NULL for NULL input.

```text
FROM NODE('node-1:1') AS n
WITH [4, NULL, 6, 4] AS hours
RETURN FILTER(h IN hours WHERE h < 6) AS shortLegs,
       MAP(h IN hours | h * 60) AS minutes
```

**Result** — `shortLegs = [4, 4], minutes = [240, NULL, 360, 240]`.

## REDUCE

```ebnf
REDUCE "(" acc "=" initial "," x IN xs "|" step ")"
```

`acc` is the accumulator. The first step uses `initial` and each subsequent step uses the previous result. The final result is the last value of the `step` expression. An empty list returns `initial` and NULL input returns NULL. Each NULL element also contributes a step.

The accumulator has a single scalar type and may hold NULL. For fractional results, start with `decimal(0)` and convert the argument to `decimal`. A step that changes the type or returns a list or map causes an error.

```text
FROM NODE('node-1:1') AS n
RETURN REDUCE(total = 0, h IN [4, NULL, 6] | total + COALESCE(h, 0)) AS hours,
       REDUCE(leftOver = 20, h IN [4, 6] | leftOver - h) AS remaining
```

**Result** — `hours = 10, remaining = 10`.

## FLATTEN

`FLATTEN(xs)` recursively expands nested lists from left to right until no list elements remain to expand. It preserves maps and NULLs. Empty lists contribute no elements. `FLATTEN([])` returns `[]` and `FLATTEN(NULL)` returns NULL.

```text
FROM NODE('node-1:1') AS n
RETURN FLATTEN([[3], [], [NULL, [2, 3]], {k: [4]}]) AS flat
```

**Result** — `[3, NULL, 2, 3, {k: [4]}]`.

## DISTINCT and LIST_DISTINCT

`DISTINCT(xs)` and `LIST_DISTINCT(xs)` return a list of first occurrences in their original order. Equality accounts for type, value, and structure according to the [DISTINCT rules](query-aggregation.en.md#distinct). All NULLs collapse into one element. An empty list returns `[]` and NULL input returns NULL.

```text
FROM NODE('node-1:1') AS n
RETURN DISTINCT([3, NULL, 3, 1, NULL]) AS uniqueValues,
       LIST_DISTINCT([1, '1', 1]) AS typedValues
```

**Result** — `uniqueValues = [3, NULL, 1], typedValues = [1, '1']`.

### Removing duplicate elements and duplicate rows

At the start of a projection after `RETURN` or `WITH`, the space before the opening parenthesis and the type known to the compiler both matter.

| Form | Scope |
|---|---|
| `RETURN DISTINCT(xs) AS ys` when `xs` is known to be a list | Removes duplicate elements within each row |
| `RETURN DISTINCT (xs) AS ys` | Removes duplicate rows and keeps duplicates within each list |
| `RETURN DISTINCT(n._id)` | For a scalar, removes duplicate rows |
| `RETURN LIST_DISTINCT(info.times) AS ys` | Explicitly selects the list function for a dynamic field |

To remove duplicates both within lists and across rows, use `RETURN DISTINCT LIST_DISTINCT(xs) AS ys`.

```text
FROM NODE AS n
WITH [1, 1, 3] AS xs
RETURN DISTINCT(xs) AS ys
```

**Result** — `([1, 3])`, `([1, 3])`, `([1, 3])`.

```text
FROM NODE AS n
WITH [1, 1, 3] AS xs
RETURN DISTINCT (xs) AS ys
```

**Result** — `[1, 1, 3]`.

## Writes and limits

An individual property in `SET` requires a scalar or NULL. A whole map in `SET $fields` specifies multiple assignments. If an error occurs, the changes [roll back together](write.en.md).

`query.read_max_ids` limits collection literals and parameters. `query.expression_max_depth` limits expression nesting. Element checks consume `query.work_budget`. When building lists and removing duplicates, take `query.sort_max_bytes` and `system.query_result_max_bytes` into account. See [settings](configuration.en.md).

```text
WRITE {
  CREATE NODE AS n SET total = REDUCE(acc = 0, x IN [3, 5, 7] | acc + x),
                       positive = ALL(x IN [3, 5, 7] WHERE x > 0);
  RETURN n.total, n.positive
}
```

**Result** — `total = 15, positive = TRUE`.
