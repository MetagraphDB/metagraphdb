# Object sources and fields

[MDB Query reference](query.en.md) · [Index](query-index.en.md) · [Sample data](model.en.md#create-a-route-in-one-transaction) · [Русский](read.md)

[FROM and AS](#sources) · [Lookup by ID](#lookup-by-graphid) · [ENTITIES](#entities) · [System fields](#system-fields) · [WHERE](#filters-and-results)

## Sources

```ebnf
FROM source AS variable [ WHERE condition ] … RETURN columns
```

The source determines **how many rows** enter the first stage and **which operations** you can perform on the value in each row. You must supply a name after `AS`, even if the query returns only `COUNT(*)`. All parts of a read query use the same snapshot. The order in which the server scans physical records does not determine the order of the results.

| `source` | Binding type | One row per… |
|---|---|---|
| `NODE`, `EDGE`, `FRAGMENT` | Node, edge or fragment | Object of the selected kind |
| `METAGRAPH` | Mixed-kind entity | Node, edge or fragment in the graph |
| `NODE(id)`, `EDGE(id)`, `FRAGMENT(id)`, `FRAGMENT_BY_ID(id)` | Single known kind | Matching object, at most one row |
| `ENTITIES($ids)` | Mixed-kind entity | Input list position with a matching object |
| [`TYPE(T)`](query-types.en.md#from-type) | Node or edge, as declared | Object of type `T` |
| [`VIEW(v)`](query-catalog.en.md#create-view) | Map of columns | Row in the view |
| [`MEMBERS(f)`](fragments.en.md#direct-membership) | Member (node or edge) | Direct membership |
| [`FRAGMENT_OCCURRENCES(f)`](fragments.en.md#descendants-and-occurrences) | Occurrence | Path to a fragment, including the root itself |
| [`INCOMING_EDGES(f)`, `OUTGOING_EDGES(f)`, `BOUNDARY_EDGES(f)`](query-fragments.en.md#boundaries-and-subgraphs) | Edge | Matching boundary edge |
| [`MEMBER_UNION(a,b)`, `MEMBER_INTERSECTION(a,b)`, `MEMBER_DIFFERENCE(a,b)`, `MEMBER_SYMMETRIC_DIFFERENCE(a,b)`](query-fragments.en.md) | Member | Element of the resulting member set |
| [`COMMON_ANCESTORS(a,b)`](query-fragments.en.md) | Fragment | Common ancestor |

In membership operations, `f`, `a` and `b` are **fragment values**. If you have a GraphID, call `FRAGMENT($id)` first. The source can be an expression of a suitable type. Use [UNWIND](query-pipeline.en.md#unwind) to expand a list of values into rows. The form `FROM [1,2] AS x` is invalid.

### NODE, EDGE and FRAGMENT

```text
FROM NODE AS n RETURN n._id, n.name ORDER BY n._id
```

**Result** — 3 rows.

| _id | name |
|---|---|
| node-1:1 | Moscow |
| node-2:1 | Kazan |
| node-3:1 | Nizhny Novgorod |

```text
FROM EDGE AS e
RETURN e._id, e._from, e._to, e.hours
ORDER BY e._id
```

**Result** — 3 rows.

| _id | _from | _to | hours |
|---|---|---|---:|
| edge-1:1 | node-1:1 | node-2:1 | NULL |
| edge-2:1 | node-1:1 | node-3:1 | 4 |
| edge-3:1 | node-3:1 | node-2:1 | 6 |

The [owner](fragments.en.md#owner-and-fragment) is a member of the fragment only if explicitly included. `SIZE(MEMBERS(f))` counts direct memberships only.

```text
FROM FRAGMENT AS f RETURN f._id, f._owner, SIZE(MEMBERS(f)) AS memberCount
```

**Result** — `_id = fragment-1:1`, `_owner = edge-1:1`, `memberCount = 5`.

### METAGRAPH

`TYPEOF(x)` returns the entity kind. When you project the entire object `x`, the server includes the IDs of direct members in each fragment. The `FROM FRAGMENT` source leaves membership unloaded by default. For large graphs, keep the [response size limit](query-profile.en.md#limits) in mind.

```text
FROM METAGRAPH AS x
RETURN x._id, TYPEOF(x) AS kind, x._properties.name AS label
ORDER BY x._id
```

**Result** — 7 rows.

| _id | kind | label |
|---|---|---|
| node-1:1 | NODE | Moscow |
| node-2:1 | NODE | Kazan |
| node-3:1 | NODE | Nizhny Novgorod |
| edge-1:1 | EDGE | Express |
| edge-2:1 | EDGE | NULL |
| edge-3:1 | EDGE | NULL |
| fragment-1:1 | FRAGMENT | NULL |

```text
FROM METAGRAPH AS x RETURN x
```

**Result** — Column `x` contains 3 nodes, 3 edges and 1 fragment with five members.

## Lookup by GraphID

```ebnf
object = ( NODE | EDGE | FRAGMENT | FRAGMENT_BY_ID ) "(" id ")"
```

A canonical GraphID consists of the lowercase kind name, a hyphen, the object number, a colon and the machine number. Both numbers are unsigned and have no leading zeros. Object numbers range from 1 to 4,294,967,294 and machine numbers from 1 to 254. The kind is part of the identity. `node-1:1` and `edge-1:1` identify different objects. There may be gaps in the numbering.

For `id`, supply a GraphID string literal, a [graphId parameter](query-parameters.en.md#graphid-and-graphids) or a GraphID expression. To convert a string property, use `graph_id(n.ref)`. The `FRAGMENT` and `FRAGMENT_BY_ID` functions are equivalent.

System references hold GraphIDs. To read a property through a reference, first retrieve the object of the appropriate kind. `NODE(e._from).name` is valid. `e._from.name` raises an error.

```text
FROM EDGE('edge-1:1') AS e
RETURN NODE(e._from).name AS origin, NODE(e._to).name AS destination,
       FRAGMENT(e._fragment)._id AS details
```

**Result** — `origin = Moscow`, `destination = Kazan`, `details = fragment-1:1`.

### Empty sources and NULL

If the object does not exist, a lookup in `FROM` produces zero rows. The same lookup in an expression yields `NULL` in the current row. An invalid ID format (`node-01:1`) or a literal of the wrong kind (`NODE('edge-1:1')`) causes a query validation error.

```text
FROM NODE('node-999:1') AS n RETURN n._id
```

**Result** — 0 rows with column `_id`.

```text
FROM NODE('node-1:1') AS n
RETURN n._id, NODE('node-999:1') AS missing
```

**Result** — `_id = node-1:1`, `missing = NULL`.

### Owners of unknown kind

A node **or** an edge can own a fragment. In version 0.12, calling `NODE(f._owner)` dynamically with an edge ID may return `DataLoss`. Check the kind of the reference first. To list all owners regardless of kind, use a mixed-kind source and a membership test.

```text
FROM METAGRAPH AS x
WHERE x._id IN (FROM FRAGMENT AS f RETURN f._owner)
RETURN x._id, TYPEOF(x) AS kind, x._properties.name AS label
```

**Result** — `_id = edge-1:1`, `kind = EDGE`, `label = Express`.

## ENTITIES

```ebnf
FROM ENTITIES($ids) AS x
```

The argument must be a `graphIds` parameter containing node, edge or fragment IDs. Attribute IDs are invalid. A regular `list` or a comma-separated string is also invalid. The `query.read_max_ids` limit counts all input positions, including duplicates and IDs with no match.

`ENTITIES` preserves the order of the input IDs and any duplicates. It skips missing objects. An empty list produces zero rows. Use [RETURN DISTINCT](query-results.en.md#distinct) to remove duplicates.

```json
{"ids":{"graphIds":{"ids":["node-1:1","node-999:1","edge-1:1","node-1:1"]}}}
```

```text
FROM ENTITIES($ids) AS x RETURN x._id, TYPEOF(x) AS kind
```

**Result** — `(node-1:1, NODE)`, `(edge-1:1, EDGE)`, `(node-1:1, NODE)`.

## System fields

| Field | Available on | Result |
|---|---|---|
| `_id` | Node, edge, fragment, member, mixed-kind entity | Object GraphID |
| `_from`, `_to` | Edge, mixed-kind entity | GraphIDs of the source and target nodes |
| `_fragment` | Node, edge, mixed-kind entity | GraphID of the fragment the object **owns**, or `NULL` |
| `_owner` | Fragment, mixed-kind entity | Owner GraphID |
| `_properties` | Node, edge, member, mixed-kind entity | Map of user-defined properties |
| `fragment`, `depth` | Occurrence from `FRAGMENT_OCCURRENCES` | Fragment object and depth, starting at 1 |

For a mixed-kind binding from `METAGRAPH` or `ENTITIES`, a system reference that does not apply to the current kind yields `NULL`. Use `x._properties.name` to access a user-defined property. Direct access via `x.name` is valid for nodes, edges and members. A member from `MEMBERS` can be either a node or an edge. If you need the endpoints of an edge, bind it with `MATCH MEMBER EDGE e IN FRAGMENT f`.

A missing property yields `NULL`. To test whether a key exists, use [IS MISSING and HAS_PROPERTY](query-predicates.en.md#property-existence).

```text
FROM MEMBERS(FRAGMENT('fragment-1:1')) AS m
RETURN m._id, TYPEOF(m) AS kind, m.name, m.hours
ORDER BY m._id
```

**Result** — 5 rows.

| _id | kind | name | hours |
|---|---|---|---:|
| node-1:1 | NODE | Moscow | NULL |
| node-2:1 | NODE | Kazan | NULL |
| node-3:1 | NODE | Nizhny Novgorod | NULL |
| edge-2:1 | EDGE | NULL | 4 |
| edge-3:1 | EDGE | NULL | 6 |

Each path to a fragment yields a separate [occurrence](fragments.en.md#descendants-and-occurrences).

```text
FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID('fragment-1:1')) AS v
RETURN v.fragment._id AS id, v.depth
```

**Result** — `id = fragment-1:1`, `depth = 1`.

### Property names

Names are case-sensitive. `n.id` is an ordinary attribute. The name `_id` always refers to the identifier, even in `n.'_id'`. For other fields, use quotes to select a property explicitly. For example, `n.'_fragment'` selects the user-defined value and `n._fragment` selects the system reference. On a map, the name after the dot always selects a key.

The `_fragment` reference indicates ownership. Use [CONTAINING](fragments.en.md#reverse-lookup) to find all fragments that include an object.

```text
FROM NODE('node-1:1') AS n
RETURN n.name AS cityName, n._properties.name AS viaMap,
       n.'city name' AS custom, n._fragment AS owned
```

**Result** — `cityName = Moscow`, `viaMap = Moscow`, `custom = NULL`, `owned = NULL`.

## Filters and results

[WHERE](query-predicates.en.md#where) can access only names already bound at the point of evaluation. You can filter on an edge after the `MATCH` that binds its name. With [OPTIONAL MATCH](query-pipeline.en.md#match-and-optional-match), the position of the filter affects whether the input row survives.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-[e]->(b)
WHERE e.hours IS NOT NULL
RETURN b.name AS destination, e.hours AS hours
```

**Result** — `destination = Nizhny Novgorod`, `hours = 4`.

## Sorting and pagination

For a stable result order, use a unique value as the final sort key. See [RETURN, DISTINCT, ORDER BY, LIMIT and OFFSET](query-results.en.md) for column selection, sorting by multiple fields and cursor-based pagination.

## Aggregates

To produce one row per group, see [GROUP BY and HAVING](query-aggregation.en.md). To count matches separately for each input row, use [COUNT with a pattern](paths.en.md#counting-matches).
