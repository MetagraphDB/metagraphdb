# Fixed-length graph patterns with MATCH

[MDB Query reference](query.en.md) · [Reading](read.en.md) · [Traversals and shortest paths](query-paths.en.md) · [Русский](paths.md)

| Task | Construct |
|---|---|
| Return one row per match | [Directed patterns](#directed-patterns), [chains and branches](#chains-and-branches) |
| Check properties or an entity's type | [Property maps](#property-maps), [node and edge types](#node-and-edge-types) |
| Keep the input row when there is no matching connection | [OPTIONAL MATCH](#optional-matches) |
| Skip rows without a matching connection | [EXISTS and NOT EXISTS](#testing-for-existence) |
| Count matches for each row | [COUNT { MATCH … }](#counting-matches) |
| Traverse a variable number of edges | [Reachability](#reachability), [all simple paths](#all-simple-paths) |

**Sample data.** Run the [route creation block](model.en.md#create-a-route-in-one-transaction) once in an empty database with `machine_id = 1`. Only the [section on types](#node-and-edge-types) requires additional definitions.

## Directed patterns

`MATCH` extends the input row. Names in parentheses denote nodes and a name in square brackets denotes an edge. With zero matches, the input row drops out. Two matches produce two rows containing both the original and the new variables. Edges connecting the same pair of nodes count separately, even when the query leaves them unnamed.

```ebnf
FROM source AS a [ WHERE condition ] MATCH pattern [ WHERE condition ]
MATCH "(" name ":" type [ map ] ")" [ chain ] [ WHERE condition ]

pattern = node chain | filtered_node
chain   = hop { hop } { "," node hop { hop } }
node    = "(" name [ ":" type ] [ map ] ")"
hop     = ( "-->" | "<--" | "-" edge "->" | "<-" edge "-" ) node
edge    = "[" [ name ] [ ":" type ] [ map ] "]"
```

Start with a bound node, or use `(a)-[e]->(b)` to read both endpoints of a bound edge. Use `[e] >> (x)` for [members of that edge](fragments.en.md#nesting-operators). Immediately after `FROM NODE AS a` or `FROM TYPE(City) AS a`, start with `(a)`. A later stage can start from any node in scope, such as one bound by `MATCH MEMBER NODE`. A standalone `MATCH` requires a type for its starting node. In a pattern with no hops, the node must have a type or a property map.

| Form | Direction relative to `a` | New names if only `a` is bound |
|---|---|---|
| `(a)-->(b)`, `(a)-[]->(b)` | From `a` to `b` | `b` |
| `(a)<--(b)`, `(a)<-[]-(b)` | From `b` to `a` | `b` |
| `(a)-[e]->(b)` | `e._from = a._id`, `e._to = b._id` | `e`, `b` |
| `(a)<-[e]-(b)` | `e._from = b._id`, `e._to = a._id` | `e`, `b` |

`WHERE` before the pattern filters starting nodes. `WHERE` after the pattern can also refer to edges and nodes reached. You can return entire objects, their GraphIDs, or their properties. To search in both directions in a single hop, use [ACYCLIC with its default bound](query-paths.en.md#acyclic). It excludes self-loops.

```text
FROM NODE AS a WHERE a.name = 'Kazan'
MATCH (a)<-[e]-(b)
RETURN b.name AS origin, e.name AS service, e.hours AS hours
ORDER BY origin
```

**Result** — `(Moscow, Express, NULL)`, `(Nizhny Novgorod, NULL, 6)`.

## Chains and branches

In a chain, each hop starts at the target of the previous hop. A chain can revisit a node but can traverse each edge at most once. A branch after a comma starts from a previously bound node. Each new branch tracks its own set of used edges.

- **Reusing a name** requires the same GraphID. For example, `(a)-[e]->(a)` matches only self-loops. A node name cannot double as an edge name.
- **Different names** can refer to the same object. To require distinct nodes, add `WHERE a._id <> b._id`. Compare edge IDs across branches in the same way.
- **A comma** requires all branches to match together. Two matching edges in the first branch and three independent matches in the second yield six rows. Use `RETURN DISTINCT` for unique combinations of values.
- **Depth** in a fixed-length pattern is the total number of hops across all branches. [query.match_max_depth](configuration.en.md) sets the limit, up to 64.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-[e]->(m)-[t]->(b {name: 'Kazan'}),
      (a)-[express]->(b)
RETURN m.name AS stop, e.hours AS firstHours,
       t.hours AS lastHours, express.name AS service
```

**Result** — `stop = Nizhny Novgorod`, `firstHours = 4`, `lastHours = 6`, `service = Express`.

## Property maps

```ebnf
map = "{" name ":" value { "," name ":" value } "}"
```

Put a map inside the delimiters after the name and type, as in `(a {name: 'Moscow'})`, `[e {hours: 4}]`, or `[{hours: 4}]`. All pairs must match. Names must be simple and unique within the map. Specify each value as a scalar constant, a constructor with a constant argument, or a parameter. A map cannot reference a property of another variable.

Both type and value must match. An integer and a Decimal are distinct. Neither an explicit NULL nor a missing property satisfies equality in a map, even in `{hours: NULL}`.

```text
FROM NODE AS a
MATCH (a {name: 'Moscow'})-[e {hours: 4}]->(b {name: 'Nizhny Novgorod'})
RETURN a.name AS origin, b.name AS destination, e.hours AS hours
```

**Result** — `origin = Moscow`, `destination = Nizhny Novgorod`, `hours = 4`.

Use [WHERE predicates](query-predicates.en.md) to filter by GraphID, complex names, ranges, or missing fields. The name `_id` is prohibited in a map.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-[e]->(b)
WHERE e.hours IS MISSING OR e.hours >= 6
RETURN e.name AS service, b.name AS destination
```

**Result** — `service = Express`, `destination = Kazan`.

## Node and edge types

`(a:City)`, `[e:Leg]`, and `[:Leg]` test membership in a [declared type](query-types.en.md). Nodes require an `ON NODE` definition and edges require `ON EDGE`. Type names are case-insensitive. The syntax is the same for explicitly assigned types and types defined by a condition. An incorrect name or entity kind causes compilation to fail even on an empty graph.

A node or edge pattern accepts one type. To intersect it with another type, add `WHERE n IS TYPE …`. An anonymous edge such as `[:Leg]` applies the filter without binding a name. Starting with `MATCH (n:City)` is equivalent to `FROM TYPE(City) AS n`.

Run the following two definitions separately for this section.

```text
CREATE TYPE City ON NODE AS n WHERE n.name IS NOT NULL (name string NOT NULL)
```

**Result** — `action = CREATE`, `kind = TYPE`, `name = CITY`.

```text
CREATE TYPE Leg ON EDGE AS e WHERE e.hours IS NOT NULL (hours int NOT NULL)
```

**Result** — `action = CREATE`, `kind = TYPE`, `name = LEG`.

```text
MATCH (a:City {name: 'Moscow'})-[e:Leg]->(b:City)
RETURN b.name AS stop, e.hours AS hours
```

**Result** — `stop = Nizhny Novgorod`, `hours = 4`.

```text
MATCH (n:City)
WHERE n.name = 'Kazan'
RETURN n.name, TYPES(n) AS names
```

**Result** — `n.name = Kazan`, `names = ['CITY']`.

## Optional matches

```ebnf
[ OPTIONAL ] MATCH pattern [ WHERE condition ]
```

If any matches satisfy the stage condition, `OPTIONAL MATCH` returns all qualifying rows. Otherwise it retains one copy of the input row with NULL in every new column. Existing bindings keep their values. If there are no input rows, the optional stage also returns an empty result.

```text
FROM NODE AS a
OPTIONAL MATCH (a)-[e]->(b) WHERE e.hours >= 6
RETURN a.name AS origin, b.name AS destination
ORDER BY origin
```

**Result** — `(Kazan, NULL)`, `(Moscow, NULL)`, `(Nizhny Novgorod, Kazan)`.

To select rows with no matching connections, test for NULL in the next stage. Only names listed in [WITH](query-pipeline.en.md) remain in scope after it.

```text
FROM NODE AS a
OPTIONAL MATCH (a)-[e]->(b) WHERE e.hours >= 6
WITH a, b WHERE b IS NULL
RETURN a.name ORDER BY a.name
```

**Result** — `(Kazan)`, `(Moscow)`.

## Testing for existence

```ebnf
[ NOT ] EXISTS "{" MATCH pattern [ WHERE condition ] "}"
```

In a `WHERE` condition, `EXISTS { MATCH … }` becomes true on the first match. It keeps a single copy of the outer row. `NOT EXISTS` is true when no match passes the filter. Inner variables are local to the block, and outer variables are accessible by name.

A fixed pattern requires a bound node or edge. You can also use [fragment patterns](fragments.en.md). The block has no `RETURN` of its own. Nested `MATCH` is unavailable in `HAVING`. Use [EXISTS with IN FRAGMENT](query-fragment-patterns.en.md) to search within a fragment, or [EXISTS with FROM and RETURN](query-subqueries.en.md) for an arbitrary read query with its own source.

```text
FROM NODE AS a
WHERE EXISTS { MATCH (a)-[e]->(b) WHERE e.hours >= 4 }
RETURN a.name ORDER BY a.name
```

**Result** — `(Moscow)`, `(Nizhny Novgorod)`.

```text
FROM NODE AS a
WHERE NOT EXISTS { MATCH (a)-->(b) }
RETURN a.name
```

**Result** — `Kazan`.

## Counting matches

```ebnf
COUNT "{" MATCH pattern [ WHERE condition ] "}"
```

`COUNT { MATCH … }` returns an integer for the current outer row. Names follow the same rules as in `EXISTS { MATCH … }`. The count includes all matches of a fixed-length pattern or a fragment pattern, including repeated targets reached by different edges. With no matches, the result is 0. Use `AS` to name the computed column.

The [COUNT(*) aggregate](query-aggregation.en.md) counts rows in an entire group. For the number of distinct targets in a group, use `COUNT(DISTINCT b._id)`.

```text
FROM NODE AS a
RETURN a.name AS city,
       COUNT { MATCH (a)-->(b) } AS outgoing,
       COUNT { MATCH (a)-[e]->(b) WHERE e.hours >= 4 } AS legs
ORDER BY city
```

**Result** — `(Kazan, 0, 0)`, `(Moscow, 2, 1)`, `(Nizhny Novgorod, 1, 1)`.

## Pattern errors

| Query excerpt | Cause | Fix |
|---|---|---|
| `MATCH (a)-->(b)` at the start of a query | The first node needs a source | Add `FROM NODE AS a` before the pattern or specify a type with `(a:City)` |
| `FROM NODE AS a MATCH (x)-->(b)` | `x` is unbound | Start the hop from `(a)` |
| `MATCH (a)-[b]->(b)` | One variable denotes both an edge and a node | Give the edge a separate name, such as `e` |
| `MATCH (a)-->{1,3}(b)` | A range requires a traversal mode | Use `WALK` with a lower bound of 0 or a path mode such as `ACYCLIC` |
| `EXISTS { MATCH (a)-->(b) RETURN b }` | Local patterns have no projection | Remove `RETURN b` or use a subquery with `FROM` |

## Reachability

[WALK](query-paths.en.md#walk) returns each reachable node once per starting node, including the starting node itself at zero hops.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH WALK (a)-->{0,2}(b)
RETURN DISTINCT b.name AS city ORDER BY city
```

**Result** — `(Kazan)`, `(Moscow)`, `(Nizhny Novgorod)`.

## All simple paths

[ACYCLIC](query-paths.en.md#acyclic) lists all paths within a given length range that have no repeated nodes. You can restrict hops to a [fragment scope](fragments.en.md#matching-within-a-fragment).

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ACYCLIC (a)-->{1,2}(b)
WHERE b.name = 'Kazan'
RETURN p, LENGTH(p) AS hops ORDER BY hops
```

**Result** — `(path edges = [edge-1:1], 1)`, `(path edges = [edge-2:1, edge-3:1], 2)`.

[Traversal modes, cost, and path elements](query-paths.en.md) · [Writes with MATCH](query-writes.en.md) · [MDB Query reference](query.en.md)
