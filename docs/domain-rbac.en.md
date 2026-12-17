# Domains and role-based access in MetagraphDB

[Русский](domain-rbac.md)

**Specification** · [File-based rules](domain-rules.en.md) · [Implementation and acceptance plan](domain-rbac-plan.en.md) · [Documentation](README.en.md)

Enable RBAC through [environment variables or YAML](domain-rules.en.md). Send one command at a time through [Query](grpc.en.md#protected-calls). Select the domain in the metadata of each RPC.

## 1. An MDM use case

Vasya has one master node. Its fragment contains nodes with his CRM and HR identifiers. CRM needs to work with Vasya using the same GraphID as MDM. The owner of the master record decides whether to expose Vasya to CRM, which fields to show and whether to allow the operator to read fragment membership. The presence of a CRM identifier in the fragment grants no permissions on its own.

| Object | Owner domain | Exposed to | What the CRM operator sees |
| --- | --- | --- | --- |
| Vasya, node V | mdm | crm, hr | V, name, phone |
| Petya, node P | mdm | hr | Nothing |
| CRM-123, node C | crm | mdm | C and its external identifier |
| HR-789, node H | hr | mdm | Nothing |
| Romashka, node O | mdm | crm, hr | O and its name |
| Works for, edge W from V to O | mdm | hr | Nothing |
| Customer of, edge K from V to O | crm | mdm | K and both endpoints |

First, CRM and HR expose C and H to mdm with REFERENCES. The MDM operator role gets READ and REFERENCES on both records and INCLUDE on V. The operator can now include them in Vasya’s fragment. MDM decides separately whether to expose V to CRM.

In this example the CRM operator can access the data in the last column and read the membership of V. In CRM, a membership query returns only C. A reverse lookup of the containers of C shows the fragment of V. When MDM revokes the exposure of V to CRM, C and O remain visible in CRM. The membership of C in V and edge K disappear from view. All data, including K, remains intact.

```mermaid
flowchart LR
    V((Vasya)) -->|Customer of · crm| O((Romashka))
    V -->|Works for · mdm| O
    V -.->|fragment member| C((CRM-123))
    V -.->|fragment member| H((HR-789))
```

Solid lines represent edges. Dashed lines show membership in the fragment that Vasya owns. The diagram shows the relationships before filtering.

## 2. Invariants

| Object | Ownership and permission boundaries |
| --- | --- |
| Node, edge | Exactly one domain owns the object. Each other domain can have one active exposure governed by one policy. All domains use the same GraphID. |
| Fragment | A node or edge always owns the fragment. The server checks access through the owner even when a query uses the fragment’s own GraphID. Fragments have no separate domain assignment or exposure. |
| Membership | The server checks membership permissions on the owner and the visibility of the member. Inclusion leaves both domains unchanged. |
| Attribute | The original node or edge retains the attribute. Attributes have no domain of their own. An exposure cannot create local copies, overrides or additional fields. |
| Type | A type describes nodes or edges. Several domains can use the same type. Changing types leaves the object in its original domain. |
| VIEW | A saved query that combines and computes data. The query runs with the caller’s permissions. |

### A single DOMAIN concept

A database can contain many domains. **DOMAIN is the sole unit for catalog organization, data ownership and access control.** The model has no separate SCHEMA entity or SchemaID. The existing SHOW SCHEMA command lists the catalog definitions available to the caller.

Three independent relationships use the same domain key (a lowercase name).

| Relationship | Example | What it determines |
| --- | --- | --- |
| Definition domain | `mdm.Person` | Where the type definition resides and who can manage it |
| Instance owner | `mdm` owns node V | Who manages the lifecycle of Vasya’s record |
| Target domain | V is exposed to `crm` | Where the exposure policy applies |

For example, `crm` and `hr` can each create their own nodes of type `public.Address`. In both cases `public` owns the definition. The domain of each instance is set at creation. Assigning several [types](query-types.en.md) from different domains preserves ownership and creates no exposures.

### Catalog and name resolution

- Each node or edge type, VIEW, function, constraint and policy belongs to exactly one domain. Users and roles are global across the DBMS.
- A qualified name takes the form `domain.name`. The [catalog](query-catalog.en.md) rules for uniqueness and case sensitivity apply within each domain. Node and edge types share a namespace. Separate domains can define `crm.Account` and `finance.Account` at the same time.
- In the first release the server looks up unqualified names only in the active domain. Accessing a definition in another domain requires its qualified name and permission to use it. The server never searches `public` automatically. When a saved definition is created, the server resolves its references in the definition domain. Compilation uses the same namespace. A change in the caller’s context cannot substitute other objects with the same names for those dependencies.
- **The qualified name selects the definition. The active domain determines data visibility.** In the `crm` context, `FROM TYPE(mdm.Person) AS p RETURN p._id` returns only instances visible in CRM. Selecting a type grants no permission to switch to `mdm`. The same rule applies when calling a VIEW or function from another domain.
- The server checks changes to definitions against dependencies in all domains. Type checks apply to instances regardless of their owner. Creating a constraint in one domain gives no automatic right to apply it to data owned by another domain.

### Exposures and policies

An **exposure** links a GraphID to a target domain and an owner policy. It stores no values. The next read reflects changes to the source value within the permissions in effect. Removing the exposure leaves the graph intact. Use a [regular VIEW](query-catalog.en.md#create-view) to combine the name from V with the number from C.

A **policy** sets the upper bound on permissions for an exposure. The owner of the source object controls the policy. The target domain administrator grants access within those limits. New fields are private by default. The policy lists fields explicitly. Permission to read an object reveals its identity and kind. For an edge it also reveals the visible endpoints.

## 3. How the server evaluates access

### User and context

Each user has an account and roles. Roles can inherit other roles as long as they form no cycles. Both direct and inherited assignments count. Access is denied by default. Catalog permissions from different roles add up. The catalog has no explicit DENY. REVOKE removes a specific grant. A permission granted through another path remains effective in the catalog.

Each request carries a server-verified identity and a selected domain. The user needs USAGE on that domain. The server stores no context on a shared gRPC connection. A client can remember the user’s selection, and the server checks it on every call. If the user omits the domain, the server can use only the user’s configured default domain with USAGE. Without an accessible context, the server denies access.

### Permission sources

The first release supports [file-based access rules](domain-rules.en.md) with explicit allow and deny decisions, first-match evaluation and live reload. The server operator selects one mode for the entire database. Clients cannot change it.

| Mode | When an action is allowed |
| --- | --- |
| `catalog` | A role grants the permission |
| `file` | The first matching rule allows the action for the user or one of their roles |
| `combined` | Both a catalog grant and the first matching file rule allow the action |

Each enabled source denies access in the absence of permission. The server checks these sources for domain selection, catalog operations, graph access, fields and administrative actions. Ownership, exposure and graph integrity requirements apply in every mode.

### Authorizing a specific action

For user U, domain D and entity X, the server checks the following conditions in order.

1. The account is active and U has USAGE on D.
2. D owns X or X has an active exposure to D.
3. Each enabled source allows the operation for U. Within each source, a single grant or rule must cover **all** of the following together — D, the object class (owned or exposed), the kind or type of X, the action and the requested field where applicable.
4. For an exposed object, the owner’s policy allows the same action and field. This additional limit applies only in the target domain.
5. The structural conditions in section 4 hold. Field evaluation and traversal require the entity itself to be visible.

Different roles in the same context can grant different actions. A grant’s scope cannot be combined with a field from another grant. For example, permission to read salaries in HR adds nothing to permission to read `mdm.Person` in CRM.

The intended rules for multiple active domains go beyond a simple union of elements. Each domain independently produces a complete visible subgraph. For each relationship, membership and path, all checks must pass within a single domain. When results are combined, fields retain their context and rows with the same GraphID stay separate. The first release accepts one domain per request. Cross-domain queries require a separate contract for combining results.

### Permission scopes

| Permission | Meaning |
| --- | --- |
| USAGE ON DOMAIN | Select the active domain. Data access requires separate grants. |
| USAGE ON TYPE | Reference a type in queries and use it with the necessary permission for the operation. Access to instances and to the definition domain requires separate permissions. |
| READ ON VIEW, EXECUTE ON FUNCTION | Query a view or call a function using the caller’s permissions on its dependencies. |
| READ, READ (fields) | See the entity or read the listed properties, respectively. |
| EXPAND | See the owner’s fragment and its permitted membership in both directions. |
| TRAVERSE | Use a visible edge in traversals, path searches and adjacency calculations. |
| REFERENCES | Use a visible object as an edge endpoint or include it as a fragment member. |
| CREATE, DELETE | Create or delete an object owned by the domain. |
| UPDATE (fields) | Change the listed properties of the source entity. |
| INCLUDE, EXCLUDE | Change membership in the fragment of a domain-owned object. |
| ALTER STRUCTURE, ASSIGN TYPE | Change edge endpoints or fragment ownership structure, or assign or remove an explicit type, respectively. |
| EXPOSE, UNEXPOSE, CREATE / ALTER / DROP ON POLICY | Expose domain-owned objects, revoke exposures or manage owner policies, respectively. |

Exposures support READ, EXPAND, TRAVERSE and REFERENCES. The target model also allows both parties to agree on separately delegated UPDATE access to specific source fields. The first release covers reading, traversal and references. Even the receiving administrator cannot use an exposure to delete the object, transfer ownership, change its structure or types, or expose it again.

Account management, role assignment, domain management, catalog DDL and auditing require separate administrative permissions. Role management alone grants no right to read the graph or grant oneself arbitrary permissions. Administrators can delegate only the explicitly permitted set within their own scope. Changes to a definition that affect data in multiple domains require the privileges of a trusted catalog administrator.

## 4. Visible graph contract

**Node.** READ on the node is sufficient. Access to untyped nodes and edges requires permission on the object kind. A type-based rule requires the corresponding type assignment. For an entity with multiple explicit types, a single permission that fully matches the action is enough. A type policy applies while the entity has that type. Removing the type requires permission to revoke the associated exposures. The server revokes them and leaves them revoked if the type is assigned again. In the first release, computed types cannot serve as a basis for grants.

**Edge.** In D the caller needs READ on the edge, its source and its target. The check is the same for a direct GraphID lookup, an adjacency index, a fragment or a pattern. Exposing an edge leaves endpoint permissions unchanged. As long as either endpoint is hidden, the edge stays hidden even if D owns it. Restoring access to the endpoint makes the edge visible again if the other conditions still hold. The server checks every step of a path, including TRAVERSE. Paths cannot pass through hidden nodes.

**Fragment.** The caller needs a visible owner and EXPAND. Otherwise the system field `_fragment` behaves as if no fragment existed. The same rule applies to fragment ID lookups, `_owner`, reverse container lookups and set operations. Visible members are the intersection of actual members with visible nodes and edges. The server repeats the check for nested fragments and handles cycles and shared members as usual. Master edge W can own a fragment containing the original HR and ERP relationships. Hiding an endpoint of W hides the entire fragment as well.

**Fields and types.** The full object and `_properties` contain only permitted fields. Direct access treats a hidden field as absent, including in existence checks, sorting and filtering. Dynamic keys, attribute indexes and functions cannot retrieve hidden values. Type permissions filter the TYPES list and the catalog of definitions. A query on a computed type that depends on a hidden field must keep the truth value of the condition private. If the server cannot check dependencies safely, the operation is unavailable. The same rule applies to FROM TYPE, IS TYPE, TYPES and MATCH.

**Results.** Operators receive visible inputs before evaluating predicates, shortest paths, degrees, COUNT, sorting, LIMIT and OFFSET. Subqueries, nested views and functions inherit the same context. A VIEW grant cannot elevate privileges. An index optimization is valid only if it yields the same result as execution on the visible subgraph. When reading a hidden GraphID, each operator applies its usual semantics for a missing object.

**Diagnostics.** SHOW PROPERTIES, SHOW SCHEMA, EXPLAIN, PROFILE, statistics, errors, metadata and query logs must keep inaccessible values, definition names and exact sizes of hidden sets private. Ordinary roles cannot use unsafe diagnostic modes. SHOW output excludes hashes and session keys.

## 5. Graph changes and revocation

- The active domain owns each new node or edge. Creating an edge requires CREATE and REFERENCES on both visible endpoints. Moving an endpoint requires ALTER STRUCTURE and a check of the new endpoints. The caller needs no permission to modify the nodes themselves.
- Changing membership requires INCLUDE or EXCLUDE on the owner and visibility of the member. Adding a member also requires REFERENCES. Changing membership grants no access to the member. EXPAND reveals the fact that visible objects are members, so only trusted roles can manage membership in an exposed fragment.
- The server checks all effects of a write, including removal of relationships and memberships, changes to neighboring objects, cascades, type changes and returned values. If the caller lacks permission for any required effect, the server rejects the entire command without disclosing the hidden dependency. Read visibility rules govern the selection of WRITE targets.
- When the owner deletes an object, the server removes its exposures. Dependencies block the deletion of domains, types and policies. EXPOSE preserves ownership. The first release has no transfer between domains. If deletion requires permissions in another domain, its owner must first remove the dependency in that domain’s context. Revoking the exposure alone leaves the dependency in place.
- UNEXPOSE removes only the binding to the target domain. A policy change affects all its exposures. Once the server confirms revocation, the next request cannot use the old permissions, even in an existing session. A read already in progress finishes in its original context. If permissions change before a write becomes visible, the server must recheck or reject the write.
- During a split or merge, MDM decides which records to expose. Revoke outdated exposures first, then change membership and expose confirmed matches. If Vasya still has a second confirmed CRM identifier, MDM can keep the exposure. The engine never infers this decision from membership.

## 6. CRM configuration example

This example uses `catalog` mode. In `combined` mode each action also needs permission from the file. For `file` mode, see the [CRM configuration example](domain-rules.en.md#example-with-vasya).

An administrator creates the domains and a global role. The ivan account already exists. The user sends `metagraph-domain: crm` when contacting the server.

```sql
CREATE DOMAIN mdm;
CREATE DOMAIN crm;
CREATE ROLE crm_reader;
```

In the `mdm` context, the administrator defines a type and a policy. MDM grants permission to use the type.

```sql
CREATE TYPE mdm.Person ON NODE EXPLICIT (name string, phone string);
CREATE POLICY mdm.crm_person ON TYPE mdm.Person
    ALLOW READ, READ (name, phone), EXPAND;
GRANT USAGE ON TYPE mdm.Person IN DOMAIN crm TO crm_reader;
```

Once the example data is loaded, V and P have type `mdm.Person`. The owner exposes only V. The `$vasya` parameter holds the GraphID of the master node.

```sql
EXPOSE NODE $vasya TO DOMAIN crm USING POLICY mdm.crm_person;
```

The CRM administrator allows the role to see only the name. Permissions on C and other records owned by CRM are assigned separately.

```sql
GRANT USAGE ON DOMAIN crm TO crm_reader;
GRANT READ, READ (name), EXPAND
    ON EXPOSED TYPE mdm.Person IN DOMAIN crm TO crm_reader;
GRANT crm_reader TO ivan;
```

With crm selected, Ivan runs a query using the qualified type name.

```text
FROM TYPE(mdm.Person) AS p RETURN p._id, p._properties
```

With the example data, Ivan gets only the ID of V and the name. He needs an additional CRM permission to see the phone number. Access to the salary would also require a change to the MDM policy. For an edge, use `EXPOSE EDGE $edge TO DOMAIN crm USING POLICY mdm.crm_relation` with a policy on the edge type.

```sql
UNEXPOSE NODE $vasya FROM DOMAIN crm;
REVOKE crm_reader FROM ivan;
```

The first command hides V from all CRM users in this domain. The second removes the role from Ivan. Different administrators perform these operations independently.

## 7. Scope

This specification leaves GraphID, the attribute ownership model, the transaction control language and master record merge rules unchanged. Domains provide logical isolation for queries within a shared database. Global uniqueness constraints, execution times and the sequence of assigned IDs can reveal information indirectly. Assess isolation separately before using domains for mutually untrusted tenants.
