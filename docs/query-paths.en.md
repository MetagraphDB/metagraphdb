# Traversals, paths, and node degrees

[MDB Query reference](query.en.md) · [Fixed-length MATCH patterns](paths.en.md) · [Fragment scope](fragments.en.md#matching-within-a-fragment) · [Русский](query-paths.md)

## Choosing a traversal mode

| Mode | Output per starting node | Hop count without explicit bounds |
|---|---|---|
| [WALK](#walk) | One row per reachable node, including the starting node at zero hops | `{0,d}` is required |
| [ACYCLIC](#acyclic) | Every path with no repeated nodes | 1 |
| [TRAIL](#trail) | Every path with no repeated edges | 1 |
| [CYCLE](#cycle) | Every simple cycle back to the starting node | 1 to the server limit |
| [SHORTEST](#shortest-and-all-shortest) | One minimum-cost simple path to each target | 1 to the server limit |
| [ALL SHORTEST](#shortest-and-all-shortest) | All minimum-cost simple paths to each target | 1 to the server limit |

[Direction and depth](#direction-and-depth) · [Per-hop filtering](#each-where) · [Choosing a weight](#weighted-search) · [Path functions](#path-functions) · [Node degree](#node-degree) · [Errors and limits](#errors-and-limits)

**Sample data.** Run the [route creation block](model.en.md#create-a-route-in-one-transaction) once in an empty database with `machine_id = 1`. Only the [equal-cost example](#equal-costs) adds data.

## Direction and depth

```ebnf
MATCH WALK start hop "{" "0" "," d "}" target [ step_filter ]
MATCH [ name "=" ] mode start hop [ bounds ] target [ step_filter ] [ weight ]

mode        = ACYCLIC | TRAIL | CYCLE | [ ALL ] SHORTEST [ PATH | PATHS ]
bounds      = "{" m [ "," n ] "}"
step_filter = EACH WHERE condition
weight      = WEIGHT BY [ edge_name "." ] property
```

- The **start** is a previously bound node `(a)`. Bind it with `FROM NODE`, `FROM TYPE`, or a previous stage. The **target** is the node `(b)` at the end of the path. `CYCLE` allows you to repeat `(a)`. Other modes require a new name for the target.
- The **hop** specifies the direction of each step. The square brackets can contain an edge name and filters, as in `[e:Leg {hours: 4}]`. Types and property maps follow the [pattern rules](paths.en.md#property-maps).
- **Bounds** specify the number of edges. Place them after the arrow and before the target name. `{2}` requires exactly two hops, while `{1,3}` allows one, two, or three. Both bounds are inclusive. Use integer literals from 0 to [query.match_max_depth](configuration.en.md) with no leading zeros. The default limit is 64 hops. The upper bound must be at least the lower bound. Parameters and open-ended ranges are unsupported.
- A **path name** introduced by `p =` binds a value of type Path. Omitting the name still gives one row per path, including repeated targets. `WALK` has no path value.
- **Cost** defaults to the number of edges. Only the `SHORTEST` family supports [WEIGHT BY](#weighted-search).

| Hop | Where to go from the current node |
|---|---|
| `-->`, `-[e]->` | To the target of each outgoing edge |
| `<--`, `<-[e]-` | To the source of each incoming edge |
| `--`, `-[e]-` | Along edges in either direction. Each self-loop counts once |

Traversal direction leaves the stored endpoints unchanged. Distinct edges between the same pair of nodes have different GraphIDs and yield separate paths.

## WALK

`MATCH WALK (a)-->{0,d}(b)` uses breadth-first search to find reachable nodes. For each starting node, the traversal marks visited nodes and returns each one at most once. A top-level `MATCH WALK` requires `RETURN DISTINCT` or an aggregate. You cannot name a path with `p = WALK`.

With `{0,0}`, only the starting node remains. To exclude it, add `WHERE b._id <> a._id` after the pattern. `DISTINCT` applies to the entire output row. Return both IDs to keep each distinct start–target pair.

```text
FROM NODE AS a WHERE a.name = 'Kazan'
MATCH WALK (a)<--{0,1}(b)
RETURN DISTINCT b.name AS city ORDER BY city
```

**Result** — `(Kazan)`, `(Moscow)`, `(Nizhny Novgorod)`.

```text
FROM NODE AS a
MATCH WALK (a)-->{0,2}(b)
RETURN a.name AS city, COUNT(*) AS reached
GROUP BY a.name ORDER BY city
```

**Result** — `(Kazan, 1)`, `(Moscow, 3)`, `(Nizhny Novgorod, 2)`.

## ACYCLIC

`MATCH p = ACYCLIC (a)-->{m,n}(b)` uses depth-first search to enumerate all paths in which each node occurs at most once. This check applies separately to each path. The same node can appear in multiple paths.

A zero-edge path consists of the starting node alone. To find neighbors in both directions, use `MATCH ACYCLIC (a)--(b)`. This excludes self-loops.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ACYCLIC (a)-->{0,2}(b)
RETURN b.name AS destination, LENGTH(p) AS hops
ORDER BY hops, destination
```

**Result** — `(Moscow, 0)`, `(Kazan, 1)`, `(Nizhny Novgorod, 1)`, `(Kazan, 2)`.

## TRAIL

`MATCH p = TRAIL (a)--{m,n}(b)` allows repeated nodes. Each edge GraphID can occur only once per path, even when traversing the edge in reverse on the second hop.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = TRAIL (a)--{3}(b)
RETURN b.name AS destination, EDGES(p) AS links
```

**Result** — `(Moscow, [edge-1:1, edge-3:1, edge-2:1])`, `(Moscow, [edge-2:1, edge-3:1, edge-1:1])`.

## CYCLE

`MATCH p = CYCLE (a)--{m,n}(a)` closes the path at the starting node. Each intermediate node and each edge can occur at most once. The search stops extending a branch on its first return to the starting node. A zero-length path never counts as a cycle. A self-loop forms a one-edge cycle.

Traversals in opposite directions count separately. Starting from every node can yield the same cycle with several different starting points.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = CYCLE (a)--{1,3}(a)
RETURN COUNT(*) AS cycles
```

**Result** — `cycles = 2`.

## SHORTEST and ALL SHORTEST

`SHORTEST`, `SHORTEST PATH`, and `SHORTEST PATHS` are equivalent. The prefix `ALL` includes all ties. The search runs separately for each starting node and finds the minimum cost **for each target node** among simple paths of the permitted length. All variants exclude repeated nodes within a path.

When multiple paths tie for minimum cost, `SHORTEST` returns one of them. Use `ALL SHORTEST` to compare the alternatives and specify your own ordering.

For a plain `RETURN COUNT(*)` over outgoing `SHORTEST` paths with no weights or extra filters and a lower bound of 0 or 1, breadth-first traversal suffices. Each reachable target counts once. The starting node counts only when the lower bound is 0. In other cases the search stores shared prefixes and reconstructs the steps on demand.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = SHORTEST PATH (a)-->(b)
RETURN b.name AS destination, LENGTH(p) AS hops
ORDER BY destination
```

**Result** — `(Kazan, 1)`, `(Nizhny Novgorod, 1)`.

Length bounds restrict the candidates before the search selects the minimum. A regular `WHERE` filters the paths already found. If it discards the minimum, the search does not resume.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = SHORTEST (a)-->{2}(b)
WHERE b.name = 'Kazan'
RETURN LENGTH(p) AS hops
```

**Result** — `hops = 2`.

## EACH WHERE

At each step the server checks the edge and the node reached against their types and property maps, then evaluates `EACH WHERE`. The condition must return TRUE for the branch to continue. FALSE or an unknown result rules out the hop.

| Name in `MATCH p = ACYCLIC (a)-[e]->{1,3}(b)` | Inside `EACH WHERE` | In a regular `WHERE` or `RETURN` |
|---|---|---|
| `a` | Starting node of the traversal | Starting node of the traversal |
| `e` | Edge of the current step | Unavailable |
| `b` | Node reached by the current hop, including intermediate nodes | Last node of the resulting path |
| `p` | Unavailable | Resulting path |

A zero-edge path skips all `EACH WHERE` checks. For a typed target at depth zero, the server checks the target's type and property map against the starting node. Use an outer `WHERE` to constrain the final node at any path length.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ACYCLIC (a)-[e]->{1,2}(b)
EACH WHERE e.hours <= 6
WHERE b.name = 'Kazan'
RETURN LENGTH(p) AS hops
```

**Result** — `hops = 2`.

## Weighted search

`WEIGHT BY hours` reads the specified property on each edge traversed. `WEIGHT BY e.hours` requires the edge pattern to bind the name `e`. You can single-quote a property name, as in `WEIGHT BY e.'time in minutes'`. Arbitrary expressions and the system field `_id` are unavailable here. Put the weight clause after `EACH WHERE` and before the final `WHERE`.

| Weight on the edge under consideration | Behavior |
|---|---|
| Integer from 0 to 9223372036854775807 | Added to the path cost |
| Missing or NULL | The search skips this edge |
| Negative number, Decimal, Float64, string, or another type | `InvalidArgument` error |
| Sum exceeds the Int64 range | `InvalidArgument` error |

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = SHORTEST PATH (a)-[e]->{1,2}(b)
EACH WHERE e.hours <= 6
WEIGHT BY e.hours
WHERE b.name = 'Kazan'
RETURN COST(p) AS hours, LENGTH(p) AS hops
```

**Result** — `hours = 10`, `hops = 2`.

### Equal costs

Run the following block only on the test route graph. If your IDs differ, look them up first with `FROM EDGE AS e RETURN e._id, e.name, e.hours`.

```text
WRITE {
  UPDATE EDGE('edge-1:1') SET fare = 100;
  UPDATE EDGE('edge-2:1') SET fare = 40;
  UPDATE EDGE('edge-3:1') SET fare = 60;
}
```

**Result** — `0 rows`. The fares have been saved.

`ALL SHORTEST` returns paths tied for minimum cost even when they have different hop counts. Parallel edges with equal costs produce distinct paths.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ALL SHORTEST PATHS (a)-->{1,2}(b)
WEIGHT BY fare
WHERE b.name = 'Kazan'
RETURN COST(p) AS price, LENGTH(p) AS hops
ORDER BY hops
```

**Result** — `(100, 1)`, `(100, 2)`.

## Path functions

| Expression | Type | Value for a zero-edge path |
|---|---|---|
| `LENGTH(p)` | Int64, number of edges | 0 |
| `COST(p)` | Int64, sum of weights or number of edges in an unweighted search | 0 |
| `NODES(p)` | List of node GraphIDs in traversal order | List containing the starting node's ID |
| `EDGES(p)` | List of edge GraphIDs in traversal order | Empty list |

Each function takes one path. A missing path after `OPTIONAL MATCH` yields NULL. The edge at position i in `EDGES(p)` connects the nodes at positions i and i+1 in `NODES(p)`. When traversed in reverse, the edge points in the opposite direction. In a cycle, the first and last node IDs are identical.

The [gRPC API](grpc.en.md) represents `p` as a `QueryPath` with fields `node_ids` and `edge_ids`. Each step in `directions` is `FORWARD` along the stored edge or `REVERSE` against it. Return the cost in a separate column. The path itself has no `_id` field.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ACYCLIC (a)-->{2}(b)
RETURN p, LENGTH(p) AS hops, COST(p) AS cost,
       NODES(p) AS cities, EDGES(p) AS legs
```

**Result** — `hops = 2`, `cost = 2`, `cities = [node-1:1, node-3:1, node-2:1]`, `legs = [edge-2:1, edge-3:1]`.

[UNWIND](query-pipeline.en.md) produces one row per ID. To preserve route order, use the original `NODES(p)` list.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH p = ACYCLIC (a)-->{2}(b)
WITH NODES(p) AS ids
UNWIND ids AS id
RETURN string(NODE(id).name) AS city ORDER BY city
```

**Result** — `(Kazan)`, `(Moscow)`, `(Nizhny Novgorod)`.

## Combining patterns

A subsequent `MATCH` can start at the target node of the preceding stage. Each stage has its own length and repetition constraints. To enforce node uniqueness across the entire route, use a single `ACYCLIC` pattern.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-[e {hours: 4}]->(m)
MATCH p = SHORTEST (m)-->(b)
WHERE b.name = 'Kazan'
RETURN m.name AS stop, LENGTH(p) AS remaining
```

**Result** — `stop = Nizhny Novgorod`, `remaining = 1`.

`MATCH MEMBER NODE` determines the starting nodes. The subsequent traversal can leave the fragment.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH MEMBER NODE n IN FRAGMENT f
OPTIONAL MATCH p = SHORTEST (n)-->(b) WHERE b.name = 'Kazan'
RETURN n.name AS origin, LENGTH(p) AS hops ORDER BY origin
```

**Result** — `(Kazan, NULL)`, `(Moscow, 1)`, `(Nizhny Novgorod, 1)`.

Within an [IN FRAGMENT](fragments.en.md#matching-within-a-fragment) scope, the starting node, every edge traversed, and every node reached must belong to the allowed set of members. Use `TRANSITIVELY` with an optional `MAX DEPTH` to include nested fragments.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
IN FRAGMENT('fragment-1:1') {
  MATCH p = SHORTEST (a)-->(b)
}
WHERE b.name = 'Kazan'
RETURN LENGTH(p) AS hops
```

**Result** — `hops = 2`.

## Node degree

`IN_DEGREE(n)` counts incoming edges, `OUT_DEGREE(n)` counts outgoing edges, and `DEGREE(n)` returns their sum. Each function takes one node and returns an Int64. Parallel edges count separately. A self-loop adds 1 to each directional degree and 2 to the total degree. The result is 0 for an isolated node and NULL for a missing node.

These functions read all the node's connections in the database snapshot, including those outside the `IN FRAGMENT` scope. To count only matching connections, use [COUNT { MATCH … }](paths.en.md#counting-matches) with the required conditions.

```text
FROM NODE AS n
RETURN n.name AS city, IN_DEGREE(n) AS incoming,
       OUT_DEGREE(n) AS outgoing, DEGREE(n) AS total
ORDER BY city
```

**Result** — `(Kazan, 2, 0, 2)`, `(Moscow, 0, 2, 2)`, `(Nizhny Novgorod, 1, 1, 2)`.

## Errors and limits

| Symptom | What to check |
|---|---|
| Range parse error | `WALK` requires the pair `{0,d}`. Other modes accept `{k}` and `{m,n}`. Check the server limit and the order of the bounds. |
| Unknown edge name | An edge name from a variable-length hop is available in `EACH WHERE` and `WEIGHT BY`. Use `EDGES(p)` in the result. |
| Argument type error | `DEGREE` requires a node. `COST`, `NODES`, and `EDGES` require a path. Traversal functions are available in read queries. |
| Search memory limit reached | For shortest paths, `query.sort_max_bytes` limits the candidate queue and the table of minimum costs. Reduce the depth or restrict the allowed steps. |
| Work budget exhausted | The number of simple paths and ties for minimum cost can grow exponentially. Restrict the starting nodes, range, and hops. `LIMIT` caps the output size. The search can still be expensive. |

When the budget runs out, the server returns `ResourceExhausted` with no partial result. [EXPLAIN](query-profile.en.md) shows `BoundedBFS` for reachability, `BoundedDFS` for enumeration, and `BoundedDijkstra` for minimum-cost search. [PROFILE](query-profile.en.md) runs the read query and shows the actual work done by the operators.

[Fixed-length MATCH patterns](paths.en.md) · [Limits](configuration.en.md) · [MDB Query reference](query.en.md)
