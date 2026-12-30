# MDB Query 0.13 index

[Reference by topic](query.en.md) · [Grammar](metagraph-query.en.ebnf) · [Diagnostics](query-profile.en.md#error-codes) · [Русский](query-index.md)

Each form links to its own rules. For example, `COLLECT(x)` aggregates rows while `COLLECT { … }` evaluates a subquery. Use **Ctrl+F** or Find on Page on mobile.

[A](#a) · [B](#b) · [C](#c) · [D](#d) · [E](#e) · [F](#f) · [G](#g) · [H](#h) · [I](#i) · [K](#k) · [L](#l) · [M](#m) · [N](#n) · [O](#o) · [P](#p) · [R](#r) · [S](#s) · [T](#t) · [U](#u) · [W](#w) · [Y](#y)

## Symbols and fields

| Syntax | Section |
|---|---|
| `>>`, `<<` | [Nesting](fragments.en.md#nesting-operators) · [Writing](write.en.md#writing-nested-objects) |
| `//`, `'…'`, `\`, `\uXXXX` | [Comments and strings](query.en.md#literals-and-comments) |
| `$name` | [Query parameter](query-parameters.en.md) |
| `.`, `_id`, `_from`, `_to`, `_fragment`, `_owner`, `_properties` | [Object fields](read.en.md#system-fields) |
| `+`, `-`, `*`, `/`, `%` | [Arithmetic](query-expressions.en.md#arithmetic) |
| `=`, `<>`, `!=`, `<`, `<=`, `>`, `>=` | [Comparisons](query-predicates.en.md#comparisons) |
| `(n)-[e]->(m)`, `(n)<--(m)`, `:Type` | [Directions and names](paths.en.md#directed-patterns) and [types](paths.en.md#node-and-edge-types) |
| `--`, `-[e]-`, `{min,max}` | [Path direction and depth](query-paths.en.md#direction-and-depth) |
| `[a,b]`, `{key:x}` | [Lists and maps](query-lambdas.en.md#lists-and-maps) |
| `(FROM …)` | [Scalar subquery](query-subqueries.en.md#scalar-and-parentheses) |

## A

[`ABS`](query-expressions.en.md#abs-and-round) · [`ACYCLIC`](query-paths.en.md#acyclic) · [`ADD TYPE`](query-types.en.md#assigning-or-removing-an-explicit-type) · [`ADD … TO`](write.en.md#changing-membership) · [`ALL`](query-lambdas.en.md#any-all-none-and-single) · [`ALL SHORTEST PATHS`](query-paths.en.md#shortest-and-all-shortest) · [`ALTER POLICY`](query-access.en.md#exposing-objects-and-revoking-access) · [`ALTER SERVICE ACCOUNT`](query-access.en.md#users-and-roles) · [`ALTER USER`](query-access.en.md#users-and-roles) · [`AND`](query-predicates.en.md#logic-and-unknown-results) · [`ANY`](query-lambdas.en.md#any-all-none-and-single) · [`AS`](query.en.md#names-and-scope) · [`ASC`](query-results.en.md#order-by) · [`AVG`](query-aggregation.en.md#sum-and-avg)

## B

[`BETWEEN`](query-predicates.en.md#between) · [`BOOL`](attribute-types.en.md#strings-bytes-and-booleans) · [`BOUNDARY_EDGES`](query-fragments.en.md#boundaries-and-subgraphs) · [`BYTES`](attribute-types.en.md#strings-bytes-and-booleans)

## C

[`CALL`](query-subqueries.en.md#call) · [`CASCADE`](write.en.md#deletion) · [`CASE WHEN THEN ELSE END`](query-expressions.en.md#case) · [`CHECK`](query-catalog.en.md#check) · [`COALESCE`](query-expressions.en.md#coalesce) · [`COLLECT { … }`](query-subqueries.en.md#collect-with-braces) · [`COLLECT(x)`](query-aggregation.en.md#collect) · [`COMMON_ANCESTORS`](query-fragments.en.md#depth-and-chains) · [`CONTAINING`](fragments.en.md#reverse-lookup) · [`CONTAINS`](query-predicates.en.md#string-matching) · [`CONTAINS ALL`](query-sets.en.md#contains-all) · [`CONTAINS ANY`](query-sets.en.md#contains-any-and-intersects) · [`CONTAINS EXACTLY`](query-sets.en.md#contains-exactly) · [`CONTAINS NONE`](query-sets.en.md#contains-none) · [`CONTAINS PATTERN`](query-fragment-patterns.en.md#contains-pattern) · [`COPY`](query-writes.en.md#copy) · [`COST`](query-paths.en.md#path-functions) · [`COUNT { MATCH … }`](paths.en.md#counting-matches) · [`COUNT(*)`](query-aggregation.en.md#count) · [`COUNT(DISTINCT_x)`](query-aggregation.en.md#count) · [`COUNT(x)`](query-aggregation.en.md#count) · [`CREATE CONSTRAINT`](query-catalog.en.md#property-constraints) · [`CREATE DOMAIN`](query-access.en.md#data-permissions) · [`CREATE EDGE`](write.en.md#creating-nodes-and-edges) · [`CREATE FRAGMENT`](write.en.md#ownership-and-membership) · [`CREATE FUNCTION`](query-catalog.en.md#create-function) · [`CREATE NODE`](write.en.md#creating-nodes-and-edges) · [`CREATE POLICY`](query-access.en.md#exposing-objects-and-revoking-access) · [`CREATE ROLE`](query-access.en.md#users-and-roles) · [`CREATE SERVICE ACCOUNT`](query-access.en.md#users-and-roles) · [`CREATE TYPE`](query-types.en.md#create-type) · [`CREATE USER`](query-access.en.md#users-and-roles) · [`CREATE VIEW`](query-catalog.en.md#create-view) · [`CYCLE`](query-paths.en.md#cycle)

## D

[`DATE`](attribute-types.en.md#date-and-time) · [`DATETIME`](attribute-types.en.md#date-and-time) · [`DAY`](query-expressions.en.md#date-and-time) · [`DECIMAL`](attribute-types.en.md#numbers) · [`DEGREE`](query-paths.en.md#node-degree) · [`DELETE`](write.en.md#deletion) · [`DESC`](query-results.en.md#order-by) · [`DIRECTLY`](fragments.en.md#reverse-lookup) · [`DISTINCT`](query-results.en.md#distinct) · [`DISTINCT(xs)`](query-lambdas.en.md#distinct-and-list_distinct) · [`DROP CONSTRAINT`](query-catalog.en.md#drop) · [`DROP DOMAIN`](query-access.en.md#exposing-objects-and-revoking-access) · [`DROP FUNCTION`](query-catalog.en.md#drop) · [`DROP POLICY`](query-access.en.md#exposing-objects-and-revoking-access) · [`DROP ROLE`](query-access.en.md#users-and-roles) · [`DROP SERVICE ACCOUNT`](query-access.en.md#users-and-roles) · [`DROP TYPE`](query-catalog.en.md#drop) · [`DROP USER`](query-access.en.md#users-and-roles) · [`DROP VIEW`](query-catalog.en.md#drop) · [`DURATION`](attribute-types.en.md#date-and-time)

## E

[`EACH WHERE`](query-paths.en.md#each-where) · [`EDGE`](read.en.md#node-edge-and-fragment) · [`EDGE(id)`](read.en.md#lookup-by-graphid) · [`EDGES`](query-paths.en.md#path-functions) · [`ENDS WITH`](query-predicates.en.md#string-matching) · [`ENTITIES`](read.en.md#entities) · [`EXCEPT`](query-pipeline.en.md#union-union-all-intersect-and-except) · [`EXISTS`](query-subqueries.en.md#exists-and-not-exists) · [`EXISTS { IN FRAGMENT … }`](query-fragment-patterns.en.md#nested-match) · [`EXISTS { MATCH … }`](paths.en.md#testing-for-existence) · [`EXPLAIN`](query-profile.en.md#explain) · [`EXPLAIN ACCESS`](query-access.en.md#diagnostics) · [`EXPLAIN ANALYZE`](query-profile.en.md#profile-and-explain-analyze) · [`EXPLAIN WRITE`](query-profile.en.md#write-plan) · [`EXPLICIT`](query-types.en.md#create-type) · [`EXPOSE`](query-access.en.md#exposing-objects-and-revoking-access)

## F

[`FALSE`](query.en.md#literals-and-comments) · [`FILTER`](query-lambdas.en.md#filter-and-map) · [`FLATTEN`](query-lambdas.en.md#flatten) · [`FLOAT`](attribute-types.en.md#numbers) · [`FLOAT64`](attribute-types.en.md#numbers) · [`FOR`](write.en.md#ownership-and-membership) · [`FRAGMENT`](read.en.md#node-edge-and-fragment) · [`FRAGMENT(id)`](read.en.md#lookup-by-graphid) · [`FRAGMENT_BY_ID(id)`](read.en.md#lookup-by-graphid) · [`FRAGMENT_CHAIN`](query-fragments.en.md#depth-and-chains) · [`FRAGMENT_CYCLE`](query-fragments.en.md#detecting-cycles) · [`FRAGMENT_OCCURRENCES`](fragments.en.md#descendants-and-occurrences) · [`FROM`](read.en.md#sources) · [`FROM TYPE`](query-types.en.md#from-type) · [`FROM VIEW`](query-catalog.en.md#create-view)

## G

[`GRANT`](query-access.en.md#data-permissions) · [`GRAPH_ID`](attribute-types.en.md#graphid) · [`GROUP BY`](query-aggregation.en.md#group-by)

## H

[`HAS_FRAGMENT_CYCLE`](query-fragments.en.md#detecting-cycles) · [`HAS_PROPERTY`](query-predicates.en.md#property-existence) · [`HAVING`](query-aggregation.en.md#having) · [`HOUR`](query-expressions.en.md#date-and-time)

## I

[`IF EXISTS`](query-writes.en.md#conditional-mutations-and-maps) · [`IF NOT EXISTS`](query-writes.en.md#conditional-mutations-and-maps) · [`IN`](query-predicates.en.md#in) · [`IN (FROM …)`](query-subqueries.en.md#in-and-not-in) · [`IN FRAGMENT`](fragments.en.md#matching-within-a-fragment) · [`IN HIERARCHY OF`](fragments.en.md#descendants-and-occurrences) · [`INCOMING_EDGES`](query-fragments.en.md#boundaries-and-subgraphs) · [`INT`](attribute-types.en.md#numbers) · [`INT64`](attribute-types.en.md#numbers) · [`INTERSECT`](query-pipeline.en.md#union-union-all-intersect-and-except) · [`INTERSECTS`](query-sets.en.md#contains-any-and-intersects) · [`IN_DEGREE`](query-paths.en.md#node-degree) · [`IS MISSING`](query-predicates.en.md#property-existence) · [`IS NOT MISSING`](query-predicates.en.md#property-existence) · [`IS NOT NULL`](query-predicates.en.md#property-existence) · [`IS NOT TYPE`](query-types.en.md#is-type) · [`IS NULL`](query-predicates.en.md#property-existence) · [`IS TYPE`](query-types.en.md#is-type) · [`IS_SUBSET`](query-fragments.en.md#testing-set-relationships)

## K

[`KEY`](query-writes.en.md#creating-objects-by-key)

## L

[`LENGTH`](query-expressions.en.md#length) · [`LET`](write.en.md#referencing-existing-objects) · [`LIKE`](query-predicates.en.md#like) · [`LIMIT`](query-results.en.md#limit-and-offset) · [`LIST_DISTINCT`](query-lambdas.en.md#distinct-and-list_distinct) · [`LOGIN`](query-access.en.md#sign-in-and-context) · [`LOGOUT`](query-access.en.md#sign-in-and-context) · [`LOWER`](query-expressions.en.md#lower-and-upper)

## M

[`MAP`](query-lambdas.en.md#filter-and-map) · [`MATCH`](paths.en.md#directed-patterns) · [`MATCH (n:T)`](paths.en.md#node-and-edge-types) · [`MATCH MEMBER`](fragments.en.md#direct-membership) · [`MATCH in WRITE`](query-writes.en.md#updating-each-target-once) · [`MATCH … ADD TYPE`](query-writes.en.md#assigning-and-removing-types-by-selection) · [`MATCH … REMOVE TYPE`](query-writes.en.md#assigning-and-removing-types-by-selection) · [`MAX`](query-aggregation.en.md#min-and-max) · [`MAX DEPTH`](fragments.en.md#descendants-and-occurrences) · [`MEMBER`](fragments.en.md#direct-membership) · [`MEMBERS`](fragments.en.md#direct-membership) · [`MEMBER_DIFFERENCE`](query-fragments.en.md#comparing-direct-member-sets) · [`MEMBER_INTERSECTION`](query-fragments.en.md#comparing-direct-member-sets) · [`MEMBER_SYMMETRIC_DIFFERENCE`](query-fragments.en.md#comparing-direct-member-sets) · [`MEMBER_UNION`](query-fragments.en.md#comparing-direct-member-sets) · [`MERGE`](query-writes.en.md#creating-objects-by-key) · [`METAGRAPH`](read.en.md#metagraph) · [`MIN`](query-aggregation.en.md#min-and-max) · [`MINUTE`](query-expressions.en.md#date-and-time) · [`MONTH`](query-expressions.en.md#date-and-time) · [`MOVE`](query-writes.en.md#move)

## N

[`NESTED IN`](fragments.en.md#descendants-and-occurrences) · [`NODE`](read.en.md#node-edge-and-fragment) · [`NODE(id)`](read.en.md#lookup-by-graphid) · [`NODES`](query-paths.en.md#path-functions) · [`NONE`](query-lambdas.en.md#any-all-none-and-single) · [`NOT`](query-predicates.en.md#logic-and-unknown-results) · [`NOT EXISTS`](query-subqueries.en.md#exists-and-not-exists) · [`NOT IN`](query-predicates.en.md#in) · [`NOT NULL`](query-catalog.en.md#not-null) · [`NULL`](attribute-types.en.md#null-and-nullable) · [`NULLABLE`](attribute-types.en.md#null-and-nullable) · [`NULLIF`](query-expressions.en.md#nullif)

## O

[`OCCURRENCE`](fragments.en.md#descendants-and-occurrences) · [`OF TYPE`](query-types.en.md#of-type) · [`OFFSET`](query-results.en.md#limit-and-offset) · [`ON`](query-catalog.en.md#property-constraints) · [`OPTIONAL MATCH`](query-pipeline.en.md#match-and-optional-match) · [`OR`](query-predicates.en.md#logic-and-unknown-results) · [`ORDER BY`](query-results.en.md#order-by) · [`ORDER BY and cursor`](query-results.en.md#keyset-pagination) · [`OUTGOING_EDGES`](query-fragments.en.md#boundaries-and-subgraphs) · [`OUT_DEGREE`](query-paths.en.md#node-degree) · [`OVERLAPS`](query-fragments.en.md#testing-set-relationships)

## P

[`PROFILE`](query-profile.en.md#profile-and-explain-analyze)

## R

[`REDUCE`](query-lambdas.en.md#reduce) · [`REGEX`](query-predicates.en.md#regex) · [`REMOVE TYPE`](query-types.en.md#assigning-or-removing-an-explicit-type) · [`REMOVE property`](write.en.md#removing-a-property) · [`REMOVE … FROM`](write.en.md#changing-membership) · [`REQUIRE`](query-catalog.en.md#property-constraints) · [`RETURN`](query-results.en.md#return) · [`RETURN DISTINCT`](query-results.en.md#distinct) · [`REVOKE`](query-access.en.md#users-and-roles) · [`REWIRE`](query-writes.en.md#rewire) · [`ROUND`](query-expressions.en.md#abs-and-round) · [`rowBatch`](write.en.md#batch-writes)

## S

[`SAME_MEMBERS`](query-fragments.en.md#testing-set-relationships) · [`SCALAR`](query-subqueries.en.md#scalar-and-parentheses) · [`SECOND`](query-expressions.en.md#date-and-time) · [`SET`](write.en.md#setting-multiple-properties-in-one-command) · [`SHORTEST`](query-paths.en.md#shortest-and-all-shortest) · [`SHORTEST PATH`](query-paths.en.md#shortest-and-all-shortest) · [`SHOW CONSTRAINTS`](query-catalog.en.md#inspecting-the-schema) · [`SHOW AVAILABLE DOMAINS`](query-access.en.md#sign-in-and-context) · [`SHOW CURRENT DOMAIN`](query-access.en.md#sign-in-and-context) · [`SHOW CURRENT PRIVILEGES`](query-access.en.md#sign-in-and-context) · [`SHOW CURRENT ROLES`](query-access.en.md#sign-in-and-context) · [`SHOW CURRENT USER`](query-access.en.md#sign-in-and-context) · [`SHOW DOMAINS`](query-access.en.md#diagnostics) · [`SHOW EFFECTIVE PRIVILEGES`](query-access.en.md#diagnostics) · [`SHOW EXPOSURES`](query-access.en.md#diagnostics) · [`SHOW FUNCTIONS`](query-catalog.en.md#inspecting-the-schema) · [`SHOW GRANTS`](query-access.en.md#diagnostics) · [`SHOW INCOMING EXPOSURES`](query-access.en.md#diagnostics) · [`SHOW POLICIES`](query-access.en.md#diagnostics) · [`SHOW PROPERTIES`](query-catalog.en.md#show-properties) · [`SHOW PROPERTIES EDGE`](query-catalog.en.md#show-properties) · [`SHOW PROPERTIES NODE`](query-catalog.en.md#show-properties) · [`SHOW ROLES`](query-access.en.md#diagnostics) · [`SHOW SCHEMA`](query-catalog.en.md#inspecting-the-schema) · [`SHOW TYPES`](query-catalog.en.md#inspecting-the-schema) · [`SHOW USERS`](query-access.en.md#diagnostics) · [`SHOW VIEWS`](query-catalog.en.md#inspecting-the-schema) · [`SINGLE`](query-lambdas.en.md#any-all-none-and-single) · [`SIZE`](fragments.en.md#checking-for-matches-and-counting) · [`STARTS WITH`](query-predicates.en.md#string-matching) · [`STRING`](attribute-types.en.md#strings-bytes-and-booleans) · [`SUBGRAPH`](query-fragments.en.md#subgraph) · [`SUBSET OF`](query-sets.en.md#subset-of-and-negation) · [`SUM`](query-aggregation.en.md#sum-and-avg)

## T

[`TRAIL`](query-paths.en.md#trail) · [`TRANSITIVELY`](fragments.en.md#reverse-lookup) · [`TRUE`](query.en.md#literals-and-comments) · [`TYPE of a property`](query-catalog.en.md#type) · [`TYPEOF`](query-fragments.en.md#from-members-to-connections) · [`TYPES`](query-types.en.md#types)

## U

[`UNEXPOSE`](query-access.en.md#exposing-objects-and-revoking-access) · [`UNION`](query-pipeline.en.md#union-union-all-intersect-and-except) · [`UNION ALL`](query-pipeline.en.md#union-union-all-intersect-and-except) · [`UNIQUE`](query-catalog.en.md#unique) · [`UNWIND`](query-pipeline.en.md#unwind) · [`UPDATE`](write.en.md#setting-multiple-properties-in-one-command) · [`UPPER`](query-expressions.en.md#lower-and-upper)

## W

[`WALK`](query-paths.en.md#walk) · [`WEIGHT BY`](query-paths.en.md#weighted-search) · [`WHERE`](query-predicates.en.md#where) · [`WITH`](query-pipeline.en.md#with) · [`WITH DEPTH`](fragments.en.md#descendants-and-occurrences) · [`WITH MEMBERS`](write.en.md#ownership-and-membership) · [`WITH MEMBERS { … }`](query-writes.en.md#selecting-members-for-a-fragment) · [`WRITE`](write.en.md#write-block) · [`WRITE FOR`](write.en.md#batch-writes)

## Y

[`YEAR`](query-expressions.en.md#date-and-time)

[Back to top](#mdb-query-013-index) · [All topics](query.en.md)
