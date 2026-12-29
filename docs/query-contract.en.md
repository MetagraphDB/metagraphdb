# MDB Query contract

[Русский](query-contract.md)

## Requirements

### Requirement: Validated compilation for the initial feature set

The new Query call SHALL accept text in the supported subset of the EBNF grammar and typed parameters, including GraphIDs. The planner MUST validate expressions, bindings, output column names and parameters before accessing data. The planner MUST produce a typed plan independent of gRPC. EXPLAIN SHALL return both logical and physical plans without opening a snapshot.

#### Scenario: Three queries in the initial feature set
- **WHEN** a request uses the initial contract’s fragment lookup, direct member enumeration or S5 count query with a fragment GraphID parameter
- **THEN** the planner returns a validated plan with named output columns and the appropriate lookup, enumeration, aggregation or projection operators

#### Scenario: Query text or parameter error
- **WHEN** the query contains a syntax error, an unknown construct, a missing parameter, an ID of the wrong kind or an ID with excess high bits
- **THEN** Query returns InvalidArgument with a reason and includes a position for errors in the query text
- **AND** the engine opens no snapshot

#### Scenario: Explaining a plan
- **WHEN** a valid query starts with EXPLAIN
- **THEN** the response contains both plans and no result rows
- **AND** the planner skips fragment lookup and opens no snapshot

### Requirement: Looking up a fragment and its members

Query SHALL look up a fragment by the supplied ID, return its ID and enumerate its direct member nodes and edges. The engine MUST distinguish a missing fragment requested by explicit ID from a missing required record referenced by a membership or ownership assignment.

#### Scenario: Existing fragment
- **WHEN** the supplied fragment ID identifies a fragment containing a node and an edge
- **THEN** the point lookup returns one row with the fragment ID and the membership query returns the IDs of both members

#### Scenario: Unknown fragment
- **WHEN** the supplied fragment GraphID is valid but absent from the database
- **THEN** lookup and enumeration both return empty results
- **AND** the S5 query returns one row with NULL for both aggregates

#### Scenario: Broken required reference
- **WHEN** a membership or ownership assignment references a missing required record or contains a corrupt identifier
- **THEN** execution fails with a data error and returns no partial results

### Requirement: S5 semantics and multiplicity

Query SHALL sum direct member counts over all fragment occurrences and return that sum and the maximum depth. The starting fragment is at depth 1. Traversal follows fragments owned by nodes and edges. When a fragment recurs on the active chain, traversal MUST stop that branch before the repeated occurrence.

#### Scenario: Shared nested fragment
- **WHEN** two chains reach the same nested fragment
- **THEN** its members count on every visit
- **AND** if that shared fragment contains one member, each visit adds one to the sum

#### Scenario: Empty leaf fragment
- **WHEN** the deepest fragment reached is empty
- **THEN** it contributes zero members and counts toward the maximum depth

#### Scenario: Fragment owned by an edge
- **WHEN** an edge that is a direct member owns a nested fragment
- **THEN** that fragment counts at the next depth

#### Scenario: Nesting cycle
- **WHEN** traversal encounters a fragment for the second time on the active chain
- **THEN** Query excludes the repeated occurrence from the sum and depth of that branch and continues along other branches
- **AND** direct members still count even if following one of them would close the cycle

### Requirement: A single consistent read boundary

The engine MUST pin one published Pebble snapshot for the entire read plan. Concurrent readers may share the same snapshot. Subqueries and operators SHALL use repositories bound to that snapshot. A read SHALL reflect every local write acknowledged before it started, or a later state. If a fatal sync error causes Pebble to terminate the process, the service SHALL remain unavailable until it reopens the database and recovers the log. The client receives a transport error. The call has no successful result.

#### Scenario: Concurrent write
- **WHEN** a write commits between two reads in one plan
- **THEN** both reads use the original snapshot and the next query sees the committed changes

#### Scenario: Synchronization in progress
- **WHEN** a query requests a snapshot while a write awaits sync confirmation
- **THEN** an ordinary read uses the last published generation without waiting for WAL sync
- **AND** a minimum-position read still waits for publication of the required position subject to its deadline and cancellation

#### Scenario: Interrupted execution
- **WHEN** the deadline expires, the request is canceled or the traversal budget runs out
- **THEN** the engine closes its iterators, releases its snapshot reference and the RPC returns the corresponding error without partial rows

### Requirement: Public gRPC contract

The MetagraphDB service SHALL register `Metadata` and `Query`. `Metadata` SHALL return the API version, language version and limits without reading data. All public operations on individual entities SHALL use `Query`. `Query` SHALL return column names and typed rows or, for EXPLAIN, the plans. The service MUST distinguish syntax errors, context errors, budget exhaustion and data access errors.

#### Scenario: Legacy entity call
- **WHEN** a client calls a removed entity method
- **THEN** gRPC returns `Unimplemented`

#### Scenario: Language metadata and snapshot
- **WHEN** a client retrieves metadata and executes `Query` after a successful `WRITE`
- **THEN** the metadata includes version and limit information and `Query` sees the committed write

### Requirement: Batch reads and system fields

`FROM ENTITIES($ids) AS x` SHALL accept a list of canonical GraphIDs for nodes, edges and fragments. The list is limited to 4096 entries. Nodes and edges SHALL expose `._fragment` and `._properties`, edges also expose `._from` and `._to`, and fragments expose `._owner`. These fields hold GraphIDs except for `._properties`, which returns a map of typed values including explicitly stored NULL values.

#### Scenario: Order and types in batch reads
- **WHEN** a list contains existing entities of different kinds, a missing GraphID and a duplicate
- **THEN** the query uses one snapshot, skips the missing entity and preserves the order and multiplicity of the remaining entries
- **AND** an inapplicable system field in a mixed list yields NULL and an entity with no properties returns an empty map

### Requirement: Textual GraphID

Query SHALL accept a canonical GraphID in `kind-number:machine` form as a string literal in a GraphID position and as a typed parameter. A new client MAY request GraphID strings in the response. Legacy numeric parameters and values SHALL remain compatible.

#### Scenario: Textual node and fragment GraphIDs
- **WHEN** a query uses a valid GraphID of the required kind in `NODE` or `FRAGMENT_BY_ID`
- **THEN** Query binds it to the same internal GraphID as its numeric representation

#### Scenario: Conflicting or invalid graph identifier
- **WHEN** both parameter maps contain the same name or a supplied GraphID has an invalid form or kind
- **THEN** Query returns InvalidArgument before opening a snapshot

#### Scenario: Text response format
- **WHEN** the client requests TEXT format
- **THEN** Query returns GraphID values in the corresponding string field
- **AND** if the client omits the format, Query returns the legacy numeric field

### Requirement: Outgoing MATCH and bounded reachability

Query SHALL support a single outgoing hop from a bound node and the form `MATCH WALK (a)-->{0,d}(b) RETURN DISTINCT b` (also `RETURN DISTINCT b._id`) with an integer bound from zero through 64. All operators MUST share one Pebble snapshot and one budget.

#### Scenario: Single hop
- **WHEN** a bound node has two parallel outgoing edges and an incoming edge from another node
- **THEN** an ordinary projection emits one row per outgoing edge and DISTINCT on the target node or its ID eliminates duplicates by GraphID

#### Scenario: Bounded reachability
- **WHEN** the start node exists and the bound is valid
- **THEN** Query returns the start node and each node reachable along outgoing edges once, even in graphs with self-loops and cycles

#### Scenario: Missing node and corrupt reference
- **WHEN** a parameterized point lookup or traversal of a stored edge checks whether a node exists
- **THEN** a missing start node yields an empty result, while a missing required traversal record causes a data error without partial rows

#### Scenario: Explaining the access path
- **WHEN** a valid query begins with EXPLAIN
- **THEN** the plan shows outgoing expansion or BFS and opens no snapshot

### Requirement: Enumerating bounded ACYCLIC paths

