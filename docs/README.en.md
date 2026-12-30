# MetagraphDB documentation

[MetagraphDB 6.0.0](../README.en.md) · [What’s new in 6.0.0](release-6.0.0.en.md) · [Upgrade from 5.5.0](release-5.6.0.en.md) · [MDB Query 0.13](query.en.md) · [gRPC API v2](grpc.en.md) · [Русский](README.md)

## First steps

- [Find and move a node inside an edge](nesting.en.md). Run a write and check the depth before and after the move.
- [Import a product by key without duplicates](property-keys.en.md).
- **With sample data.** [Start the demo and Workspace](payment.en.md). Follow two paths from the API to the bank, inspect payment verification and find the fragments that share the bank.
- **In Workspace.** [Manage connections and tabs](workspace.en.md#connections-and-tabs), inspect shared members, and plot selected rows in a graph.
- **With your own database.** [Run from source or Docker](getting-started.en.md). In an empty database run the [route model](model.en.md#create-a-route-in-one-transaction) write once. Expand Express in [Workspace](workspace.en.md) to compare [adjacency, ownership and membership](model.en.md).
- **Practice.** Try [11 short MDB Query examples](examples/README.en.md) with expected results.

## Application models

[Illustrated model catalog](systems/README.en.md)

Each independent model includes a diagram, synthetic data and queries with results. Larger datasets use the [demo server, Workspace](payment.en.md#start-the-demo) and Python 3 with its standard library.

| System | Task | Fragment contents |
| --- | --- | --- |
| [Identity and access management](systems/access.en.md) | Review permissions, inheritance and exceptions across 1,000 cloud projects | An access edge holds paths from a principal to a resource through groups and roles |
| [Master data management](systems/mdm.en.md) | Reconcile source records and check component usage across 2,000 pump models | Product nodes hold bills of materials. Components contain mappings between records |
| [AI knowledge graph](systems/knowledge.en.md) | Assemble context, verify citations and trace dependent materials in a museum archive | A context node holds facts. Each attribution edge contains evidence |
| [Network digital twin](systems/backbone.en.md) | Plan maintenance across 2,000 circuits or try the [small model](systems/twin.en.md) | Each circuit edge holds a physical route with shared crossings |
| [Cloud platform](systems/release.en.md) | Inspect builds and update regional deployments | Deployments contain builds with shared dependencies |
| [Bird migration](systems/biology.en.md) | Compare tracks across seasons | A flight edge contains legs with shared stopovers |
| [Social networks](systems/social.en.md) | Compare contact patterns across projects | Project edges contain people and their interactions |

## MDB Query reference

[All 23 sections and clause order](query.en.md) · [Command and function index](query-index.en.md)

MetagraphDB 6.0.0 supports **MDB Query 0.13**. The MetagraphDB 5.6.1 release supports version 0.12. Check the connected server’s version via [Metadata](grpc.en.md).

| Topic | Sections |
| --- | --- |
| Query structure | [Syntax and names](query.en.md#query-text) · [Parameters](query-parameters.en.md) |
| Reads | [Sources and fields](read.en.md) · [Results, ordering and pagination](query-results.en.md) |
| Computation | [Value types](attribute-types.en.md) · [Expressions and functions](query-expressions.en.md) · [Predicates](query-predicates.en.md) |
| Relationships | [Graph patterns](paths.en.md) · [Paths, weights and degree](query-paths.en.md) |
| Fragments | [Membership and nesting](fragments.en.md) · [Operations and subgraphs](query-fragments.en.md) · [Sets](query-sets.en.md) · [Pattern search](query-fragment-patterns.en.md) |
| Row processing | [Stages and unions](query-pipeline.en.md) · [Collections](query-lambdas.en.md) · [Subqueries](query-subqueries.en.md) · [Groups and aggregates](query-aggregation.en.md) |
| Changes | [Writes and batches](write.en.md) · [Writes from matches](query-writes.en.md) |
| Schema | [Node and edge types](query-types.en.md) · [Views, functions, constraints and catalog](query-catalog.en.md) |
| Verification | [Plans, profiling and diagnostics](query-profile.en.md) |

[EBNF grammar](metagraph-query.en.ebnf) · [Language specification](query-contract.en.md)

## Integration and operations

[Upgrade from 5.6.1 and verify rollback](upgrade-6.en.md).

- [gRPC API](grpc.en.md) covers methods, grpcurl, parameter types and decoding.
- [Configuration](configuration.en.md) covers YAML, environment variables, ports, storage and limits.
- [Server operations](operations.en.md) covers request flow, plans, diagnostics, backups and access.
- [Transactions](transactions.en.md) discusses snapshots, locks, commits, conflicts and retries.
- [Replication](replication.en.md) covers mTLS, log positions, lag and role changes.
- [Development and testing](development.en.md) describes builds, tests, protobuf and GitHub Actions.

## Access control

- [Domains, visibility and graph permissions](domain-rbac.en.md) shows how to expose a master record to CRM and restrict fields.
- [RBAC configuration](domain-rules.en.md) covers first login, users, roles, catalog grants and merging files from multiple directories.
- [Access commands](query-access.en.md) covers domain selection, grants, revocations, and exposing nodes and edges.
- [Pre-deployment checks](domain-rbac-plan.en.md) lists tests, scenarios and performance constraints.
