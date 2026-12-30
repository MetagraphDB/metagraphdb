# WRITE — selecting targets, creating objects by key and changing edges

[MDB Query reference](query.en.md) · [WRITE blocks, references, SET and batches](write.en.md) · [Node and edge types](query-types.en.md) · [Catalog](query-catalog.en.md) · [Русский](query-writes.md)

| Task | Operator | How to specify the target |
|---|---|---|
| Change a property or delete all matching objects | [MATCH … UPDATE or DELETE](#updating-each-target-once) | One name from the pattern. The action runs once per distinct GraphID |
| Assign a type to existing objects or remove it | [MATCH … ADD TYPE or REMOVE TYPE](#assigning-and-removing-types-by-selection) | A selected node or edge and an explicit type of the same kind |
| Populate a new fragment | [WITH MEMBERS](#selecting-members-for-a-fragment) | The name in the inner selection's `RETURN` |
| Find an object by key or create it | [MERGE](#creating-objects-by-key) | One property. For an edge, also both endpoints and the direction |
| Transfer a direct membership | [MOVE](#move) | A member and two fragments |
| Copy an object | [COPY](#copy) | The source object and, for a fragment copy, the new owner |
| Change edge endpoints | [REWIRE](#rewire) | An edge and two nodes |

[Conditional forms](#conditional-mutations-and-maps) · [Pre-commit checks](#property-constraints) · [Limits and rollback](write.en.md#limits-and-rollback)

In a new database with `machine_id = 1`, run the [route creation block](model.en.md#create-a-route-in-one-transaction) once. Then run the examples in this chapter in order, each as a separate query. For brevity, results show objects by GraphID. The numbers in your database may differ.

## Updating each target once

```ebnf
MatchMutation = WriteSelection ( "UPDATE" Identifier SetClause
              | "DELETE" Identifier [ "CASCADE" ]
              | "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" Identifier
              | "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" Identifier ) .
WriteSelection = "MATCH" ( NamedNode | FixedPattern
               | ( "NODE" | "EDGE" | "FRAGMENT" ) "AS" Identifier
               | "NODE" "AS" Identifier FixedStep { FixedStep } { "," FixedBranch } )
               [ WhereClause ] .
```

A `MATCH` command in a write block consists of a pattern, an optional condition and an action on **one** bound target. Place it last, before the optional `RETURN`. Each block allows one such command. You can create and modify data before it.

### Sources and name scopes

| Start of selection | Available targets |
|---|---|
| `MATCH (n)` or `MATCH NODE AS n` | All nodes. Parenthesized nodes can specify a type and a property map, as in `(n:Order {paid: TRUE})` |
| `MATCH (a)-[e]->(b)` | Source `a`, edge `e` or target `b`. The arrow specifies direction |
| `MATCH NODE AS a <--(b)` | A connected pair of nodes. Traversal starts at `a` |
| `MATCH EDGE AS e` | All edges, including parallel edges |
| `MATCH FRAGMENT AS f` | Fragments. You can delete them. Fragments have no properties or assignable types |

Graph conditions support [fixed-length patterns](paths.en.md) with names, types, property maps, incoming and outgoing edges, and branches. You cannot put a variable-length path, `OPTIONAL MATCH`, `WITH`, `ORDER BY`, `LIMIT` or `OFFSET` between this selection and the action.

1. The selection reads the state after earlier commands in the block. Names in the pattern and `WHERE` are local. Earlier `LET` bindings and the current `WRITE FOR` row are unavailable there. Query parameters are available.
2. The executor collects distinct target GraphIDs before making changes. If multiple matches point to the same object, the action runs once. A later batch iteration can select the same ID again.
3. The executor processes targets in numeric GraphID order. Of the names in the pattern, only the target name is available in assignments and the outer `RETURN`. It must differ from all names already in use in the block. Earlier block bindings are available in assignments and the result.
4. After all changes in the current iteration, `RETURN` produces one row per selected ID. If nothing matches, the result is empty. Commands executed before `MATCH` still commit if the block succeeds.

### UPDATE by pattern

The target of `UPDATE` must be a node or an edge. `SET` takes the same forms as in a [regular UPDATE](write.en.md#setting-multiple-properties-in-one-command). The `WHERE` condition can refer to all names in the pattern, but `UPDATE b SET source = a.name` is invalid. To transfer values from other bindings, retrieve them in a separate read grouped by target, then pass a [table of changes](write.en.md#batch-writes) to `WRITE FOR`. This takes two transactions.
```text
WRITE {
  MATCH (a)-[e]->(b)
  UPDATE b SET visits = COALESCE(int(b.visits), 0) + 1;
  RETURN b.name, b.visits
}
```

**Result** — `(name = 'Kazan', visits = 1)`, `(name = 'Nizhny Novgorod', visits = 1)`.

```text
WRITE {
  LET origin = NODE('node-1:1');
  MATCH EDGE AS e WHERE e.hours IS NOT NULL
  UPDATE e SET {origin: origin.name, minutes: int(e.hours) * 60};
  RETURN e.hours, e.minutes, e.origin
}
```

**Result** — `(hours = 4, minutes = 240, origin = 'Moscow')`, `(hours = 6, minutes = 360, origin = 'Moscow')`.

### Assigning and removing types by selection

`ADD TYPE` assigns an explicit type and `REMOVE TYPE` removes it. The type must match the target kind, either node or edge. Declare the type in a separate query. If any target lacks a required property after type assignment, the entire block rolls back at commit. `IF NOT EXISTS` skips repeated assignments. Other conditional forms appear [below](#conditional-mutations-and-maps).

```text
CREATE TYPE Leg ON EDGE EXPLICIT (minutes int NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = LEG`.

```text
WRITE {
  MATCH EDGE AS e WHERE e.minutes IS NOT NULL
  ADD IF NOT EXISTS TYPE Leg TO e;
  RETURN e.minutes, TYPES(e) AS assigned
}
```

**Result** — `(minutes = 240, assigned = ['LEG'])`, `(minutes = 360, assigned = ['LEG'])`.

Removing a type preserves the object, its connections and its properties. For a [computed type](query-types.en.md), change the fields that its condition depends on.
```text
WRITE {
  MATCH (a)-[e:Leg]->(b) WHERE e.minutes > 300
  REMOVE TYPE Leg FROM e;
  RETURN e.minutes, TYPES(e) AS remaining
}
```

**Result** — `minutes = 360, remaining = []`.

### DELETE by selection

`DELETE` deletes each selected target. You cannot use `DELETE IF EXISTS` with a name from `MATCH`. If nothing matches, the result is empty. A deleted target yields `NULL` in `RETURN`, while its `_id` retains the previous GraphID.
```text
WRITE {
  CREATE NODE AS place;
  CREATE EDGE FROM place TO place AS temp SET status = 'expired';
  MATCH EDGE AS e WHERE e.status = 'expired'
  DELETE e;
  RETURN e._id AS deletedId, e
}
```

**Result** — `deletedId = edge-4:1, e = NULL`.

A fragment's `_owner` contains the GraphID of a node or edge. The `IN` condition accepts a [subquery](query-subqueries.en.md) that returns a list of owner IDs. `DELETE f CASCADE` deletes the fragment along with its members. Review the [effects on shared members and owner protection](write.en.md#cascading-deletion).
```text
WRITE {
  CREATE NODE AS owner SET marker = 'archive';
  CREATE NODE AS child;
  CREATE FRAGMENT FOR owner AS detail;
  ADD child TO detail;
  MATCH FRAGMENT AS f
  WHERE f._owner IN (FROM NODE AS n WHERE n.marker = 'archive' RETURN n._id)
  DELETE f CASCADE;
  RETURN owner, f, child
}
```

**Result** — `owner = node-5:1, f = NULL, child = NULL`.

## Selecting members for a fragment

```ebnf
MemberSelection = "{" WriteSelection "RETURN" Identifier "}" .
```

`CREATE FRAGMENT … WITH MEMBERS` uses the same selection as a `MATCH` mutation. The selection ends with `RETURN` and a single node or edge name in place of the action. You cannot specify a property, return `_id`, rename the column or give two names. The server removes duplicate GraphIDs. A selection with no matches creates an empty fragment.

Related objects are not included automatically. For a mixture of nodes and edges, use a [list of GraphIDs](write.en.md#list-of-graphids) or several `ADD` commands. Member selections and the final `MATCH` command share a single limit on the number of targets.
```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS {
    MATCH (a)-->(b) WHERE b.name = 'Kazan' RETURN b
  } AS f;
  RETURN f._id AS groupId
}
```

**Result** — `fragment-3:1`.

## Creating objects by key

```ebnf
MergeNode = "MERGE" "NODE" "KEY" AttributeName "=" AttributeValue
            "AS" Identifier [ SetClause ] .
MergeEdge = "MERGE" "EDGE" "FROM" NodeReference "TO" NodeReference
            "KEY" AttributeName "=" AttributeValue "AS" Identifier [ SetClause ] .
```

`MERGE` looks up an object by one property. The property name, value type and value must all match. For example, the string `'1'` and the number `1` are distinct keys. For an edge, both endpoints must also match in the specified direction. Edges in opposite directions are distinct even if their keys are equal.

| Matches | Behavior |
|---|---|
| 0 | Create the object, write the key property, bind the object to the name in `AS`, then run `SET` |
| 1 | Bind the matching object to the name in `AS`, then run `SET` |
| More than 1 | Abort the block with `FailedPrecondition`. No candidate is selected |

### MERGE requirements and cost

- Specify a single key. The compiler rejects a literal `NULL`. If the key expression evaluates to `NULL`, the command fails. Objects with a missing key or a `NULL` value do not match.
- You cannot change the key in the same command's `SET`, even by passing it in a map. `MERGE` has no inline `OF TYPE` clause. Use `ADD IF NOT EXISTS TYPE` after binding the object.
- Creating a `UNIQUE` constraint builds a persistent index for the property. An existing database without the index builds it on the first write. Equality lookups in `MERGE` and eligible `WHERE` conditions use the index and recheck candidates in the query's scope. Without an index the first `MERGE` scans objects of the selected kind inside the transaction. Repeated merges of the same kind on one key may reuse a temporary lookup that includes new inserts from the current write attempt. Changing edge endpoints, updating the key separately, enabling access checks or exhausting `sort_max_bytes` causes a fallback to scanning. Other commands can create duplicate keys. Use [UNIQUE](query-catalog.en.md#property-constraints) to guarantee property uniqueness across objects. Remember that `MERGE EDGE` takes endpoints into account, whereas a constraint on a single property ignores them.
- Whether a retry produces the same result depends on `SET`. Assigning `km = 820` again leaves the value unchanged. An expression that adds one will increment it again.

```text
WRITE {
  MERGE NODE KEY code = 'A' AS a SET name = 'North';
  MERGE NODE KEY code = 'B' AS b SET name = 'South';
  MERGE EDGE FROM a TO b KEY route = 'direct' AS e SET km = 820;
  RETURN a._id AS fromId, b._id AS toId, e._id AS edgeId, e.km
}
```

**Result** — `fromId = node-8:1, toId = node-9:1, edgeId = edge-5:1, km = 820`.

```text
WRITE {
  MERGE NODE KEY code = 'A' AS a;
  MERGE NODE KEY code = 'B' AS b;
  MERGE EDGE FROM b TO a KEY route = 'direct' AS back;
  RETURN back
}
```

**Result** — `edge-6:1 (node-9:1 → node-8:1, route = 'direct')`.

## Fragment membership, copying and rewiring edges

### MOVE

```ebnf
MoveCommand = "MOVE" MetaReference "FROM" FragmentReference "TO" FragmentReference .
```

`MOVE` removes one direct membership and creates another. It moves a reference to a node or edge. The member keeps its GraphID, properties, connections, ownership and memberships in other fragments.

The member and both fragments must exist. If the source fragment lacks the member or the destination already contains it, the query fails. Both parts of the move and all other changes in the block roll back. For conditional behavior, pair `REMOVE IF EXISTS` with `ADD IF NOT EXISTS`, taking into account the differences in their checks.
```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE NODE AS child SET code = 'X';
  CREATE FRAGMENT FOR a AS src;
  CREATE FRAGMENT FOR b AS dst;
  ADD child TO src;
  MOVE child FROM src TO dst;
  RETURN src._id AS sourceId, dst._id AS destinationId, child._id AS memberId
}
```

**Result** — `sourceId = fragment-4:1, destinationId = fragment-5:1, memberId = node-12:1`.

### COPY

```ebnf
CopyCommand = "COPY" ( MetaReference "AS" Identifier [ SetClause ]
                     | FragmentReference "FOR" MetaReference "AS" Identifier ) .
```

The copy gets a new GraphID. On a node or edge copy, `SET` runs **after** copying the properties, so it can read the copied values. The [rules for changing value types](write.en.md#setting-multiple-properties-in-one-command) apply to these values.

| Source object | What gets copied | What stays shared or is omitted |
|---|---|---|
| Node | User-defined properties | The copy has no new edges |
| Edge | Properties and direction between the same two nodes | Endpoint nodes retain their IDs |
| Fragment | Direct memberships for the specified new owner | Members and their nested fragments remain shared |

The new node or edge starts without the original's explicit type assignments, memberships or owned fragment. Computed types depend on the properties of the resulting object. GraphID properties retain their original values, so their references still point to the same objects. If the copy would violate a constraint, for example by duplicating a unique code, correct the value in `SET` before commit.

A node or edge without a fragment of its own can own the copy. Removing a membership from the copy leaves the source fragment unchanged. Deleting a shared object affects both fragments.
```text
WRITE {
  COPY NODE('node-1:1') AS city SET name = 'Moscow copy';
  COPY EDGE('edge-1:1') AS express SET name = 'Alternate';
  COPY FRAGMENT('fragment-1:1') FOR city AS detail;
  REMOVE NODE('node-2:1') FROM detail;
  RETURN city, express, detail
}
```

**Result** — `city = node-13:1, express = edge-7:1, detail = fragment-6:1`.

### REWIRE

```ebnf
RewireCommand = "REWIRE" EdgeReference "FROM" NodeReference "TO" NodeReference .
```

This operation replaces both endpoints of an existing edge. Specify both nodes even when only one changes. The new direction runs from the node in `FROM` to the node in `TO`. The edge keeps its GraphID, properties, type assignments, direct memberships and its own fragment. Edge directions within that fragment stay the same. If any of the three objects is missing, the server returns `NotFound` and rolls back the block.

```text
WRITE {
  LET e = EDGE('edge-1:1');
  REWIRE e FROM NODE('node-2:1') TO NODE('node-1:1');
  RETURN e
}
```

**Result** — `edge-1:1 (node-2:1 → node-1:1)`.

## Conditional mutations and maps

`IF EXISTS` and `IF NOT EXISTS` apply to a specific operation. They do not suppress syntax errors, invalid parameter schemas, incompatible types or violations of catalog rules.

| Form | When the operation can be skipped |
|---|---|
| `CREATE FRAGMENT IF NOT EXISTS FOR a AS f` | `a` already owns a fragment. Its ID is bound to `f` and the initial membership is not applied again |
| `UPDATE IF EXISTS NODE($id) SET x = 1` | The node is missing |
| `REMOVE IF EXISTS n.x` | A previously bound object has been deleted. A missing key on an existing object is allowed even without the clause |
| `ADD IF NOT EXISTS n TO f` | The direct membership already exists |
| `REMOVE IF EXISTS n FROM f` | The membership, object or fragment is missing |
| `ADD IF NOT EXISTS TYPE T TO n` | The existing object already has the explicit type |
| `REMOVE IF EXISTS TYPE T FROM n` | The explicit type is unassigned or the object is missing |
| `DELETE IF EXISTS NODE($id)` | The target is missing. Plain deletion by ID also allows retries |

`SET` with a map updates only the listed fields. See the [mapValue parameter](write.en.md#maps-and-parameters) for details.
```text
WRITE {
  LET a = NODE('node-2:1');
  CREATE FRAGMENT IF NOT EXISTS FOR a AS f;
  ADD IF NOT EXISTS NODE('node-1:1') TO f;
  UPDATE IF EXISTS a SET {active: TRUE, rank: 1};
  RETURN f._id, a.active, a.rank
}
```

**Result** — `_id = fragment-7:1, active = TRUE, rank = 1`.

## Property constraints

The server checks the final state of all changes before commit. If one change violates a rule, none of them commit. The [catalog](query-catalog.en.md#property-constraints) covers definitions and examples of `CREATE CONSTRAINT`, `NOT NULL`, `TYPE`, `UNIQUE`, `CHECK`, `SHOW CONSTRAINTS` and `DROP CONSTRAINT`.

## Named node and edge types

The [type reference](query-types.en.md) explains how `CREATE TYPE`, `OF TYPE`, `IS TYPE`, `TYPES` and `FROM TYPE` interact with assignments. To migrate from an existing property condition to explicit assignment, see [assigning a type by selection](query-types.en.md#assigning-a-type-to-existing-orders).

[WRITE blocks and batch writes](write.en.md) · [Transactions](transactions.en.md) · [MDB Query reference](query.en.md)
