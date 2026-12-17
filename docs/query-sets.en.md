# Sets and membership queries

[MDB Query reference](query.en.md) · [Direct members](fragments.en.md#direct-membership) · [Subqueries](query-subqueries.en.md) · [Quantifiers](query-lambdas.en.md) · [Pattern matching](query-fragment-patterns.en.md) · [Русский](query-sets.md)

[Operators](#finding-fragments-by-membership) · [Parameters](#single-members-and-list-parameters) · [Subquery](#member-sets-from-a-subquery) · [Hierarchy](#nested-fragments) · [NULL](#empty-sets-and-null)

A set predicate determines whether to keep the **current row**. The number of matching elements has no effect on the row count. To list the members of the union, intersection, or difference of two fragments, use the [`MEMBER_…` sources](query-fragments.en.md#comparing-direct-member-sets). For operations on entire query results, use [`UNION`, `INTERSECT`, `EXCEPT`](query-pipeline.en.md).

## Finding fragments by membership

```ebnf
left [ NOT ] CONTAINS ( ALL | ANY | NONE | EXACTLY ) right
left [ NOT ] SUBSET OF right
left [ NOT ] INTERSECTS right
```

The left and right operands can be lists, fragments, or `MEMBERS(f)` expressions. In set comparisons, `f` and `MEMBERS(f)` denote the same set of direct member GraphIDs, including both nodes and edges. Passing a fragment on the right does not add its owner, child fragments, or external edge endpoints.

All examples use the [five route fragments](fragments.en.md#sample-data). Top-level duplicates and ordering have no effect on the result. Types matter for non-NULL values. For example, `[1] INTERSECTS ['1']` is false. A nested list counts as a single element whose internal order matters.

| Predicate | When true (assuming all elements are defined) |
|---|---|
| `A CONTAINS ALL B` | Every element of B belongs to A |
| `A CONTAINS ANY B` | A and B have at least one element in common |
| `A CONTAINS NONE B` | A and B have no elements in common |
| `A CONTAINS EXACTLY B` | Every element of B belongs to A and vice versa |
| `A SUBSET OF B` | Every element of A belongs to B |
| `A INTERSECTS B` | Same as `CONTAINS ANY` |

### CONTAINS ALL

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL ['node-3:1', 'node-4:1', 'node-3:1']
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

### CONTAINS ANY and INTERSECTS

Intersection is symmetric. Swapping the left and right operands leaves the result unchanged.

```text
FROM FRAGMENT AS f
WHERE MEMBERS(f) CONTAINS ANY ['node-3:1', 'node-4:1']
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-1:1)`, `(fragment-2:1)`, `(fragment-3:1)`.

```text
FROM FRAGMENT AS f
WHERE ['node-3:1', 'node-4:1'] INTERSECTS f
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-1:1)`, `(fragment-2:1)`, `(fragment-3:1)`.

### CONTAINS NONE

[`SUBGRAPH(f)`](query-fragments.en.md#subgraph) includes any missing endpoints of member edges. These additional endpoints do not count as members.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS NONE ['node-3:1', 'node-4:1']
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-4:1)`, `(fragment-5:1)`.

### CONTAINS EXACTLY

To compare only the node sets for exact equality, first collect the nodes using [`COLLECT { … }`](#member-sets-from-a-subquery).

```text
FROM FRAGMENT AS f
WHERE f CONTAINS EXACTLY ['edge-2:1', 'node-4:1', 'node-3:1']
RETURN f._id
```

**Result** — `_id = fragment-2:1`.

### SUBSET OF and negation

Equality is allowed. The empty set is a subset of every defined set.

```text
FROM FRAGMENT AS f
WHERE f SUBSET OF FRAGMENT('fragment-2:1')
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-5:1)`.

Negation applies to the entire test. For defined elements, `A NOT CONTAINS ALL B` means that at least one element of B is missing from A. To require zero matches, use `CONTAINS NONE`.

```text
FROM FRAGMENT AS f
WHERE f NOT SUBSET OF FRAGMENT('fragment-2:1')
  AND f NOT INTERSECTS ['edge-4:1']
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-1:1)`, `(fragment-3:1)`.

## Single members and list parameters

`id [NOT] IN MEMBERS(f)` tests a single direct membership. The left operand must be a GraphID such as `n._id` and the right operand must be a stream of members. A missing fragment yields an unknown result. For an existing empty fragment, `IN` is false even with NULL on the left.

When comparing against a member set, the compiler parses a string literal on the left and strings in a **literal list** as GraphIDs. A string such as `'Moscow'` in that list causes an error.

```text
FROM FRAGMENT AS f
WHERE 'node-4:1' IN MEMBERS(f)
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

Parameters retain their types. Use `graphIds` or a `list` of `graphId` elements. The `stringValue` field produces a string, which cannot match a GraphID in a set comparison. Set the following parameter map in Workspace for both queries, then clear the parameters.

```json
{"ids":{"graphIds":{"ids":["node-3:1","node-4:1"]}}}
```

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL $ids
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

The `ALL` quantifier lets you apply a custom condition to each element.

```text
FROM FRAGMENT AS f
WHERE ALL(id IN $ids WHERE id IN MEMBERS(f))
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

## Member sets from a subquery

The subquery must return one column. When comparing a list against a fragment, the server compares node and edge objects in the list by GraphID. If the subquery returns no rows, `CONTAINS ALL` succeeds for every fragment. Use a separate `EXISTS` condition to require a nonempty result.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL COLLECT {
  FROM NODE AS n WHERE n.name IN ('Nizhny Novgorod', 'Station')
  RETURN n._id
}
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

The subquery can access the current `f`. When comparing two lists, explicitly convert strings with `graph_id` to compare them as GraphIDs.

```text
FROM FRAGMENT AS f
WHERE COLLECT {
  FROM NODE AS n WHERE n._id IN MEMBERS(f)
  RETURN n._id
} CONTAINS EXACTLY [graph_id('node-3:1'), graph_id('node-4:1')]
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

## Nested fragments

```ebnf
fragment [ NOT ] TRANSITIVELY [ MAX DEPTH k ] CONTAINS ( ALL | ANY | NONE | EXACTLY ) right
```

Only the **fragment on the left** expands to the union of the direct member sets of the root and its descendants. The right operand remains an ordinary set. The modifier cannot follow `MEMBERS(f)` or precede `SUBSET OF` or `INTERSECTS`. To look for any match transitively, use `CONTAINS ANY`.

The root is at depth 1. The value `k` must be a positive integer literal within `query.match_max_depth`. Even in a cycle, each fragment expands only on its first visit at minimum depth. Repeated members have no effect on the result.

```text
FROM FRAGMENT AS f
WHERE f TRANSITIVELY MAX DEPTH 2 CONTAINS ANY ['edge-4:1']
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`, `(fragment-4:1)`.

## Empty sets and NULL

The following rules apply to two defined sets with no NULL elements.

| A | B | ALL | ANY and INTERSECTS | NONE | EXACTLY | SUBSET OF |
|---|---|---|---|---|---|---|
| Empty | Empty | Yes | No | Yes | Yes | Yes |
| Nonempty | Empty | Yes | No | Yes | No | No |
| Empty | Nonempty | No | No | Yes | No | Yes |

**NULL in place of a set** yields an unknown result, including when `FRAGMENT(id)` finds no object. Negation preserves the unknown result. `WHERE` keeps only rows for which the predicate is true.

**NULL among the elements** leaves the result unknown if the known elements are insufficient to decide. For `ANY` and `INTERSECTS`, a single matching pair establishes a true result. For `ALL`, one element known to be absent establishes a false result. `EXACTLY` checks containment in both directions.

**Cost.** The server first collects distinct keys from the right operand within the `query.sort_max_bytes` limit, then checks the left operand. It can stop scanning the left side once the result is known. For a single GraphID in a read query, use `IN MEMBERS(f)` to check a specific fragment–member pair. Reading membership, traversing the hierarchy, and checking elements share a [work budget](configuration.en.md).

```text
FROM NODE('node-1:1') AS n
RETURN CASE WHEN [1] CONTAINS ANY [1,NULL] THEN 'yes' ELSE 'no' END AS anyHit,
       CASE WHEN [1] CONTAINS ALL [2,NULL] THEN 'yes' ELSE 'no' END AS allHit,
       CASE WHEN [1] CONTAINS NONE [2,NULL] THEN 'yes'
            WHEN [1] NOT CONTAINS NONE [2,NULL] THEN 'no'
            ELSE 'unknown' END AS noHits
```

**Result** — `anyHit = yes, allHit = no, noHits = unknown`.

[Comparison operators](query-predicates.en.md) · [Lists and quantifiers](query-lambdas.en.md) · [Graph patterns](query-fragment-patterns.en.md)