Query SHALL enumerate outgoing paths with `MATCH [p =] ACYCLIC (a)-->{lo,hi}(b)` from a node `a` bound by `FROM NODE`. Supported lengths range from 0 to 64. `{k}` specifies an exact length. The default length without a quantifier is one. The search MUST use one Pebble snapshot and the shared Query budget.

#### Scenario: Several routes to a common node
- **WHEN** several branches or parallel edges lead to the same node
- **THEN** Query returns each matching sequence even when the endpoints coincide
- **AND** the path value contains ordered lists of textual node and edge GraphIDs

#### Scenario: Active branch
- **WHEN** the next edge leads to a node already on the current path
- **THEN** traversal prunes that extension
- **AND** other branches can visit that node on their own paths

#### Scenario: Zero length
- **WHEN** the lower bound is zero and the start node exists
- **THEN** the results include a path with the start node and an empty edge list

#### Scenario: Explaining the plan
- **WHEN** the client requests EXPLAIN
- **THEN** the physical plan shows a depth-first search with both bounds and opens no snapshot

#### Scenario: Oversized result
- **WHEN** the traversal or response budget is exceeded
- **THEN** Query returns ResourceExhausted without partial rows

### Requirement: MATCH scoped to a single fragment

Query SHALL support `FROM NODE(…) AS a IN FRAGMENT <expression of type Fragment> { MATCH … } RETURN …`. The scope expression and pattern SHALL use the same Pebble snapshot. MATCH MUST check that the start node, each edge and each node reached are direct members of the fragment.

#### Scenario: Path entirely within scope
- **WHEN** the start node, all edges and all destination nodes on the path are direct members of the selected fragment
- **THEN** Query returns a match using the usual semantics of the selected MATCH mode

#### Scenario: Path leaving the scope
- **WHEN** an edge or its destination node is not a direct member of the selected fragment
- **THEN** Query skips the hop and stops exploring that branch
- **AND** membership in other fragments, including nested fragments, does not affect the scope of the selected fragment

#### Scenario: Empty result set
- **WHEN** the fragment does not exist or the start node is not a member
- **THEN** Query returns zero rows, even for a zero-length path query

#### Scenario: Corrupt membership block
- **WHEN** a membership block needed for the check is malformed
- **THEN** Query returns DataLoss without partial rows

#### Scenario: Explaining a scoped traversal
- **WHEN** the client requests EXPLAIN
- **THEN** Query shows the scope and selected traversal without opening a snapshot

### Requirement: Scalar attributes in MDB Query 0.3

Query SHALL support the string, int (int64), bool, float64 (float), decimal, date, datetime, duration, graph_id and bytes constructors in writes, projections and filters. The [attribute type guide](attribute-types.en.md) describes the formats. Storage, batch reads, comparisons and sorting MUST preserve each value’s type and precision.

#### Scenario: Decimal and temporal values
- **WHEN** two decimal, datetime or duration values of the same type are compared
- **THEN** the comparison uses the exact decimal value, the UTC instant or the number of nanoseconds, respectively
- **AND** bool values sort from false to true, bytes lexicographically, date values in calendar order and float64 values numerically

#### Scenario: Explicit NULL
- **WHEN** a write assigns NULL to an attribute
- **THEN** the key remains in the property map until REMOVE and the next non-null assignment sets its type
- **AND** IS NULL matches both missing keys and explicit NULL values

#### Scenario: Input conversion
- **WHEN** conversion fails inside nullable
- **THEN** the result is NULL
- **AND** a conversion error outside nullable returns InvalidArgument and rolls back the entire WRITE

### Requirement: Property lookups and WHERE clauses

`FROM NODE AS n` and `FROM EDGE AS e` SHALL each enumerate entities of one kind in a Pebble snapshot. `WHERE` SHALL filter rows using the source alias before `MATCH` and all available bindings after `MATCH`. `EXPLAIN` SHALL show the source and predicates without accessing data.

#### Scenario: Selecting start nodes and filtering hops
- **WHEN** `FROM NODE AS n WHERE n.role = $role MATCH (n)-[e]->(m) WHERE e.weight > 0 RETURN m._id` searches from multiple nodes
- **THEN** the first filter selects start nodes and the second checks matches after the hop
- **AND** the scan, both filters and the traversal share a single snapshot and budget

#### Scenario: Comparisons and logical operators
- **WHEN** a condition contains `=`, `<>`, `!=`, `<`, `<=`, `>`, `>=`, `IS NULL` or `IS NOT NULL`
- **THEN** String values are compared lexicographically, Int64 values numerically and GraphIDs by packed numeric value (kind, object number, machine number)
- **AND** a canonical text literal compared with a GraphID is treated as a GraphID
- **AND** the order of precedence, from highest to lowest, is parentheses, `NOT`, `AND`, `OR`

#### Scenario: Unknown value
- **WHEN** a comparison involves NULL, a missing property or properties of incompatible types
- **THEN** the result is unknown, `NOT` preserves the unknown result and `AND` and `OR` use three-valued logic
- **AND** the filter retains only rows for which the result is true

#### Scenario: Point lookup by source ID
- **WHEN** a pre-MATCH filter requires `n._id` to equal a GraphID parameter or literal of the same kind, either directly or within an AND
- **THEN** `FROM NODE AS n` or `FROM EDGE AS n` performs a single point lookup on the source
- **AND** the remaining conditions are applied to the entity found and the physical EXPLAIN plan shows SeekNode or SeekEdge

### Requirement: Checking for a match

`EXISTS { MATCH … [WHERE …] }` SHALL evaluate a correlated fixed-length graph pattern or fragment pattern on the outer query’s snapshot. `NOT EXISTS` SHALL negate the result. Names introduced in the subquery SHALL be visible only within that subquery.

#### Scenario: Matching row
- **WHEN** a fixed-length pattern starts at a bound node or a fragment pattern uses an available object or fragment
- **THEN** the subquery uses the outer bindings and stops at the first match that passes the inner filter
- **AND** an inner graph pattern in a scoped `MATCH` condition uses the same fragment

#### Scenario: Subquery error
- **WHEN** the existence check encounters a data error, exhausts the budget or exceeds the deadline
- **THEN** the outer query fails with the same error and returns no partial rows

### Requirement: Sorting and pagination

`ORDER BY` SHALL sort results by one or more scalar expressions or output column names, optionally followed by `ASC` (the default) or `DESC`. NULL sorts last in either direction. For a property with mixed types, Int64 precedes String in ascending order. The contract leaves row order unspecified without `ORDER BY`.

`OFFSET n` and `LIMIT n` SHALL accept a nonnegative Int64 literal or parameter. After filtering, DISTINCT or aggregation, and sorting, `OFFSET` skips the specified number of rows and `LIMIT` caps the number of rows returned. Sorting and reading share one snapshot per Query call.

#### Scenario: Reaching the limit
- **WHEN** a query without sorting or aggregation reaches `LIMIT`
- **THEN** the non-aggregating query stops reading after emitting the specified number of rows
- **AND** `LIMIT 0` returns column names and an empty row set

#### Scenario: Next page by GraphID
- **WHEN** the client requests `FROM NODE AS n WHERE n._id > $after RETURN n._id ORDER BY n._id LIMIT $pageSize`
- **THEN** Query returns up to `$pageSize` subsequent IDs in numeric order
- **AND** with `system.pebble_entity_id_keys` enabled, an ascending NODE or EDGE plan with a scalar projection uses primary key order and seeks to the local GraphID boundary
- **AND** a supported single-attribute lookup that returns IDs reads the attribute registry, applies the boundary to the owner ID and sorts matching rows for the page
- **AND** for other plans, a sort with LIMIT retains only the candidates needed for OFFSET and LIMIT, subject to `query.sort_max_bytes`

### Requirement: Compound directed MATCH

