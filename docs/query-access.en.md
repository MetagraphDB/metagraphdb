# Access control in MDB Query

[Reference](query.en.md) · [RBAC configuration](domain-rules.en.md) · [Permission model](domain-rbac.en.md) · [gRPC](grpc.en.md#protected-calls) · [Русский](query-access.md)

Run the commands in this chapter one at a time through `Query` with [security enabled](domain-rules.en.md). Edit the corresponding YAML files for users and assignments defined there. Use `GRANT` and `REVOKE` for catalog grants. In `combined` mode, both the catalog and the JSON rules must allow each action.

## Sign-in and context

Select a domain in the Workspace sign-in dialog or send the `metagraph-domain` header with each gRPC request. The server checks `USAGE`. If you omit the domain, the server uses the default from the account, which is `public` unless configured otherwise.

| Command | Result |
| --- | --- |
| `SHOW AVAILABLE DOMAINS` | Domains where the signed-in user has `USAGE` |
| `SHOW CURRENT PRIVILEGES` | Catalog grants to the current user’s roles in this domain as JSON rows. File mode returns an empty list. Policies and file rules may further restrict access |
| `SHOW CURRENT USER` | Username or service account name |
| `SHOW CURRENT DOMAIN` | Active domain for the call |
| `SHOW CURRENT ROLES` | User’s roles, including inherited roles |
| `LOGIN` | Exchanges the original credentials for a session key valid for one hour |
| `LOGOUT` | Ends the session identified by the bearer token in the authorization header |

## Users and roles

The following commands apply to [catalog accounts](domain-rules.en.md#catalog-and-first-sign-in). Usernames and role names are case-sensitive.

| Action | Syntax |
| --- | --- |
| Create a user or change a password | `CREATE USER name PASSWORD 'password' [DEFAULT DOMAIN domain]`, `ALTER USER name PASSWORD 'new password'` |
| Create a service account or rotate a token | `CREATE SERVICE ACCOUNT name TOKEN 'token'`, `ALTER SERVICE ACCOUNT name TOKEN 'new token'`. The token must be at least 32 bytes long |
| Disable or enable an account | `ALTER USER name DISABLE`, `ALTER USER name ENABLE` |
| Create a role or grant it to a user or another role | `CREATE ROLE role`, `GRANT role TO recipient` |
| Revoke a role | `REVOKE role FROM recipient`. Other inheritance paths remain in effect |
| Drop an account or role | `DROP USER name`, `DROP SERVICE ACCOUNT name`, `DROP ROLE role`. Remove the role’s assignments before dropping it |

## Data permissions

This example uses a new database with `machine_id: 1` and both sources in `catalog` mode. The operator has created the initial administrator and a [user](#users-and-roles) named `ivan` with no roles. In blocks with several commands, send each command in a separate call. In `public`, the administrator creates two domains and grants Ivan access to the CRM domain.

```sql
CREATE DOMAIN mdm;
CREATE DOMAIN crm;
CREATE ROLE crm_reader;
GRANT USAGE ON DOMAIN crm TO crm_reader;
GRANT crm_reader TO ivan;
```

As the administrator, switch to `mdm`. Create a type and a master record. Permission to reference a type by name and permission to read its instances require separate grants.

```sql
CREATE TYPE mdm.Person ON NODE EXPLICIT (name string, phone string);
WRITE { CREATE NODE OF TYPE Person AS v SET name='Vasya', phone='123'; RETURN v._id };
GRANT USAGE ON TYPE mdm.Person IN DOMAIN crm TO crm_reader;
GRANT READ, READ (name) ON EXPOSED TYPE mdm.Person IN DOMAIN crm TO crm_reader;
```

The `OWNED` scope restricts a grant to objects owned by the domain. `EXPOSED` restricts it to objects exposed by other domains. Without a scope, the grant applies to both classes within the limits set by the owner. The resource can be `NODE`, `EDGE`, `ENTITIES` or an explicit `TYPE`. The [list of permissions](domain-rbac.en.md#permission-scopes) includes separate actions for traversal, fragment expansion and creating references.

## Exposing objects and revoking access

Ivan cannot see the master record until the owner exposes it. In `mdm`, the administrator creates a policy and exposes the node. Use the GraphID returned by `WRITE` if it differs from the one shown.

```sql
CREATE POLICY card ON TYPE mdm.Person ALLOW READ, READ (name, phone);
EXPOSE NODE 'node-1:1' TO DOMAIN crm USING POLICY card;
```

Sign in to `crm` as `ivan` and run the query.

```sql
FROM TYPE(mdm.Person) AS p RETURN p._id, p.name, p.phone
```

The result contains one row with the original GraphID, the name “Vasya” and `NULL` in the phone column. The policy allows both fields. The role grants access only to the name. For an edge, use `EXPOSE EDGE` with an edge policy. Both endpoints must be visible in the target domain.

The administrator in `mdm` can change the policy for all associated exposures at once or revoke an individual exposure.

```sql
ALTER POLICY card ON TYPE mdm.Person ALLOW READ, READ (name);
UNEXPOSE NODE 'node-1:1' FROM DOMAIN crm;
DROP POLICY card;
```

After `UNEXPOSE`, Ivan’s query returns zero rows. The original record remains in `mdm`. The command `DROP DOMAIN name RESTRICT` drops a domain only after its dependencies have been removed.

## Diagnostics

With `audit` or `manage_catalog` permission, you can run `SHOW USERS`, `SHOW ROLES`, `SHOW DOMAINS`, `SHOW POLICIES`, `SHOW GRANTS FOR role` and `SHOW EFFECTIVE PRIVILEGES FOR user`. The last two commands list catalog grants.

With the same permissions, use `SHOW EXPOSURES` for objects exposed by the active domain and `SHOW INCOMING EXPOSURES` for objects exposed to it. Each JSON row gives the GraphID `id`, owner domain `owner`, target domain `domain` and policy name `policy`.

To check the actual access decision before revoking the exposure, run the following query in `crm` as an auditor with `audit` permission.

```sql
EXPLAIN ACCESS FOR ivan READ (phone) ON NODE 'node-1:1'
```

The result is `allowed=false`. To check access to the name, replace `phone` with `name`. In file mode the result also identifies the revision and the first matching rule or reports that no rule matched.
