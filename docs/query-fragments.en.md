# Fragment functions, boundaries, and subgraphs

[MDB Query reference](query.en.md) · [Direct membership and hierarchies](fragments.en.md) · [Set predicates](query-sets.en.md) · [Pattern matching](query-fragment-patterns.en.md) · [Русский](query-fragments.md)

Run the [setup for the route and five fragments](fragments.en.md#sample-data) once. In the results below, F2 stands for `fragment-2:1`, N3 for `node-3:1`, and E4 for `edge-4:1`.

**Reading the signatures.** Arguments `f`, `a`, and `b` are fragment objects from a binding or a `FRAGMENT(id)` expression. Passing a bare ID string in place of a fragment causes a compilation error. Sources follow `FROM` and return a stream of rows. Scalar and list functions operate on the current row, for example in `RETURN`. The functions in this chapter are available in read queries.

| Result | Functions |
|---|---|
| Object kind | [`TYPEOF`](#from-members-to-connections) |
| Chain of GraphIDs, cycle detection, or common ancestors | [`FRAGMENT_CHAIN`, `HAS_FRAGMENT_CYCLE`, `FRAGMENT_CYCLE`, `COMMON_ANCESTORS`](#depth-and-chains) |
| Stream of members from two fragments | [`MEMBER_UNION`, `MEMBER_INTERSECTION`, `MEMBER_DIFFERENCE`, `MEMBER_SYMMETRIC_DIFFERENCE`](#comparing-direct-member-sets) |
| Boolean result for two member sets | [`IS_SUBSET`, `SAME_MEMBERS`, `OVERLAPS`](#testing-set-relationships) |
| Stream of edges crossing the boundary | [`BOUNDARY_EDGES`, `INCOMING_EDGES`, `OUTGOING_EDGES`](#boundaries-and-subgraphs) |
| List of objects including the endpoints of member edges | [`SUBGRAPH`](#subgraph) |

If a fragment argument refers to a missing fragment, a source returns **zero rows** and a function in an expression returns **NULL**. Each operation has its own rules for an existing empty fragment.

## From members to connections

`TYPEOF(x) → string` identifies the kind of object. It accepts a node, edge, member, fragment, occurrence, or entity from a mixed stream. A missing object yields NULL. Use `TYPES(x)` for [declared type names](query-types.en.md).

For an occurrence, `TYPEOF(v)` returns `OCCURRENCE` and `TYPEOF(v.fragment)` returns `FRAGMENT`.

```text
FROM FRAGMENT('fragment-4:1') AS f
MATCH MEMBER m IN FRAGMENT f
RETURN TYPEOF(f) AS ownerGraph, TYPEOF(m) AS kind, TYPES(m) AS labels
```

**Result** — `ownerGraph = FRAGMENT, kind = EDGE, labels = []`.

`MATCH MEMBER NODE` restricts the choice of starting nodes. A subsequent regular `MATCH` searches the entire graph for their connections.

| Task | Construct |
|---|---|
| Retrieve member edges | `MATCH MEMBER EDGE e IN FRAGMENT f` |
| Find edges leading outside the fragment | `OUTGOING_EDGES(f)` |
| Require membership of both endpoints and the edge | [`IN FRAGMENT`](fragments.en.md#matching-within-a-fragment) |

```text
FROM FRAGMENT('fragment-2:1') AS f
MATCH MEMBER NODE n IN FRAGMENT f
MATCH (n)-[e]->(m)
RETURN n._id AS source, e._id AS link, m._id AS target
ORDER BY link
```

**Result** — `(N3, E3, N2)`, `(N4, E4, N3)`.

## Depth and chains

`FRAGMENT_CHAIN(v) → list<GraphID>` takes an **occurrence** from `MATCH OCCURRENCE` or `FRAGMENT_OCCURRENCES`. It returns the chain from the root through the current fragment, inclusive. Its length equals `v.depth`. The current fragment's GraphID alone is insufficient to reconstruct the chain.

For the root occurrence, the chain contains only the root. To retrieve distinct fragments, see [`NESTED IN`](fragments.en.md#descendants-and-occurrences).

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH OCCURRENCE v IN HIERARCHY OF f WITH DEPTH AS d
WHERE v.fragment._id = 'fragment-4:1'
RETURN d, FRAGMENT_CHAIN(v) AS chain
```

**Result** — `(3, [F1,F2,F4])`, `(3, [F1,F3,F4])`.

`FROM COMMON_ANCESTORS(a, b) AS g` yields one row per common ancestor fragment. It excludes the input fragments even when both arguments refer to the same fragment. The traversal follows the owners' memberships upward with no explicit depth bound. Multiple paths to the same ancestor yield a single row.

```text
FROM COMMON_ANCESTORS(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS g
RETURN g._id
```

**Result** — `_id = F1`.

### Detecting cycles

`HAS_FRAGMENT_CYCLE(f) → bool` checks whether a nesting cycle is reachable from the fragment. `FRAGMENT_CYCLE(f) → list<GraphID>` returns one such cycle. The first element repeats at the end. The result omits any path leading up to the cycle. The cycle returned may be longer than the shortest one.

Two independent paths to a shared descendant do not form a cycle.

```text
FROM FRAGMENT('fragment-1:1') AS f
RETURN HAS_FRAGMENT_CYCLE(f) AS cyclic, FRAGMENT_CYCLE(f) AS cycle
```

**Result** — `cyclic = false, cycle = []`.

In an isolated database containing the route data, create a cycle, then remove the membership you added.

```text
WRITE { ADD NODE('node-1:1') TO FRAGMENT('fragment-4:1'); }
```

**Result** — `0 rows, N1 added to F4`.

```text
FROM FRAGMENT('fragment-2:1') AS f
RETURN HAS_FRAGMENT_CYCLE(f) AS cyclic, FRAGMENT_CYCLE(f) AS cycle
```

**Result** — `cyclic = true, cycle = [F2,F4,F2]`.

```text
WRITE { REMOVE NODE('node-1:1') FROM FRAGMENT('fragment-4:1'); }
```

**Result** — `0 rows, N1 removed from F4`.

## Comparing direct member sets

Each source takes two fragments and returns one row per distinct member. It compares GraphIDs without expanding the hierarchy. Use `ORDER BY` to specify the order.

| Source | Inclusion rule |
|---|---|
| `MEMBER_UNION(a, b)` | Present in at least one fragment |
| `MEMBER_INTERSECTION(a, b)` | Present in both |
| `MEMBER_DIFFERENCE(a, b)` | Present in the first and absent from the second |
| `MEMBER_SYMMETRIC_DIFFERENCE(a, b)` | Present in exactly one fragment |

With identical arguments, union and intersection return all members, and both differences are empty. The union of an empty fragment and another fragment contains all members of the latter. A missing fragment in either argument yields zero rows.

```text
FROM MEMBER_UNION(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m._id, TYPEOF(m) AS kind
ORDER BY m._id
```

**Result** — `(N3, NODE)`, `(N4, NODE)`, `(E2, EDGE)`, `(E3, EDGE)`.

```text
FROM MEMBER_INTERSECTION(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m.name ORDER BY m._id
```

**Result** — `(Nizhny Novgorod)`, `(Station)`.

```text
FROM MEMBER_DIFFERENCE(FRAGMENT('fragment-3:1'), FRAGMENT('fragment-2:1')) AS m
RETURN m._id, m.hours
```

**Result** — `_id = E3, hours = 6`.

```text
FROM MEMBER_SYMMETRIC_DIFFERENCE(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m._id, m.hours ORDER BY m._id
```

**Result** — `(E2, 4)`, `(E3, 6)`.

## Testing set relationships

| Function → bool | True when | Equivalent for existing fragments |
|---|---|---|
| `IS_SUBSET(a, b)` | All members of a belong to b, including when the sets are equal | `a SUBSET OF b` |
| `SAME_MEMBERS(a, b)` | Both member sets are equal, even if the owners differ | `a CONTAINS EXACTLY b` |
| `OVERLAPS(a, b)` | At least one GraphID is shared | `a INTERSECTS b` |

For two empty sets, the first two functions return true and the third returns false. To compare against a list, a parameter, or a subquery result, use [set predicates](query-sets.en.md).

```text
FROM FRAGMENT AS f
RETURN f._id,
       IS_SUBSET(f, FRAGMENT('fragment-2:1')) AS subsetFlag,
       SAME_MEMBERS(f, FRAGMENT('fragment-2:1')) AS equalFlag,
       OVERLAPS(f, FRAGMENT('fragment-2:1')) AS commonFlag
ORDER BY f._id
```

**Result** — `(F1, false, false, true)`, `(F2, true, true, true)`, `(F3, false, false, true)`, `(F4, false, false, false)`, `(F5, true, false, false)`.

## Boundaries and subgraphs

A boundary edge connects a direct member node of the fragment to an external node. The edge itself may be inside or outside the fragment. Nested fragments remain unexpanded. A self-loop never crosses a boundary. Each qualifying parallel edge has its own GraphID and yields a separate row.

| Source → edges | Source node | Target node |
|---|---|---|
| `INCOMING_EDGES(f)` | Outside | Inside |
| `OUTGOING_EDGES(f)` | Inside | Outside |
| `BOUNDARY_EDGES(f)` | Either side | Opposite side |

If the fragment has no direct member nodes, all three sources are empty.

```text
FROM BOUNDARY_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, e._from, e._to ORDER BY e._id
```

**Result** — `(E2, N1, N3)`, `(E3, N3, N2)`.

```text
FROM INCOMING_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, NODE(e._from).name AS origin
```

**Result** — `_id = E2, origin = Moscow`.

```text
FROM OUTGOING_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, NODE(e._to).name AS destination
```

**Result** — `_id = E3, destination = Kazan`.

## SUBGRAPH

`SUBGRAPH(f) → list<member>` builds a list of objects. It includes all direct members and any missing endpoints of each member edge. Edges between members are included only if they are members themselves. Ownership alone does not add the owner or any descendants. The database remains unchanged.

The list is ordered by packed GraphID and contains each object once. An empty fragment yields `[]`. A missing fragment yields NULL. `UNWIND` expands the list after it has been built. The [response size limit](configuration.en.md) applies during list construction even with an outer `LIMIT`.

```text
FROM FRAGMENT('fragment-4:1') AS f
RETURN SIZE(MEMBERS(f)) AS directSize, SUBGRAPH(f) AS part
```

**Result** — `directSize = 1, part = [N3, N4, E4]`.

```text
FROM FRAGMENT('fragment-4:1') AS f
UNWIND SUBGRAPH(f) AS m
WHERE TYPEOF(m) = 'NODE'
RETURN m._id, m.name ORDER BY m._id
```

**Result** — `(N3, Nizhny Novgorod)`, `(N4, Station)`.

[Comparing sets](query-sets.en.md) · [Finding connections among members](query-fragment-patterns.en.md) · [Sources and traversals](fragments.en.md)