Query SHALL support fixed outgoing and incoming hops `-->`, `-[e]->`, `<--` and `<-[e]-`. Each chain MUST start at a bound node. At the start of a query, `MATCH (n:T)` binds the first node by type T. Reusing a name SHALL require equal GraphIDs. Each edge MUST occur at most once per chain. `RETURN` SHALL support the GraphIDs of bound nodes and edges. Execution SHALL use one Pebble snapshot and the shared Query budget.

#### Scenario: Short self-loop pattern
- **WHEN** `MATCH (a)-->(a)` runs on a node with two parallel self-loops and an edge to another node
- **THEN** the query returns two rows, one per self-loop

#### Scenario: Mixed fixed-length pattern
- **WHEN** in `MATCH (a)<--(b)-[e]->(c)`, `b` has an edge to `a` and a separate edge to `c`
- **THEN** the query traverses the incoming index from `a` and the outgoing index from `b`, returning only combinations with distinct edges in the chain

#### Scenario: Directed triangle with parallel edges
- **WHEN** two chains close on the same bound node and each of the three sides has two parallel edges
- **THEN** the query returns eight rows with the edge IDs for each matching combination

#### Scenario: Filtering by attribute and node inequality
- **WHEN** the target node pattern includes the string condition `{role: 'intermediary'}` and `WHERE` combines `a._id <> b._id` checks using `AND`
- **THEN** only matches with the specified string value and distinct GraphIDs for each specified pair of nodes remain
- **AND** a missing attribute or a value of another type fails the string condition

#### Scenario: Pattern scoped to a fragment
- **WHEN** a chain uses an edge or node outside the `IN FRAGMENT` scope
- **THEN** the entire combination is discarded

#### Scenario: Corrupt required attribute reference
- **WHEN** a property check encounters a missing record or an invalid link in the node’s attribute list
- **THEN** Query returns DataLoss without partial rows

#### Scenario: Explaining a compound pattern
- **WHEN** a valid compound query starts with EXPLAIN
- **THEN** the explanation shows the join on bindings and the specified checks without opening a snapshot

### Requirement: Typed write commands

Query SHALL compile `WRITE { … }` into a typed plan. The plan MUST support `LET`, creation of nodes, edges and assigned fragments, changes to attributes and direct memberships, and entity deletion. Aliases MUST refer to previously declared entities. `EXPLAIN` SHALL return the plan without accessing the database.

#### Scenario: Creating a subgraph
- **WHEN** a block creates nodes, an edge and a fragment, adds members and writes an attribute
- **THEN** the steps use previously bound GraphIDs and `RETURN` returns those IDs from the shared batch

#### Scenario: Creating a fragment with a member list
- **WHEN** a client uses `CREATE FRAGMENT FOR NODE($owner) WITH MEMBERS $ids AS f` with a list of node and edge GraphIDs
- **THEN** fragment creation, assignment and all memberships are committed in one batch
- **AND** a missing member or duplicate membership rolls back the entire query
- **AND** creation and each membership count toward the overall limit on mutating steps

#### Scenario: Assignment lists in MDB Query 0.4
- **WHEN** `SET` follows `CREATE NODE … AS n` or `CREATE EDGE … AS e`, or the query runs `UPDATE … SET`
- **THEN** the compiler accepts one or more comma-separated assignments and allows only the target alias as a prefix
- **AND** each assignment counts separately toward the operation limit, including in `WRITE FOR`
- **AND** right-hand expressions can access the newly created entity and the results of previous assignments in left-to-right order
- **AND** an evaluation or write error rolls back the entire block

#### Scenario: Invalid assignments
- **WHEN** a list repeats a name, uses a different alias, modifies `_id` or applies `SET` to a fragment
- **THEN** the compiler returns InvalidArgument before writing begins

#### Scenario: Updating an attribute
- **WHEN** `UPDATE EDGE($id) SET weight = $weight` writes a scalar value
- **THEN** a missing attribute is created and an existing attribute is updated, preserving the type, GraphID and edge endpoints

#### Scenario: Graph rule conflict
- **WHEN** a non-null attribute receives a non-null value of a different type, or an unconditional operation repeats a fragment assignment or membership or removes a missing membership
- **THEN** Query returns FailedPrecondition and preserves the original state

#### Scenario: Deleting by GraphID
- **WHEN** a node, edge or fragment is deleted
- **THEN** the core applies the current rules for deleting references and memberships
- **AND** `CASCADE` also deletes the contents of the assigned fragment and repeated deletion of an entity by GraphID is allowed

#### Scenario: Protecting the fragment owner
- **WHEN** cascading deletion of a fragment reaches the entity to which the fragment is assigned
- **THEN** Query returns FailedPrecondition and leaves the graph unchanged

### Requirement: Writes by selection and by key

A `MATCH` command inside `WRITE` SHALL collect distinct targets and apply one `UPDATE` with an assignment list or one `DELETE` to each. This is the last mutating command in the block. All reads and changes MUST use the same batch. A retry after a conflict MUST recompute the selection.

#### Scenario: Shared neighbor
- **WHEN** multiple edges lead to the same target in `MATCH (a)-->(b) UPDATE b SET score=int(b.score)+1`
- **THEN** the score increases by one and `RETURN b` contains one row for that target
- **AND** write limits apply to the number of distinct targets and the number of changes

#### Scenario: Assignment map
- **WHEN** `SET` receives a nonempty map or a typed `mapValue` parameter
- **THEN** each field is treated as a separate assignment and all other properties are preserved

#### Scenario: Lookup by key
- **WHEN** the query runs `MERGE NODE KEY code='A' AS n` or an equivalent edge operation with specified endpoints
- **THEN** zero matches create an object, one match binds the existing object and multiple matches cause FailedPrecondition
- **AND** concurrent MERGE operations on the same key cannot create two objects

#### Scenario: Relationship operations
- **WHEN** a fragment is created using `WITH MEMBERS { MATCH ... RETURN ... }` or copied using `COPY f FOR owner AS g`
- **THEN** the new fragment receives distinct direct members with their original GraphIDs
- **AND** `COPY` on a node or edge creates a separate object with copies of its properties, `MOVE` changes membership atomically and `REWIRE` preserves the GraphID and both directions of adjacency lookup

#### Scenario: Conditional operations
- **WHEN** `CREATE FRAGMENT IF NOT EXISTS` finds an existing assignment or `ADD IF NOT EXISTS` finds an existing membership
- **THEN** the existing relationship is preserved
- **AND** `UPDATE IF EXISTS`, `DELETE IF EXISTS` and `REMOVE IF EXISTS` allow a missing target

### Requirement: Property constraints

`CREATE CONSTRAINT` SHALL check all existing records of the selected kind before installing the rule. During `WRITE`, the rules MUST be applied to the final state before commit. Conditions are limited to local node or edge data and can select a subset of objects using `WHERE`.

#### Scenario: Constraint violation
- **WHEN** the new state violates `NOT NULL`, `TYPE` or `UNIQUE`, or a `CHECK` evaluates to FALSE
- **THEN** the query returns FailedPrecondition and rolls back all changes
- **AND** `TYPE` and `UNIQUE` skip NULL values and `CHECK` accepts an unknown result

#### Scenario: Concurrent writes
- **WHEN** two queries create identical property values within the same uniqueness scope
- **THEN** at most one query commits and the comparison takes the value type into account

#### Scenario: Named node or edge schema
- **WHEN** a type is defined using `CREATE TYPE sale ON NODE AS n WHERE n.kind='order' (price decimal NOT NULL, due date)`
- **THEN** nodes with this kind value require a decimal price and allow an optional due date
- **AND** other properties are allowed and all requirements of all matching definitions apply
- **AND** `DROP TYPE sale` removes the corresponding constraints and preserves the data

### Requirement: Explicit and computed types in MDB Query 0.12

