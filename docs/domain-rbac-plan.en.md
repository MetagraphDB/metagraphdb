# Domain and RBAC test plan

[Specification](domain-rbac.en.md) · [Server configuration](domain-rules.en.md) · [Русский](domain-rbac-plan.md)

## Automated checks

| Layer | Coverage |
| --- | --- |
| [Configuration](../lib/config/security_test.go) | Mode selection, required settings, relative paths and reload interval. |
| [First sign-in](../service/metadb/bootstrap_test.go) | All six combinations of user and permission sources, password persistence across catalog restarts, disabling a user in YAML and conflicting secrets. |
| [File sources](../lib/security/files_test.go) | Merging by name, inheritance, disabling accounts, conflicts, cycles, regular expressions, rule order and denial on errors. |
| [Service](../service/metadb/security_test.go) | Passwords, service tokens, sessions and roles. Catalog, file and combined modes. Reload failure and recovery, revocation during concurrent reads. |
| Graph | `TestDomainRBAC` covers both Pebble layouts and both key variants. `TestDomainMDMSplit` moves a source identifier between two master records. `TestEdgeProjection` checks both endpoints, traversals and the edge’s fragment. |
| Writes and catalog | Typed creation, rollback when a second change is denied, cross-domain cascades, identical names, function calls and views. Reopening the database and reading from an unprotected replica. |

```bash
go build -o build/out ./cmd
go test ./...
go test -race ./lib/config ./lib/security ./service/metadb -run 'Test(Security|FileSecurity|MergeRules|RejectInvalidFiles|Domain|Bootstrap|EdgeProjection)'
go test ./service/metadb -run '^$' -bench BenchmarkSecurityProjection -benchmem
node --test cmd/workspace/*.test.js
```

## Pre-deployment checks

1. Restore a backup to a separate data directory, enable TLS and test sign-in. Verify the existing nodes, edges and definitions in `public`.
2. Check current roles and the output of `EXPLAIN ACCESS` against actual owner policies. Run the applicable cases in the matrix on customer data.
3. Test file replacement on a running server, disabling users and access on the primary after replica promotion.
4. Measure latency and memory use on the target graph. The server serializes protected calls. For simple lookups of one node or edge by ID returning the ID and named properties, the server checks only that object, its fields and edge endpoint visibility. Other reads, including traversals and complex expressions, still scan the database to build a temporary visible subgraph. Cancellation interrupts admission waits in Query and Metadata. Changes to owners and exposures rewrite the entire security catalog document. Run a load test in addition to the 100-node microbenchmark.

## Acceptance matrix

| No. | Action | Expected result |
| --- | --- | --- |
| 1 | In mdm, include visible C in the fragment of V without exposing V to CRM | C is accessible. CRM cannot see V, its fragment or the reverse link. |
| 2 | Expose V with its name and phone number. Grant the role access to the name only | The original GraphID and name are visible. The phone number is absent and P stays hidden. |
| 3 | Have the same user select HR and then CRM | The salary is accessible only in HR. Permissions and results stay within their own contexts. |
| 4 | With V and O visible, query K and W in CRM | Only K is accessible. Hiding O also hides K, its adjacency and the path through it. |
| 5 | Open the fragment of W in HR, then hide one endpoint of W | Initially only permitted source relationships are visible. Then W and its fragment disappear even from ID lookups. |
| 6 | With EXPAND in CRM, compare the membership of V, COUNT and reverse membership lookups | C is the only member shown. H is hidden. Revoking EXPAND leaves V visible without a fragment link. |
| 7 | Look for the salary through a filter, sorting, a type, a function and a nested VIEW | Both the existence and the value of the field remain private. A permitted VIEW joins the name from V and the ID from C without writing new fields. |
| 8 | Try to delete V through CRM, expose it again or change its type | Access is denied. Creating a CRM-owned K requires CREATE and REFERENCES on both endpoints. |
| 9 | Delete V in mdm while K in crm depends on it, without cascade permissions | The server denies the request without revealing details about K. Nodes, edges, membership and exposures remain intact. |
| 10 | During a split, hide V in CRM, move C to P and explicitly expose P | Of these three objects, only the original C is visible until P is exposed. P then appears with C. HR retains its previous access to V. |
| 11 | Remove one of two inheritance paths, then disable the user | The independent permission remains effective until the account is disabled. The previous session then stops working. |
| 12 | Repeat a read on a lagging replica after revocation | The replica rejects the request until it can confirm that permissions are current. |
| 13 | In crm, query `mdm.Person` with USAGE on the type and no USAGE on the mdm domain | Only instances allowed in crm are visible. The user cannot select mdm. Without USAGE on the type, the query is unavailable. |
| 14 | Create two nodes of type `public.Address`, one in crm and one in hr | The type has one definition domain. Each node has its own owner. Sharing the type creates no exposures. |
| 15 | Define `crm.Account` and `finance.Account`, then call a saved VIEW from another domain | An unqualified name in a new query selects the local type. The VIEW keeps its original binding. The server checks the caller’s permissions. |
| 16 | Migrate a legacy database to public, then try to drop a type that crm depends on | Existing queries work in public with the required grants. Dropping the type is blocked until the dependency is removed. |
| 17 | In file mode, run the example as ivan and ext_olga, then swap the last two rules | Initially only ivan sees the phone number. After the swap both see it if the MDM policy allows it. |
| 18 | Test combined mode with a grant only in the catalog, only in the file, then in both. Revoke the exposure | Access requires both permissions and an active exposure. Permissions from unrelated domains or roles cannot fill the gaps. |
| 19 | In file mode, test an empty array, an inherited role, a direct user rule and a resource GRANT | An empty array denies access. Role and user rules apply in file order. The server rejects the resource GRANT. |
| 20 | Supply an unknown field, repeated id, duplicate key, invalid action or malformed regular expression | The API stays closed at startup. On reload, new requests are blocked until a corrected file loads. The server never falls back to catalog mode. |
| 21 | Replace the file on a running server with an active session and a warm cache | After revocation takes effect, prior decisions are unavailable. The audit log identifies the revision and rule. A single read uses one version throughout. |
| 22 | Allow an edge and a VIEW, hide one endpoint and deny read access to a field | The edge is hidden and the VIEW keeps the field private. |

## After the first release

Separate decisions are needed on SEARCH_PATH for name resolution, reading multiple domains in one query, delegating updates to source fields, transferring ownership and automating exposures in response to confirmed MDM events. Local attributes on exposures and new TCL commands are outside the plan.
