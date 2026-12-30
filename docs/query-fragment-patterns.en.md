# Finding fragments by graph pattern

[MDB Query reference](query.en.md) · [MATCH](paths.en.md) · [Comparing membership sets](query-sets.en.md) · [Subgraph](query-fragments.en.md#subgraph) · [Русский](query-fragment-patterns.md)

[CONTAINS PATTERN](#contains-pattern) · [EXISTS](#nested-match) · [Hierarchy](#searching-a-hierarchy) · [Name scope](#outer-bindings) · [Types](#types-in-patterns) · [Empty fragments and NULL](#empty-fragments-and-null)

The examples use the [five route fragments](fragments.en.md#sample-data).

| Task | Construct | Result |
|---|---|---|
| Check whether known objects are present | [`f CONTAINS ALL ids`](query-sets.en.md) | A condition on a set of GraphIDs |
| Find fragments with a given connection | `f CONTAINS PATTERN { … }` | A structural condition |
| Check whether a connection exists in a given fragment | `EXISTS { IN FRAGMENT f { MATCH … } }` | True or false |
| Retrieve the matching objects and paths | [`FROM NODE … IN FRAGMENT … { MATCH … } RETURN …`](fragments.en.md#matching-within-a-fragment) | Rows with bindings available outside the block |

## CONTAINS PATTERN

```ebnf
fragment [ NOT ] [ TRANSITIVELY [ MAX DEPTH k ] ]
  CONTAINS PATTERN "{" [ MATCH ] pattern [ WHERE condition ] "}"
```

The left operand must be a fragment-valued expression. The forms with and without `MATCH` are equivalent. The predicate is true if at least one combination of nodes and edges satisfies the pattern and the condition. The search stops at the first match. Each qualifying outer row is retained once, even if the graph contains several matching parallel edges. Any duplicates already present in the input remain.

Each hop requires **explicit membership of both nodes and the edge itself**. Including missing endpoints in `SUBGRAPH(f)` leaves membership unchanged.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS PATTERN {
  (a {name:'Moscow'})-[e {hours:4}]->(b {name:'Nizhny Novgorod'})
}
RETURN f._id
```

**Result** — `_id = fragment-1:1`.

### Nodes, chains, and branches

| Form | Rule |
|---|---|
| `(a)` | One named node, with no required edges |
| `(a)-->(b)`, `(b)<--(a)` | Both forms specify the same direction. The edge name is optional |
| `(a)-[e]->(b)` | The binding `e` is available in the local condition |
| `(a:City {name:'Moscow'})`, `[e:Leg {hours:4}]` | The type and all specified properties must match together |
| `(a)-->(b)-->(c)` | Both hops are required. A continuous chain cannot reuse an edge |
| `(a)-->(b), (b)-->(c)` | After a comma, a new branch starts from a bound node. It tracks used edges independently |

Reusing a name refers to the same object. Different names can refer to the same node. To require distinct nodes, explicitly compare `a._id <> b._id`. A property map requires unique names and accepts literals, parameters, or constant constructor expressions as values. Put conditions involving calculations in `WHERE`.

Only fixed-length patterns are allowed. For `WALK`, `ACYCLIC`, `TRAIL`, `CYCLE`, and `SHORTEST`, use a [regular traversal within a fragment scope](fragments.en.md#matching-within-a-fragment).

```text
FROM FRAGMENT AS f
WHERE f CONTAINS PATTERN { MATCH (n {name:'Station'}) }
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS PATTERN {
  (m)<-[firstLeg]-(a), (m)-[lastLeg]->(b)
  WHERE a._id <> b._id AND firstLeg.hours + lastLeg.hours = 10
}
RETURN f._id
```

**Result** — `_id = fragment-1:1`.

## Nested MATCH

```ebnf
[ NOT ] EXISTS "{"
  IN FRAGMENT scope [ TRANSITIVELY [ MAX DEPTH k ] ] "{"
    MATCH pattern [ WHERE condition ]
  "}"
"}"
```

`scope` is a fragment-valued expression such as `f` or a parenthesized identifier such as `('fragment-1:1')`. This form requires the `MATCH` keyword. You can declare the first node inside the pattern.

Use `NOT EXISTS { … }` for negation. The usual rules for [logical conditions](query-predicates.en.md) apply inside the filter. A condition that evaluates to NULL fails to establish a match.

```text
FROM FRAGMENT AS f
WHERE EXISTS {
  IN FRAGMENT f {
    MATCH (a)-[e]->(b)
    WHERE a.name = 'Moscow' AND e.hours = 4 AND b.name = 'Nizhny Novgorod'
  }
}
RETURN f._id
```

**Result** — `_id = fragment-1:1`.

## Searching a hierarchy

`TRANSITIVELY` checks the **union** of the member sets of the root and its descendants. Parts of a match can come from different levels and branches. The scope excludes ancestors of the root.

The root is at depth 1. `MAX DEPTH` takes a positive integer literal up to and including `query.match_max_depth`. Nesting depth and the length of a chain of graph edges have separate limits. Without a depth limit, the search covers the entire reachable hierarchy. It visits each fragment once at its minimum depth. The server builds the transitive union before looking for the first match. A low [`query.sort_max_bytes`](configuration.en.md) limit may leave insufficient memory for all members.

```text
FROM FRAGMENT AS f
WHERE f TRANSITIVELY MAX DEPTH 2 CONTAINS PATTERN {
  (a {name:'Station'})-[e {name:'Access'}]->(b {name:'Nizhny Novgorod'})
}
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-2:1)`, `(fragment-3:1)`.

```text
FROM FRAGMENT AS f
WHERE EXISTS {
  IN FRAGMENT f TRANSITIVELY MAX DEPTH 3 {
    MATCH (a)-[e {name:'Access'}]->(b)
  }
}
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-1:1)`, `(fragment-2:1)`, `(fragment-3:1)`.

## Outer bindings

If a name is already bound to a node in the outer query, the search checks that specific node, including its membership. For a new name, it tries matching nodes from the member set. Any externally bound starting nodes of additional branches must also belong to the scope.

Names declared inside `EXISTS` or `CONTAINS PATTERN` are local. They are unavailable in the outer `RETURN`.

```text
FROM NODE AS a
WHERE EXISTS {
  IN FRAGMENT('fragment-1:1') {
    MATCH (a)-[e]->(b) WHERE e.hours > 0
  }
}
RETURN a.name ORDER BY a._id
```

**Result** — `(Moscow)`, `(Nizhny Novgorod)`.

## Types in patterns

The compiler checks type names against the [catalog](query-types.en.md). Nodes require node types and edges require edge types. An unknown type or the wrong object kind causes a compilation error. The search checks the assignment for an explicit type and evaluates the condition for a computed type.

Run each definition separately in an isolated database containing the route data. Declaring a computed type validates existing data.

```text
CREATE TYPE City ON NODE AS n WHERE n.name IN ('Moscow','Kazan','Nizhny Novgorod')
(name string NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = CITY`.

```text
CREATE TYPE Leg ON EDGE AS e WHERE e.hours IS NOT NULL (hours int NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = LEG`.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS PATTERN { (a:City)-[:Leg]->(b:City) }
RETURN f._id
```

**Result** — `_id = fragment-1:1`.

To restore the original route graph, drop both definitions in separate commands. The nodes and edges remain.

```text
DROP TYPE Leg
```

**Result** — `action = DROP, kind = TYPE, name = LEG`.

```text
DROP TYPE City
```

**Result** — `action = DROP, kind = TYPE, name = CITY`.

## Empty fragments and NULL

| Search scope | `f CONTAINS PATTERN { (n) }` | `f NOT CONTAINS PATTERN { (n) }` | `EXISTS { IN FRAGMENT f { MATCH (n) } }` | `NOT EXISTS` |
|---|---|---|---|---|
| Contains a node | True | False | True | False |
| Edges only or empty | False | True | False | True |
| Missing fragment | Unknown | Unknown | False | True |

```text
FROM FRAGMENT AS f
WHERE f NOT CONTAINS PATTERN { (n) }
RETURN f._id ORDER BY f._id
```

**Result** — `(fragment-4:1)`, `(fragment-5:1)`.

When testing for a missing fragment, start from an existing object so the input row survives the `FROM` stage. Negating an unknown result leaves it unknown.

```text
FROM NODE('node-1:1') AS n
WHERE NOT EXISTS { IN FRAGMENT('fragment-99:1') { MATCH (a) } }
RETURN n._id
```

**Result** — `_id = node-1:1`.

```text
FROM NODE('node-1:1') AS n
WHERE FRAGMENT('fragment-99:1') NOT CONTAINS PATTERN { (a) }
RETURN n._id
```

**Result** — `0 rows`.

[Regular graph patterns](paths.en.md) · [Chains and boundaries](query-fragments.en.md) · [Reverse lookup](fragments.en.md#reverse-lookup)