Query SHALL support named node and edge types with explicit assignment (`EXPLICIT`) or computed membership (`AS` with an optional `WHERE`). Type names are case-insensitive. `Order` is valid in a type name position. Field validation, the `FROM TYPE` source, the `IS TYPE` and `IS NOT TYPE` predicates, the `TYPES` expression and patterns MUST use the same membership rules. All these operations use the current query’s snapshot and budget.

#### Scenario: Explicit type and schemaless data
- **WHEN** `CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL)` runs on an existing database
- **THEN** no existing node acquires the type, even if its properties satisfy the definition
- **AND** `WRITE { CREATE NODE OF TYPE Order AS n SET price = decimal(120); }` assigns the type without adding system properties
- **AND** the assignment persists after the database is reopened

#### Scenario: Combining types
- **WHEN** the node type `CREATE TYPE HighValue ON NODE AS n WHERE n.price >= decimal(100) (price decimal NOT NULL)` is also declared
- **THEN** for an order priced at 120, `TYPES(n)` returns `['HIGHVALUE', 'ORDER']`
- **AND** lowering the price to 90 leaves only `ORDER` and raising it to 100 makes both definitions apply again
- **AND** a definition with `AS n` and no filter covers all objects of the corresponding kind, preserving 0.11 semantics

#### Scenario: Assignment, removal and rollback
- **WHEN** `ADD TYPE Order TO n` or `REMOVE TYPE Order FROM n` runs inside `WRITE`
- **THEN** the command changes only the explicit type assignment and subsequent commands see the change
- **AND** a duplicate assignment or removal of a missing assignment is rejected unless `ADD IF NOT EXISTS` or `REMOVE IF EXISTS`, respectively, is specified
- **AND** `COPY` on a node or edge does not copy explicit assignments
- **AND** if the final state violates the requirements of any applicable type, the entire block is rolled back, including property changes and type assignments

#### Scenario: Assignment by selection
- **WHEN** `WRITE { MATCH (n:OrderType) ADD IF NOT EXISTS TYPE Order TO n; }` assigns an explicit type to existing orders selected by a computed type
- **THEN** the write processes each selected GraphID once and respects the limits on targets and write steps
- **AND** `REMOVE IF EXISTS TYPE Order FROM n` in the same position removes the explicit assignment from the selected nodes
- **AND** exceeding a limit or violating a type requirement rolls back the entire block

#### Scenario: Type list at creation
- **WHEN** a write block runs `CREATE NODE OF TYPE Order, HighValue AS n SET price = decimal(120);`
- **THEN** the explicit type is assigned and the computed type condition is checked after the command’s assignments
- **AND** failure to satisfy the condition rolls back the block. The server does not infer field values from the type definition
- **AND** duplicate names in the list, object kind mismatches, unknown names and manual assignment or removal of computed types are rejected

#### Scenario: Lookup and missing values
- **WHEN** the `Order` type is declared for nodes
- **THEN** `FROM TYPE(Order) AS n RETURN n`, `FROM NODE AS n WHERE n IS TYPE Order RETURN n` and `MATCH (n:Order) RETURN n` return the same nodes
- **AND** `n IS NOT TYPE Order` selects the remaining nodes
- **AND** `TYPES(n)` returns uppercase names in alphabetical order, an empty list for an object with no types and NULL for NULL
- **AND** both predicates evaluate to unknown when the object is NULL

#### Scenario: Types in patterns
- **WHEN** `CREATE TYPE Delivery ON EDGE EXPLICIT (days int NOT NULL)` declares a type and `CREATE EDGE OF TYPE Delivery FROM a TO b AS e SET days = 2;` creates an edge
- **THEN** `MATCH (a:Order)-[e:Delivery]->(b) RETURN e` requires both the start node and the edge to belong to their specified types
- **AND** if a property map is specified, the object must pass both checks
- **AND** path traversal checks the edge type and the destination node type at every step. For a zero-length path, the target node type is checked on the start node

#### Scenario: Compatibility with 0.11 functions
- **WHEN** an older catalog contains a user-defined function named `TYPES`
- **THEN** that function takes precedence until it is dropped
- **AND** creating a new function with that name in 0.12 is rejected

#### Scenario: Dropping and recreating a type
- **WHEN** an existing view references `Order` by name
- **THEN** `DROP TYPE Order` is rejected until the dependent view is dropped
- **AND** dropping the definition preserves nodes and their properties. Declaring an explicit type with the same name again does not restore previous assignments

### Requirement: Typed row batch

`WRITE FOR <name> IN $rows { … }` SHALL use a column schema, typed scalar values and NULL. All rows MUST pass type checks before writing begins. Aliases SHALL be local to each iteration. Projections MUST preserve input row order. Each query allows up to 4,096 rows and 65,536 mutating steps.

#### Scenario: Batch rows
- **WHEN** a valid list contains multiple rows
- **THEN** one plan runs sequentially for each row using that row’s values

#### Scenario: Empty batch
- **WHEN** the batch has a valid schema and no rows
- **THEN** Query returns column names if RETURN is present and opens no write batch

#### Scenario: Invalid input
- **WHEN** a required column is missing or a value is incompatible with the schema or with the GraphID kind expected by the query
- **THEN** Query returns InvalidArgument before opening a write batch

### Requirement: Atomic DML commit

The entire DML query MUST use one indexed Pebble batch, including writes of the upper bounds of newly reserved GraphID ranges. Response construction and validation MUST finish before commit. A successful response SHALL be returned after synchronous commit.

#### Scenario: Error in a later row
- **WHEN** a later row references a missing required entity or violates a graph rule
- **THEN** entity and index changes from earlier rows are rolled back and gaps in GraphIDs are allowed

#### Scenario: Cancellation or limit exceeded
- **WHEN** the context expires before commit begins, including while waiting for a lock or another transaction’s commit
- **THEN** the query fails and leaves the data unchanged
- **AND** exceeding the request size, result size or work budget returns ResourceExhausted without partial rows

#### Scenario: Isolation and durability
- **WHEN** a reader opens a snapshot during a write
- **THEN** the reader sees a consistent graph state
- **AND** a successfully acknowledged state remains readable after restart

### Requirement: Concurrent transactions

Independent write queries SHALL run concurrently. Committed transactions MUST produce a result equivalent to serial execution. Successfully issued GraphIDs MUST remain unique after restart, even if transactions commit in reverse order. Cancellation, retries and restarts MAY leave gaps in GraphIDs.

#### Scenario: GraphID reservation
- **WHEN** a transaction is the first to commit changes beyond the persisted range
- **THEN** the new upper bound is committed together with the changes
- **AND** after restart, the generator skips the unused remainder of the committed range

#### Scenario: Group commit
- **WHEN** several independent batches are ready for writing during WAL synchronization
- **THEN** they MAY be synchronized together while preserving the atomicity of each query
- **AND** in standalone mode any success acknowledgement MUST follow publication of the group snapshot. While some members are still waiting for WAL sync, ordinary readers use the previous generation

#### Scenario: Resource queue
- **WHEN** several transactions request incompatible locks on the same resource
- **THEN** requests are serviced in arrival order in that resource’s queue, accounting for cancellations and rollbacks caused by wait cycles
- **AND** cycle detection considers dependencies on lock holders and on earlier incompatible requests

#### Scenario: Different members of the same list
- **WHEN** concurrent changes to one list affect different physical index keys
- **THEN** transactions may share the lock that protects the owner’s existence
- **AND** modifying the same physical block, deleting the owner or traversing the entire list in a write transaction excludes conflicting changes

#### Scenario: Creating an edge and deleting an endpoint
- **WHEN** one query creates an edge and another deletes one of its endpoint nodes
- **THEN** if creation commits first, deletion covers the new edge and both adjacency indexes
- **AND** if deletion commits first, creation returns NotFound and leaves the graph unchanged

#### Scenario: Deadlock
- **WHEN** queries form a lock wait cycle
- **THEN** one attempt rolls back completely and releases all its locks
- **AND** a plan retry before response validation preserves the original time and work limits
- **AND** the client receives Aborted when retries are exhausted

