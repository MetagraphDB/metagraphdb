# Fragments, members, and hierarchies

[MDB Query reference](query.en.md) · [Data model](model.en.md) · [Creating fragments and editing membership](write.en.md) · [Subgraphs and boundaries](query-fragments.en.md) · [Sets](query-sets.en.md) · [Pattern matching](query-fragment-patterns.en.md) · [Русский](fragments.md)

Each fragment belongs to a single node or edge. Its direct members are the nodes and edges explicitly added to it. **Nesting** occurs when a direct member owns another fragment. Adjacency in the graph has no effect on nesting.

For ordinary traversal, start with an owner or a member. [Find and move a node inside an edge](nesting.en.md).

| Task | Construct | Each row represents |
|---|---|---|
| Retrieve a fragment | [`FROM FRAGMENT`, `FRAGMENT(id)`, `FRAGMENT_BY_ID(id)`](#owner-and-fragment) | One fragment |
| List members | [`MEMBERS`, `MATCH MEMBER`](#direct-membership) | One direct membership |
| Check for a match or count items | [`EXISTS`, `COUNT { MATCH … }`, `SIZE`](#checking-for-matches-and-counting) | The original object with a Boolean result or a count |
| Find connections among members | [`IN FRAGMENT`](#matching-within-a-fragment) | One graph pattern match |
| Retrieve each descendant once | [`NESTED IN`](#descendants-and-occurrences) | A distinct descendant |
| Track different paths to the same fragment | [`OCCURRENCE`, `FRAGMENT_OCCURRENCES`](#descendants-and-occurrences) | One path from the root, including the root itself |
| Find fragments that contain a member | [`CONTAINING`](#reverse-lookup) | A distinct containing fragment |

## Nesting operators

In MDB Query 0.13, `>>` goes from an owner to a direct member. Use `<<` to return to any owner. Both positions accept a node `(n)` or an edge `[e]`. A member can have several owners. To create this example, run [the nested write](write.en.md#writing-nested-objects) once in a fresh database.

```text
FROM EDGE AS payment WHERE payment.name = 'Pay'
MATCH [payment] >> [step] >> (event)
MATCH (a)-[step]->(b)
RETURN a.name AS source, b.name AS target, event.name AS detail
```

The result is `Checkout`, `Bank`, `Sign`. The two endpoints describe the connection. Only `event` belongs to `step`. Use a repeated name to test membership, for example `MATCH [payment] >> (b)`.

```text
FROM NODE AS x WHERE x.name = 'Sign'
MATCH (x) <<{1,3} [owner] WITH DEPTH AS d
RETURN owner.name AS operation, d AS depth ORDER BY depth
```

This returns `Step` at depth 1 and `Pay` at depth 2. A range traverses both kinds of object. Brackets and filters apply to the result. Each starting row returns each ID once at its smallest depth **within the range**. `{2}` requires exactly two steps, even if a shorter route exists. Depth zero denotes the starting object. Cycles can lead back to it. Each branch counts ordinary hops and upper bounds towards `query.match_max_depth`.

Use `WITH DEPTH` after the last nesting step of a single branch. It measures that step alone. An unmatched `OPTIONAL MATCH` yields nulls. `EXISTS`, `COUNT { MATCH … }` and write selections accept ranges without a depth binding. Scoped `IN FRAGMENT` patterns only support ordinary graph steps. Every hop requires visibility and `EXPAND` on its owner.

## Sample data

In an empty database with `machine_id: 1`, run **only the first WRITE block** from the [Moscow → Kazan route](model.en.md#create-a-route-in-one-transaction), then run the query below. All four chapters on fragments use this dataset. Run the setup just once. In an existing database, substitute the actual GraphIDs.

Below, **N1** stands for `node-1:1`, **E2** for `edge-2:1`, and **F3** for `fragment-3:1`. Use full identifiers in queries. Names defined in a `WRITE` block are local to that block.

```text
WRITE {
  LET a = NODE('node-1:1');
  LET b = NODE('node-2:1');
  LET c = NODE('node-3:1');
  CREATE NODE AS d SET name = 'Station';
  CREATE NODE AS z SET name = 'Depot';
  CREATE EDGE FROM d TO c AS access SET name = 'Access';
  CREATE EDGE FROM b TO z AS exitLink SET name = 'Exit';
  CREATE FRAGMENT FOR a AS west;
  CREATE FRAGMENT FOR b AS east;
  CREATE FRAGMENT FOR d AS shared;
  CREATE FRAGMENT FOR z AS vacant;
  ADD c TO west; ADD d TO west; ADD EDGE('edge-2:1') TO west;
  ADD c TO east; ADD d TO east; ADD EDGE('edge-3:1') TO east;
  ADD access TO shared;
  RETURN d, z, access, exitLink, west, east, shared, vacant
}
```

**Result** — `d = N4, z = N5, access = E4, exitLink = E5, west = F2, east = F3, shared = F4, vacant = F5`.

| Edge | Direction | Property |
|---|---|---|
| E1 | N1 Moscow → N2 Kazan | `name = 'Express'` |
| E2 | N1 Moscow → N3 Nizhny Novgorod | `hours = 4` |
| E3 | N3 Nizhny Novgorod → N2 Kazan | `hours = 6` |
| E4 | N4 Station → N3 Nizhny Novgorod | `name = 'Access'` |
| E5 | N2 Kazan → N5 Depot | `name = 'Exit'` |

| Fragment | Owner | Direct members | Child fragments |
|---|---|---|---|
| F1 | E1 | N1, N2, N3, E2, E3 | F2 via N1, F3 via N2 |
| F2 | N1 | N3, N4, E2 | F4 via N4 |
| F3 | N2 | N3, N4, E3 | F4 via N4 |
| F4 | N4 | E4 | None |
| F5 | N5 | Empty | None |

To retrieve objects along with any external edge endpoints, use a [subgraph](query-fragments.en.md#boundaries-and-subgraphs).

## Owner and fragment

```ebnf
FROM FRAGMENT AS f
FROM FRAGMENT(id) AS f
FROM FRAGMENT_BY_ID(id) AS f
```

The first form reads all fragments, including empty ones. The other two forms are equivalent and return at most one row. They accept a fragment GraphID as a canonical string literal, a parameter, or an expression. The system field `f._id` holds the fragment's GraphID and `f._owner` holds its owner's GraphID. Fragments have no user-defined properties.

The `_fragment` field of a node or edge holds the GraphID of its own fragment or NULL. Membership in another fragment leaves this field unchanged. To access the owner's properties, use the constructor for its kind, such as `EDGE(f._owner).name`.

A missing fragment yields NULL in an expression and zero rows as a source. In both cases, the member stream has size zero.

```text
FROM FRAGMENT AS f
RETURN f._id, f._owner, SIZE(MEMBERS(f)) AS directSize
ORDER BY f._id
```

**Result** — `(F1, E1, 5)`, `(F2, N1, 3)`, `(F3, N2, 3)`, `(F4, N4, 1)`, `(F5, N5, 0)`.

```text
FROM EDGE AS r WHERE r.name = 'Express'
RETURN r._fragment AS fragmentId, FRAGMENT(r._fragment)._owner AS ownerId
```

**Result** — `fragmentId = F1, ownerId = E1`.

```text
FROM FRAGMENT_BY_ID('fragment-5:1') AS f
RETURN f._id, SIZE(MEMBERS(f)) AS emptySize,
       SIZE(MEMBERS(FRAGMENT('fragment-99:1'))) AS absentSize
```

**Result** — `_id = F5, emptySize = 0, absentSize = 0`.

## Direct membership

```ebnf
FROM MEMBERS(fragment) AS m
MATCH MEMBER [ NODE | EDGE ] m IN FRAGMENT fragment [ WHERE condition ]
```

`fragment` is a fragment-valued expression such as `f` or `FRAGMENT(r._fragment)`. This pattern does not accept a GraphID alone after `IN FRAGMENT`. `FROM MEMBERS` starts the query with members. `MATCH MEMBER` binds a member for each row from the previous stage, keeping both the fragment and its member in scope.

Each GraphID occurs only once per fragment. The same object can belong to multiple fragments. A binding that can hold either a node or an edge exposes `_id`, `_properties`, and user-defined properties. Filtering by `TYPEOF(m)` leaves the static type of the binding unchanged.

For the next example, set the `root` [parameter](query.en.md#passing-values-from-an-application) in Workspace. Clear the parameters after running the query.

```json
{"root":{"graphId":"fragment-1:1"}}
```

```text
FROM FRAGMENT($root) AS f
MATCH MEMBER m IN FRAGMENT f
RETURN f._owner AS ownerId, m._id AS memberId, m.name, m.hours
ORDER BY m._id
```

**Result** — `(E1, N1, Moscow, NULL)`, `(E1, N2, Kazan, NULL)`, `(E1, N3, Nizhny Novgorod, NULL)`, `(E1, E2, NULL, 4)`, `(E1, E3, NULL, 6)`.

```text
FROM MEMBERS(FRAGMENT('fragment-1:1')) AS m
RETURN m._id, TYPEOF(m) AS kind
ORDER BY m._id
```

**Result** — `(N1, NODE)`, `(N2, NODE)`, `(N3, NODE)`, `(E2, EDGE)`, `(E3, EDGE)`.

`MATCH MEMBER EDGE` exposes edge system fields. `MATCH MEMBER NODE` lets you [start a new traversal from the node](query-fragments.en.md#from-members-to-connections). A regular `MATCH` drops rows with no matches. `OPTIONAL MATCH` retains them with NULL in the new columns.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH MEMBER EDGE e IN FRAGMENT f
RETURN e._id, e._from, e._to, e.hours
ORDER BY e._id
```

**Result** — `(E2, N1, N3, 4)`, `(E3, N3, N2, 6)`.

```text
FROM FRAGMENT('fragment-5:1') AS f
OPTIONAL MATCH MEMBER NODE n IN FRAGMENT f
RETURN f._id AS fragmentId, n._id AS memberId
```

**Result** — `fragmentId = F5, memberId = NULL`.

## Checking for matches and counting

```ebnf
SIZE(MEMBERS(fragment))
SIZE(FRAGMENT_OCCURRENCES(fragment))
COUNT "{" MATCH pattern [ WHERE condition ] "}"
EXISTS "{" MATCH pattern [ WHERE condition ] "}"
```

`SIZE` returns the number of items in a stream as an integer. For the length of a regular list, use [`LENGTH`](query-lambdas.en.md). `COUNT { … }` counts matches separately for each outer row, including rows with zero matches. `COUNT(*)` [aggregates](query-aggregation.en.md) rows already produced. `EXISTS` stops at the first qualifying match.

Names defined inside the braces are local. The braces also accept nesting, occurrence, and reverse lookup patterns. Use `v.depth` to access the depth of an occurrence. The `WITH DEPTH AS` suffix applies to the outer pattern.

```text
FROM FRAGMENT AS f
WHERE EXISTS { MATCH MEMBER EDGE e IN FRAGMENT f WHERE e.hours >= 4 }
RETURN f._id, SIZE(MEMBERS(f)) AS total,
       COUNT { MATCH MEMBER NODE n IN FRAGMENT f } AS cities,
       COUNT { MATCH MEMBER EDGE e IN FRAGMENT f WHERE e.hours >= 4 } AS legs
ORDER BY f._id
```

**Result** — `(F1, 5, 3, 2)`, `(F2, 3, 2, 1)`, `(F3, 3, 2, 1)`.

## Matching within a fragment

```ebnf
IN FRAGMENT "(" id ")" [ TRANSITIVELY [ MAX DEPTH k ] ] "{" MATCH pattern [ WHERE condition ] "}"
IN FRAGMENT fragment [ TRANSITIVELY [ MAX DEPTH k ] ] "{" MATCH pattern [ WHERE condition ] "}"
```

This construct follows the starting node binding in `FROM` and its optional `WHERE` clause. The parenthesized form accepts an ID. The unparenthesized form accepts a fragment-valued expression, as in `IN FRAGMENT FRAGMENT_BY_ID($root)`. An empty scope or a missing fragment yields zero matches.

The starting node, every edge, and every node reached must belong to the scope. This rule also applies to a nested `EXISTS { MATCH … }` in the scope's condition. The query returns all matches. To check for a match once per fragment, use [`CONTAINS PATTERN`](query-fragment-patterns.en.md).

```text
FROM NODE('node-1:1') AS a
IN FRAGMENT('fragment-1:1') {
  MATCH p = ACYCLIC (a)-->{1,2}(b)
  WHERE b.name = 'Kazan'
}
RETURN p
```

**Result** — `p = N1 → E2 → N3 → E3 → N2`.

`TRANSITIVELY` combines the members of the root and all its descendants. The nesting depth limit is independent of the number of edge hops. Set hop bounds separately in the [path pattern](query-paths.en.md).

```text
FROM NODE('node-4:1') AS a
IN FRAGMENT('fragment-1:1') TRANSITIVELY MAX DEPTH 3 {
  MATCH (a)-[e]->(b)
}
RETURN e._id, b.name
```

**Result** — `_id = E4, name = Nizhny Novgorod`.

## Descendants and occurrences

```ebnf
MATCH FRAGMENT g NESTED IN fragment [ MAX DEPTH k ]
MATCH OCCURRENCE v IN HIERARCHY OF fragment [ MAX DEPTH k ] [ WITH DEPTH AS d ]
FROM FRAGMENT_OCCURRENCES(fragment) AS v
```

The root is at depth **1**. Each step down follows a direct member to the fragment it owns. This member can also be an edge. The inclusive limit `k` is a decimal integer from 1 to `query.match_max_depth` (usually 64) with no leading zeros. Without `MAX DEPTH`, traversal can continue past depth 64, subject to query resource limits.

`NESTED IN` skips the root and returns each descendant once. If paths to a descendant have different lengths, any one path within the limit is sufficient.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH FRAGMENT g NESTED IN f MAX DEPTH 3
RETURN g._id
ORDER BY g._id
```

**Result** — `(F2)`, `(F3)`, `(F4)`.

`OCCURRENCE` produces one row per path, including the root itself. Repeating a fragment on the current path ends that branch. Independent paths to the same fragment are preserved. Each occurrence exposes `v.fragment` (a fragment) and `v.depth` (an integer). The name introduced by `WITH DEPTH AS d` gives the same depth.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH OCCURRENCE v IN HIERARCHY OF f MAX DEPTH 3 WITH DEPTH AS d
RETURN v.fragment._id AS fragmentId, d, FRAGMENT_CHAIN(v) AS chain
ORDER BY d, fragmentId
```

**Result** — `(F1, 1, [F1])`, `(F2, 2, [F1,F2])`, `(F3, 2, [F1,F3])`, `(F4, 3, [F1,F2,F4])`, `(F4, 3, [F1,F3,F4])`.

`FRAGMENT_OCCURRENCES` returns a stream of occurrences and takes no depth parameter. The number of paths can far exceed the number of fragments. To stop at a given depth, use `MATCH OCCURRENCE … MAX DEPTH`. A condition such as `WHERE v.depth = 3` only filters the rows the traversal produces.

```text
FROM FRAGMENT_OCCURRENCES(FRAGMENT('fragment-1:1')) AS v
RETURN SUM(SIZE(MEMBERS(v.fragment))) AS memberships, MAX(v.depth) AS deepest
```

**Result** — `memberships = 13, deepest = 3`.

```text
FROM FRAGMENT('fragment-1:1') AS f
RETURN SIZE(FRAGMENT_OCCURRENCES(f)) AS visits,
       COUNT { MATCH FRAGMENT g NESTED IN f MAX DEPTH 2 } AS children,
       COUNT { MATCH OCCURRENCE v IN HIERARCHY OF f WHERE v.depth = 3 } AS leaves
```

**Result** — `visits = 5, children = 2, leaves = 2`.

## Reverse lookup

```ebnf
MATCH FRAGMENT f CONTAINING object DIRECTLY [ WITH DEPTH AS d ]
MATCH FRAGMENT f CONTAINING object TRANSITIVELY [ MAX DEPTH k ] [ WITH DEPTH AS d ]
```

`object` is a previously bound node or edge, possibly from an outer query. For mixed member types, use `MATCH MEMBER NODE` or `MATCH MEMBER EDGE` first. If you know the GraphID, put `NODE($id)` or `EDGE($id)` in `FROM`.

`DIRECTLY` returns only direct memberships at depth 1. Ownership does not count as membership.

```text
FROM NODE('node-4:1') AS n
MATCH FRAGMENT f CONTAINING n DIRECTLY WITH DEPTH AS d
RETURN f._id, d
ORDER BY f._id
```

**Result** — `(F2, 1)`, `(F3, 1)`.

`TRANSITIVELY` follows each containing fragment to its owner and looks for fragments containing the owner. It returns each containing fragment once at its minimum depth. `MAX DEPTH 1` gives the same result as `DIRECTLY`.

```text
FROM NODE('node-4:1') AS n
MATCH FRAGMENT f CONTAINING n TRANSITIVELY WITH DEPTH AS d
RETURN f._id AS fragmentId, d
ORDER BY d, fragmentId
```

**Result** — `(F2, 1)`, `(F3, 1)`, `(F1, 2)`.

```text
FROM EDGE('edge-4:1') AS e
MATCH FRAGMENT f CONTAINING e TRANSITIVELY MAX DEPTH 2 WITH DEPTH AS d
RETURN f._id, d
ORDER BY d, f._id
```

**Result** — `(F4, 1)`, `(F2, 2)`, `(F3, 2)`.

To find the common ancestors of two fragments, use [`COMMON_ANCESTORS`](query-fragments.en.md#depth-and-chains).

[Data model](model.en.md) · [Subgraphs and membership operations](query-fragments.en.md) · [Query limits](configuration.en.md)