### Requirement: Point reads for CRUD

Query SHALL support edge lookup by GraphID and dot notation for reading user attributes on nodes and edges. The `._id` field SHALL return the entity’s system GraphID. `.id` SHALL read the user attribute named `id`. An attribute SHALL be returned with its actual type, with NULL for a missing attribute. Existing protobuf field numbers MUST be preserved.

#### Scenario: System and user IDs

- **WHEN** the client executes `UPDATE n SET id = 'external-id'` and returns `n._id, n.id, n.missing`
- **THEN** the server returns a GraphID, the string `external-id` and NULL
- **AND** `UPDATE … SET _id = …` and `REMOVE n._id` are rejected

#### Scenario: Reading after an update
- **WHEN** `RETURN` reads an attribute after `UPDATE … SET` inside WRITE
- **THEN** the projection sees the updated value from the same batch

#### Scenario: Point lookup with no result
- **WHEN** the source entity is missing
- **THEN** the read query returns zero rows
- **AND** a corrupt required attribute list record causes DataLoss

### Requirement: Fragment read syntax

Query SHALL support `FROM FRAGMENT($id) AS f`, `MATCH MEMBER`, `MATCH FRAGMENT … NESTED IN` and `MATCH OCCURRENCE … IN HIERARCHY OF`. `IN FRAGMENT($id)` SHALL restrict the pattern to the fragment found. Queries MUST use a single snapshot and a shared budget.

#### Scenario: Uniform point references

- **WHEN** a client uses `NODE(…)`, `EDGE(…)` or `FRAGMENT(…)` with a typed parameter or a GraphID text literal
- **THEN** the query uses a point lookup and verifies the GraphID kind

#### Scenario: Direct members

- **WHEN** a fragment contains nodes and edges
- **THEN** `MATCH MEMBER` returns one row per direct member
- **AND** `COUNT { MATCH MEMBER m IN FRAGMENT f }` returns the member count, including 0 for an empty fragment

#### Scenario: Member properties

- **WHEN** a query references a member’s user property as `m.name` in `RETURN` or `WHERE`, including inside `EXISTS` or `NOT EXISTS`
- **THEN** Query reads the node or edge property using the outer query’s snapshot and the shared execution budget
- **AND** the value retains the attribute type and a missing property yields NULL
- **AND** if the property read encounters a corrupt required record, Query returns DataLoss

#### Scenario: Shared nested fragment

- **WHEN** two chains lead to the same nested fragment
- **THEN** `NESTED IN` returns it once and excludes the starting fragment
- **AND** `IN HIERARCHY OF` returns two occurrences of the shared fragment and one occurrence of the starting fragment at depth 1
- **AND** `COUNT { MATCH OCCURRENCE v IN HIERARCHY OF f }` counts each occurrence

#### Scenario: Cyclic nesting

- **WHEN** memberships form a cycle, including a cycle back to the starting fragment
- **THEN** `NESTED IN` returns each reachable fragment once and excludes the starting fragment
- **AND** `IN HIERARCHY OF` includes the starting fragment at depth 1 and traverses all chains without revisiting a fragment within the same chain
- **AND** `COUNT { MATCH OCCURRENCE v IN HIERARCHY OF f }` counts occurrences using the same rules

#### Scenario: Reading totals and matching a path within a fragment

- **WHEN** a client sums member counts across occurrences and selects the maximum depth
- **THEN** the result follows the current S5 semantics
- **AND** a graph pattern inside `IN FRAGMENT($id)` uses the direct members of the specified fragment

### Requirement: Reverse nesting lookup

Query SHALL support `MATCH FRAGMENT f CONTAINING x DIRECTLY|TRANSITIVELY [WITH DEPTH AS d]`, where `x` is bound to a node or an edge. The plan SHALL use the reverse membership index. `EXPLAIN` SHALL show the mode and reverse index access.

#### Scenario: Finding containing fragments

- **WHEN** an existing node or edge belongs to several fragments
- **THEN** `DIRECTLY` returns only direct memberships at depth 1
- **AND** `TRANSITIVELY` also follows the owning node or edge of each fragment found to the next level up, returning each fragment once at its minimum depth
- **AND** a missing source object yields an empty result

#### Scenario: Reverse traversal cycle

- **WHEN** transitive traversal encounters a previously found fragment in a cycle
- **THEN** Query retains the first depth found and emits no duplicate row

#### Scenario: Corruption during reverse traversal

- **WHEN** either mode encounters a missing fragment referenced by the reverse index or transitive traversal encounters an inconsistent assignment
- **THEN** Query returns DataLoss without partial results
- **AND** cancellation or exhaustion of the shared budget terminates the query without partial results

#### Scenario: Concurrent membership change

- **WHEN** a membership is committed after the snapshot opens
- **THEN** the current query retains its previous result and a new query sees the committed membership

### Requirement: Fragment references in WRITE

Write commands SHALL accept `FRAGMENT($id)` to reference an existing fragment, including in `LET`, `ADD`, `REMOVE` and `DELETE`. The parameter, GraphID string or batch row field MUST identify a fragment by kind.

#### Scenario: Changing membership by GraphID

- **WHEN** a single WRITE removes a membership using a fragment alias, then adds the object back using the same GraphID
- **THEN** both operations use one Pebble batch and the membership exists after commit

### Requirement: Objects in MDB Query 0.2 read results

In a read query, `RETURN` SHALL accept binding names for nodes, edges, fragments, members, occurrences and entities from ENTITIES. Without AS, the binding name SHALL become the column name. In QueryValue, the oneof variant node, edge or fragment determines the object type. Nested GraphIDs SHALL use the canonical text format used in QueryPath. Projecting an object SHALL be distinct from projecting its GraphID or an individual property. A point lookup with AS in a regular projection SHALL return an object or NULL. Sorting requires a scalar key. Object field reads MUST use the query snapshot, reference validation rules, work limit and response limit.

#### Scenario: Returning bound objects in a write
- **WHEN** a client runs `WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e; RETURN a, e, b; }`
- **THEN** Query SHALL return objects in the same format as a read with `RETURN a, e, b`, including properties, IDs, edge endpoints and references to owned fragments
- **AND** `RETURN` accepts variables from `CREATE` and `LET`, aliases, combinations with individual fields and an optional trailing semicolon
- **AND** an object deleted before projection yields NULL, while `._id` retains the bound ID
- **AND** each `WRITE FOR` row constructs its objects at the end of its iteration. Exceeding the work or response limit rolls back the entire block before commit

#### Scenario: Mixed results
- **WHEN** `FROM NODE AS a MATCH (a)-[e]->(b) RETURN a, e AS link, b, e.weight` finds a match
- **THEN** the server returns a node, a directed edge with from_id and to_id, another node and a property value in a single row
- **AND** node and edge objects contain id, properties and the fragment_id of their owned fragment, if any

#### Scenario: Direct membership and ownership
- **WHEN** `FROM FRAGMENT($id) AS f MATCH MEMBER m IN FRAGMENT f RETURN f, m` finds a member
- **THEN** f contains id and, if present, owner_id, and m contains a node or edge object whose member_of_id identifies this fragment
- **AND** member_of_id is also set for a binding from MEMBERS and for nodes and edges within an IN FRAGMENT scope. A fragment returned by CONTAINING DIRECTLY includes matched_member_id. Ownership and transitive lookup alone do not establish direct membership
- **AND** returning a fragment object does not automatically enumerate its members

#### Scenario: Shared descendants
- **WHEN** a query returns occurrences via OCCURRENCE
- **THEN** the fragment object contains depth and, for each non-root occurrence, a parent_id reference to the parent fragment at that step
- **AND** NESTED IN reports the parent from the first visit. CONTAINING reports the reverse lookup depth. The traversal preserves row multiplicity

### Requirement: Complete metagraph snapshot

The `FROM METAGRAPH AS x` source SHALL enumerate all nodes, edges and fragments in a single Query snapshot. The source MUST emit one row per GraphID regardless of the number of memberships. When projecting a fragment object from this source, the `member_ids` field SHALL contain the canonical GraphIDs of all direct members. A regular point lookup of a fragment retains its previous cost and does not load members.

#### Scenario: Edge between fragments
- **WHEN** an edge’s source belongs to A, its target belongs to B and the edge itself belongs to no fragment
- **THEN** `FROM METAGRAPH AS x RETURN x` returns both nodes, the edge with its original endpoints and both fragments with their direct members
- **AND** isolated nodes, empty fragments and parallel edges are preserved. A shared member appears in each applicable member list

#### Scenario: Response completeness flag
- **WHEN** a METAGRAPH query projects the source object without a filter, MATCH, LIMIT or nonzero OFFSET
- **THEN** QueryRows contains `complete_metagraph = true`. Sorting, additional fields and aliases preserve completeness
- **AND** other results do not receive this flag. The server MUST enforce the shared Query limits and fail without partial results when they are exhausted

### Requirement: Lists, ranges and string matching

Query SHALL support `IN`, `BETWEEN`, `LIKE`, `REGEX`, `CONTAINS`, `STARTS WITH`, `ENDS WITH` and their negations with `NOT` in predicates. Comparisons SHALL preserve three-valued logic, including an unknown result for NULL and incompatible property types. Parentheses are allowed around a predicate and around a scalar expression within a comparison.

#### Scenario: List containing NULL
- **WHEN** `n.k IN (1, NULL, 2)` is evaluated with `n.k = 2`
- **THEN** the condition is true and `n.k NOT IN (1, NULL)` evaluates to unknown
- **AND** the empty list `[]` contains no values and empty parentheses in `IN ()` cause a compilation error

#### Scenario: Inclusive bounds
- **WHEN** `n.k BETWEEN 1 AND 3 AND n.k <> 2` is tested on values 1, 2, 3
- **THEN** values 1 and 3 pass and the bounds are compared using the rules for `>=` and `<=`

#### Scenario: Text patterns
- **WHEN** `LIKE` receives a pattern containing `_` and `%`
- **THEN** matching is case-sensitive and covers the entire string, with `_` matching one Unicode code point and `%` matching any number of code points
- **AND** `REGEX` checks for a match using Go regexp rules. An invalid pattern supplied as a literal or parameter must be rejected before reading data

#### Scenario: Property existence
- **WHEN** a write executes `SET paid = NULL`
- **THEN** `HAS_PROPERTY(n.paid)`, `HAS_PROPERTY(n, 'paid')` and `n.paid IS NOT MISSING` are true
- **AND** after `REMOVE n.paid`, `n.paid IS MISSING` is true. In both cases, `n.paid IS NULL` is true

### Requirement: Read execution statistics

`PROFILE FROM ...` and `EXPLAIN ANALYZE FROM ...` SHALL execute reads on a single snapshot under the usual Query limits. The server SHALL return a statistics table with columns `operator`, `calls`, `rows`, `work`, `elapsed_ns`, `bytes`, `physical_plan`. Time and work counters include child calls. The `bytes` column contains the estimated result size or peak tracked size of the sort or grouping buffer. It is NULL for other operations.

#### Scenario: Profiling a read
- **WHEN** a client profiles a read with `LIMIT 1` that has matching rows
- **THEN** the `Query` row contains `rows = 1`, total work, execution time and the physical plan
- **AND** operator statistics appear only for operators that ran. The statistics table does not receive the complete metagraph flag

#### Scenario: Profiling a write
- **WHEN** a client submits `PROFILE WRITE` or `EXPLAIN ANALYZE WRITE`
- **THEN** the server rejects the query with InvalidArgument before execution. A regular `EXPLAIN WRITE` still builds a plan without writing

### Requirement: Typed members and fragment scopes

Query SHALL enumerate fragments via `FROM FRAGMENT AS f`. Member lookup SHALL support selecting nodes and edges separately. All traversal stages MUST share the same snapshot and query budget.

#### Scenario: From members to graph traversal
- **WHEN** `MATCH MEMBER NODE n IN FRAGMENT f` is followed by `MATCH (n)-->(m)`
- **THEN** the start nodes are direct members of f and the target and edge may lie outside f
- **AND** `MATCH MEMBER EDGE` binds an edge and provides access to its endpoints, and `TYPEOF` on a mixed member set returns NODE or EDGE

#### Scenario: Restricting scope by nesting depth
- **WHEN** the mode is `IN FRAGMENT($id) TRANSITIVELY MAX DEPTH 2`
- **THEN** all nodes and edges on the path are checked against the union of the member sets of the root fragment and its immediate children
- **AND** omitting TRANSITIVELY preserves the direct membership scope
- **AND** `MAX DEPTH` also limits OCCURRENCE, NESTED IN and CONTAINING TRANSITIVELY traversals, starting at 1. For distinct fragments, the shortest chain determines the depth.

#### Scenario: Cycles and shared descendants
- **WHEN** two distinct chains lead to the same descendant
- **THEN** `FRAGMENT_CHAIN` for occurrences returns both chains, including the starting and ending GraphIDs
- **AND** `COMMON_ANCESTORS` excludes both input fragments and returns each common ancestor once
- **AND** if a cycle is reachable, `HAS_FRAGMENT_CYCLE` returns true and `FRAGMENT_CYCLE` shows one closed chain. Otherwise they return false and an empty list, respectively.

### Requirement: Comparing member sets and extracting subgraphs

Member set operations SHALL compare direct members by full GraphID. Queries MUST preserve the independence of an edge’s membership from that of its endpoints.

#### Scenario: Two member sets with shared members
- **WHEN** two existing fragments are supplied
- **THEN** `MEMBER_UNION`, `MEMBER_INTERSECTION`, `MEMBER_DIFFERENCE` and `MEMBER_SYMMETRIC_DIFFERENCE` return the corresponding sets without duplicates
- **AND** `IS_SUBSET`, `SAME_MEMBERS` and `OVERLAPS` test for inclusion, equality and a nonempty intersection, respectively

#### Scenario: Crossing a boundary
- **WHEN** exactly one endpoint of an edge belongs to the fragment
- **THEN** `BOUNDARY_EDGES` includes the edge regardless of its own membership, and `INCOMING_EDGES` and `OUTGOING_EDGES` take direction into account
- **AND** `SUBGRAPH(f)` returns all direct member nodes and edges, adding any missing endpoints of member edges without writing to the database or duplicating objects

### Requirement: Traversal directions and path filters

Query SHALL support outgoing, incoming and bidirectional steps in WALK, ACYCLIC, TRAIL, CYCLE and SHORTEST. Property maps for the edge and target node specify equality conditions that must all hold at each step. The `EACH WHERE` condition MUST reject a failing hop before continuing traversal and respect the current fragment scope. Each match uses the outer query’s snapshot and budget.

#### Scenario: Incoming edge and self-loop
- **WHEN** two edges lead from A to B and B has a self-loop
- **THEN** `IN_DEGREE`, `OUT_DEGREE` and `DEGREE` for B are 3, 1 and 4, respectively
- **AND** a bidirectional TRAIL of length one from B enumerates three distinct edges. Both directions of the same self-loop count as one hop

#### Scenario: Repeated node
- **WHEN** a path returns to its start node via a new edge
- **THEN** TRAIL allows the repeated node, ACYCLIC forbids it and CYCLE emits a cycle with no repeated internal nodes and terminates the branch
- **AND** TRAIL and CYCLE forbid reusing the same edge even in the opposite direction

### Requirement: Shortest paths

`SHORTEST PATH` SHALL return one minimum-cost simple path to each reachable node within the specified length bounds. `ALL SHORTEST PATHS` SHALL preserve all ties for minimum cost, including routes along parallel edges. A hop costs one by default. With `WEIGHT BY`, the specified edge property supplies the weight. A missing or NULL weight excludes the edge. An invalid type, negative weight or Int64 sum overflow during evaluation MUST abort the query with InvalidArgument without partial rows.

#### Scenario: Lower-cost detour
- **WHEN** the direct hop A→C costs 9, two A→B hops cost 2 each and B→C costs 0
- **THEN** a search by hop count returns the direct path to C. Weighted ALL SHORTEST returns two paths of cost 2
- **AND** for both paths, `COST(p)` and `LENGTH(p)` equal 2. The `NODES(p)` and `EDGES(p)` lists contain three and two GraphIDs, respectively, in traversal order

#### Scenario: Depth limit
- **WHEN** an edge C→D of cost 1 is added to the graph in the previous example and at most two hops are allowed
- **THEN** weighted SHORTEST reaches D via the direct A→C hop at a total cost of 10
- **AND** exceeding the queue memory limit `query.sort_max_bytes` causes ResourceExhausted without partial results

### Requirement: Computed scalar expressions

In `WHERE`, `RETURN` and `SET` values, Query SHALL use consistent rules for arithmetic, conversions, `CASE WHEN`, `COALESCE`, `NULLIF` and string, numeric and calendar functions. Mixed arithmetic on Int64, Float64 and Decimal requires explicit conversion. Integer division truncates toward zero. Decimal preserves exact sums, differences and products. Decimal division rounds to 18 decimal places, with ties rounded away from zero. String length is measured in Unicode code points. Datetime components are evaluated in UTC.

#### Scenario: Calculations during a write

- **WHEN** with an initial value of `n.qty = 2`, a client runs `UPDATE n SET qty = n.qty + 1, total = n.qty * 5`
- **THEN** the new values are 3 and 15
- **AND** overflow, division by zero or incompatible types in any assignment roll back the entire query, including earlier `WRITE FOR` rows

#### Scenario: Branch selection

- **WHEN** the query evaluates `CASE WHEN TRUE THEN COALESCE(NULL, 4, 1 / 0) ELSE int('bad') END`
- **THEN** the result is 4 and unselected branches are skipped
- **AND** syntax, names and static types are checked in every branch

### Requirement: User-defined scalar functions

`CREATE FUNCTION` SHALL accept a unique name, a list of distinct arguments and one scalar expression. The function body can access only arguments, constants and scalar functions. Function names are case-insensitive and argument names are case-sensitive. The query MUST check the argument count and call depth and charge function work to the calling query’s budget.

#### Scenario: Function scope

- **WHEN** `CREATE FUNCTION double(x) AS x * 2` defines a function
- **THEN** `DOUBLE(3)` returns 6 without accessing an outer binding named x
- **AND** the compiler reports an error if the function definition uses recursion, an unknown name, graph access or a query parameter

### Requirement: Aggregation and result multiplicity

Query SHALL support `COUNT(*)`, `COUNT(expr)`, `SUM`, `MIN`, `MAX`, `AVG`, `COLLECT`, `GROUP BY` and `HAVING` in `RETURN` and `WITH`. A `DISTINCT` projection SHALL eliminate duplicate full rows before sorting and pagination. Entities are compared by GraphID. For aggregates that take an argument, `DISTINCT` applies only to that argument within each group.

#### Scenario: Empty input
- **WHEN** a filter excludes all source rows
- **THEN** without grouping keys, the result is one row in which both counts return 0, `COLLECT` returns an empty list and all other aggregates return NULL
- **AND** with `GROUP BY`, the result is empty

#### Scenario: Parallel edges and multiple stages
- **WHEN** two matching rows lead to the same node m
- **THEN** in the corresponding group, `COUNT(*)` yields 2 and `COUNT(DISTINCT m)` yields 1
- **AND** `HAVING COUNT(*) > 1` retains the group. After `WITH`, only its output names are available and the next stage uses the same snapshot and work budget.

#### Scenario: Scalar match count
- **WHEN** a row evaluates `COUNT { MATCH ... WHERE ... }` with a fixed-length graph pattern or fragment pattern
- **THEN** the result is the number of matches after filtering, including zero. Inner bindings are inaccessible outside the block.

#### Scenario: Grouping errors and limits
- **WHEN** an aggregation uses a non-aggregate column that is absent from the grouping keys
- **THEN** compilation fails with InvalidArgument
- **AND** exceeding `query.sort_max_bytes` while accumulating groups, distinct keys or lists causes Query to return ResourceExhausted without partial results

### Requirement: Stages and set operations

Query SHALL execute successive MATCH, OPTIONAL MATCH, WITH, UNWIND, CALL and set operations on one snapshot with a shared deadline and work budget.

#### Scenario: Traversal beyond the starting member set
- **WHEN** MATCH MEMBER NODE finds a fragment’s member nodes and the next MATCH follows their outgoing edges
- **THEN** destination nodes outside the fragment appear in the result and parallel edges produce separate matches
- **AND** when no matches remain after filtering, OPTIONAL MATCH preserves the input row with NULL in the new columns

#### Scenario: Name scope and collections
- **WHEN** WITH projects values and UNWIND expands a list
- **THEN** only the projected names and the new list element name are available
- **AND** CALL joins subquery rows using previously unbound output column names
- **AND** result lists and maps preserve element types through QueryValue

#### Scenario: Row sets
- **WHEN** a client combines compatible result sets with UNION, UNION ALL, INTERSECT or EXCEPT
- **THEN** the operations apply from left to right across all columns and preserve the names from the first branch
- **AND** only UNION ALL preserves duplicate rows

### Requirement: Quantifiers and collection transformations in MDB Query 0.11

Query SHALL accept a list, including `list` and `graphIds` parameters, or `MEMBERS(f)` containing the GraphIDs of direct members as a collection. Quantifiers and collection functions MUST return NULL for a NULL collection. The source collection and initial accumulator expressions are evaluated before local bindings are created. Element and accumulator names MUST be unbound and visible only inside the condition or transformation expression.

#### Scenario: Quantifiers and the empty list
- **WHEN** a condition is evaluated for each list element
- **THEN** `ANY` requires at least one match, `ALL` requires every element to match, `NONE` requires no matches and `SINGLE` requires exactly one match
- **AND** on an empty list, `ALL` and `NONE` return TRUE, while `ANY` and `SINGLE` return FALSE

#### Scenario: Unknown results
- **WHEN** the condition `x > 0` is applied to the list `[1, NULL]`
- **THEN** `ANY` returns TRUE, `NONE` returns FALSE and both `ALL` and `SINGLE` return NULL
- **AND** `SINGLE(x IN [1, NULL, 2] WHERE x > 0)` returns FALSE because two matches have already been found

#### Scenario: Filtering, mapping and reduction
- **WHEN** the input list is `[2, NULL, -1, 2]`
- **THEN** `FILTER(x IN [2, NULL, -1, 2] WHERE x > 0)` keeps only elements for which the condition is true and returns `[2, 2]`
- **AND** `MAP(x IN [2, 2] | x + 1)` returns `[3, 3]`, preserving order and multiplicity
- **AND** `REDUCE(s = 1, x IN [2, 3] | s + x)` updates the accumulator sequentially and returns 6. An empty list yields the initial value

#### Scenario: Nested lists and duplicates
- **WHEN** `FLATTEN([1, [2, [NULL, 1]], [], NULL])` is evaluated
- **THEN** the result is `[1, 2, NULL, 1, NULL]`
- **AND** `DISTINCT` and `LIST_DISTINCT` on this list return `[1, 2, NULL]`, preserving the first occurrence of each value in traversal order

### Requirement: Value sets and fragment membership

Query SHALL support `CONTAINS ALL`, `CONTAINS ANY`, `CONTAINS NONE`, `CONTAINS EXACTLY`, `SUBSET OF`, `INTERSECTS` and their negations. Order and duplicates in the outer list do not affect the result. Value comparisons MUST take types into account. A fragment and `MEMBERS(f)` denote the set of GraphIDs of direct members. Nodes and edges in a list are compared with fragment members by GraphID. String ID literals are validated at compile time.

#### Scenario: All specified objects and exact membership
- **WHEN** the direct members of f are nodes A and B and edge e, and the parameter `$ids` contains the IDs of A, B and B again
- **THEN** `f CONTAINS ALL $ids`, `$ids SUBSET OF MEMBERS(f)` and `ALL(id IN $ids WHERE id IN MEMBERS(f))` are true
- **AND** `f CONTAINS EXACTLY $ids` is false because edge e is missing from the list. Adding its ID to the list makes the condition true
- **AND** `LENGTH($ids)` counts all positions, including duplicates, for both `graphIds` and `list` parameters

#### Scenario: Intersection, the empty set and NULL
- **WHEN** lists L and R have an element in common
- **THEN** `L INTERSECTS R` and `L CONTAINS ANY R` are true and `L CONTAINS NONE R` is false
- **AND** for an empty R and a given L, `CONTAINS ALL` and `CONTAINS NONE` are true and `CONTAINS ANY` is false
- **AND** a NULL collection yields an unknown result. Comparisons with a NULL element preserve three-valued logic, so `[1] CONTAINS ANY [NULL, 1]` is true and `[1] CONTAINS ALL [NULL, 1]` evaluates to unknown

#### Scenario: Membership checks by depth
- **WHEN** A is a direct member of f, B belongs only to a child fragment and `$ids` contains A and B
- **THEN** `f CONTAINS ALL $ids` is false and `f TRANSITIVELY MAX DEPTH 2 CONTAINS ALL $ids` is true
- **AND** the root is at depth 1. A member reached by multiple paths is counted once

### Requirement: Finding fragments by graph pattern

Query SHALL support `f CONTAINS PATTERN { … }` and `EXISTS { IN FRAGMENT f { MATCH … } }`. The search MUST check membership of the start node, every edge and every target node. The start node may come from an outer binding or be selected from the nodes in scope. A fixed-length pattern allows properties on the start node, a single node, branching and a local WHERE condition. Local names are confined to the pattern.

#### Scenario: Independent membership of an edge and its endpoints
- **WHEN** nodes A and B have properties `kind='API'` and `kind='DB'`, respectively, and a single edge e leads from A to B
- **AND** F1 contains A, B and e, F2 contains A and B, and F3 contains A and e
- **THEN** `FROM FRAGMENT AS f WHERE f CONTAINS PATTERN { (a {kind:'API'})-[e]->(b {kind:'DB'}) } RETURN f._id` finds only F1
- **AND** a query with the condition `EXISTS { IN FRAGMENT f { MATCH (a)-[e]->(b) WHERE a.kind='API' AND b.kind='DB' } }` gives the same result

#### Scenario: Graph pattern scope
- **WHEN** A and e belong to f and B belongs only to a child fragment
- **THEN** `f TRANSITIVELY MAX DEPTH 2 CONTAINS PATTERN { (a)-[e]->(b) }` allows a match on these objects and depth 1 excludes it
- **AND** for a missing fragment, `CONTAINS PATTERN` evaluates to unknown and `EXISTS` returns FALSE

### Requirement: Read subqueries in expressions, conditions and CALL

A `FROM … RETURN …` subquery SHALL have access to outer names in expressions. A local binding of the same name takes precedence within its scope. The subquery MUST use the outer query’s snapshot, deadline and budget. An inner plan error aborts the entire query without partial results.

#### Scenario: Correlated CALL
- **WHEN** the client runs `FROM FRAGMENT AS f CALL { FROM MEMBERS(f) AS m RETURN COUNT(*) AS total } RETURN f._id, total`
- **THEN** each row contains the number of direct members of its fragment. An empty fragment yields 0
- **AND** if the subquery returns multiple rows, each is joined to its corresponding outer row. An empty subquery result excludes the outer row
- **AND** a CALL output column name that conflicts with a visible name causes a compilation error

#### Scenario: Scalar value and list
- **WHEN** a subquery with one output column is enclosed in parentheses or in `SCALAR { … }`
- **THEN** one row yields the column value, no rows yield NULL and more than one row causes an error
- **AND** `COLLECT { … }` gathers column values in output order and returns an empty list if there are no rows
- **AND** multiple output columns in a scalar subquery, `COLLECT { … }` or `IN (FROM …)` are rejected at compile time

#### Scenario: Filtering by subquery results
- **WHEN** the right side of `IN` or `NOT IN` contains a read subquery with one output column
- **THEN** the comparison follows list semantics, including empty results and unknown comparisons with NULL
- **AND** `EXISTS { FROM … RETURN … }` checks for a row regardless of the number of output columns. A row containing NULL counts as present

### Requirement: Persistent catalog and data inspection

Query SHALL store definitions in Pebble metadata. Catalog changes and response validation MUST occur in one transaction. The server MUST respect replica mode and prevent dropping definitions that are in use.

#### Scenario: Dependent view after restart
- **WHEN** a function and a view using it are created and the database is reopened
- **THEN** FROM VIEW executes the stored definition on the current snapshot
- **AND** DROP FUNCTION is rejected until the dependent views are dropped

#### Scenario: Explicit rules and observed properties
- **WHEN** a client requests SHOW SCHEMA or SHOW PROPERTIES
- **THEN** the first command lists catalog definitions and the second groups actual properties by owner kind, name and type, including a distinct NULL type

### Requirement: Domain and query authorization

With RBAC enabled, the server MUST verify the user and the USAGE privilege in a single active domain on each Metadata and Query call. Catalog authorization considers direct and inherited roles. File-based authorization uses the first matching rule. In combined mode, both sources must grant access. Actions are denied by default. Access control commands are submitted through Query.

#### Scenario: Browsing accessible domains

- **WHEN** a user runs `SHOW AVAILABLE DOMAINS`
- **THEN** the server checks USAGE in each domain and returns only accessible names
- **AND** `SHOW CURRENT PRIVILEGES` lists catalog grants to the user's roles in the selected domain
- **AND** `SHOW EXPOSURES` and `SHOW INCOMING EXPOSURES` require audit or manage_catalog and list outgoing and incoming exposures of the active domain respectively

#### Scenario: Exposing a master record

- **GIVEN** a node has one owner and is exposed to CRM under a policy granting READ and access to the name field
- **WHEN** a CRM role requests the node by ID, through a type or via a VIEW
- **THEN** the same GraphID is returned and hidden properties are treated as missing before filtering and aggregation
- **AND** after UNEXPOSE, the next call in the same session cannot see the node

#### Scenario: Membership and adjacency visibility

- **GIVEN** an edge owns a fragment
- **WHEN** one endpoint is inaccessible in the selected domain
- **THEN** the edge, its fragment and paths using the edge are inaccessible
- **AND** expanding the members of a visible owner’s fragment requires EXPAND and traversing an edge requires TRAVERSE

#### Scenario: Unauthorized write effect

- **WHEN** any change, including a cascading deletion, exceeds the caller’s privileges
- **THEN** the query fails with PermissionDenied without committing earlier steps

#### Scenario: Corrupt rule source

- **WHEN** reloading the files reveals incompatible definitions or a parse error
- **THEN** access is blocked until the next valid rule set is published

### Nesting in MDB Query 0.13

`>>` and `<<` traverse direct membership in opposite directions between any two nodes or edges. Each traversal MUST respect visibility and expansion permissions. A range MUST return each reachable identity once per input row at its earliest permitted depth. A repeated name tests identity. Membership never implies that either endpoint of an edge is included.

`CREATE … IN`, `ADD`, `REMOVE` and `MOVE` MUST preserve the direct and reverse membership indexes within one transaction. The first inclusion also assigns the owner's fragment atomically. A write selection MUST see earlier changes in that transaction.
