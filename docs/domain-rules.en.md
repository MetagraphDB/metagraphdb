# RBAC configuration

[Domain model](domain-rbac.en.md) · [Example CRM rules](domain-rules.example.json) · [Tests](domain-rbac-plan.en.md) · [Русский](domain-rules.md)

## Running locally without certificates

To start a new database, run these commands in Bash from the repository root. Enter a nonempty password of your choice. The default username is `admin`. The server generates the password hash for you.

```bash
go build -o build/out ./cmd
export MDB_SECURITY_ENABLED=true
export MDB_SECURITY_TLS_ENABLED=false
export MDB_ADMIN_USER=admin
read -rsp 'Administrator password: ' MDB_ADMIN_PASSWORD
printf '\n'
export MDB_ADMIN_PASSWORD
./build/out -config config.yaml
```

With [config.yaml](../config.yaml) the server listens on `127.0.0.1:8001`. Without a YAML file, the default port is `8000`. In another terminal, run `go run ./cmd/workspace -connection 127.0.0.1:8001`. Open [Workspace](http://localhost:3000/?lang=en), choose **Sign in…** from the connection menu, clear the checkbox for TLS between Workspace and the database, and enter your username and password. Run `SHOW CURRENT USER` to verify your sign-in.

**Without TLS, passwords, tokens and data travel in plaintext.** With RBAC enabled in this mode, the server listens only on `127.0.0.1` by default. Use TLS for external connections. The replication channel has its own mandatory mTLS settings.

## Where the administrator account is stored

- **`identities.mode=catalog`**. At first startup the server writes a user with an Argon2id password hash and the `public` domain to Pebble. After shutdown, you can run `unset MDB_ADMIN_PASSWORD`. Keep the RBAC and TLS settings for subsequent starts. Bootstrap variables leave the existing administrator’s username and password unchanged.
- **`identities.mode=file`**. Supply the password at every startup. The server keeps the hash in memory and adds the user to each file snapshot without writing the user to Pebble or YAML. You can assign roles in `bindings.yaml`. An entry with the same name in `users.yaml` can specify roles, a domain and `enabled: false`. A second password or token source causes an error. For entirely file-based user management, you can still define the account and its hash exclusively in YAML and set `bootstrap_user` to the account name.

**Permissions depend on `access_control.mode`.** In `catalog` mode, the administrator has all catalog privileges. In `file` mode, only JSON rules apply. In `combined` mode, file rules also limit the administrator. Sign-in requires `usage` on the selected domain.

### File mode example

Use the environment variables from the local startup example, including the password. Before starting the server, set a separate data directory and create the rules. This example lets you sign in to `public` and run `SHOW USERS`. Grant additional permissions for other actions.

```bash
export MDB_SYSTEM_PEBBLE_DIRPATH=./data/file-example
export MDB_SECURITY_IDENTITIES_MODE=file
export MDB_SECURITY_ACCESS_CONTROL_MODE=file
export MDB_SECURITY_CONFIG_DIR="$(mktemp -d)"
cat > "$MDB_SECURITY_CONFIG_DIR/rules.json" <<'JSON'
{
  "version": 1,
  "rules": [
    {"id":"enter","user":"admin","resource":"domain","domain":"public","actions":["usage"],"effect":"allow"},
    {"id":"inspect","user":"admin","resource":"system","actions":["audit"],"effect":"allow"}
  ]
}
JSON
./build/out -config config.yaml
```

For a permanent installation, replace the temporary directory with the directory containing your rules. To combine catalog permissions with file-based users, set `MDB_SECURITY_ACCESS_CONTROL_MODE=catalog` and use a directory with YAML files and no `rules.json`.

## Server configuration

You can set every RBAC option through the environment, even without a configuration file. Environment variables take precedence over YAML. A new database runs without authentication if security settings are absent. The `security` section from version 5.6.0 still enables RBAC with TLS. For a local instance you can set `security: {enabled: true, tls: {enabled: false}}` in YAML. Supply the password through the environment.

| Variable | YAML field | Value or purpose |
| --- | --- | --- |
| `MDB_SECURITY_ENABLED` | `security.enabled` | `true` enables RBAC. With security disabled, the server rejects administrator credentials. |
| `MDB_SECURITY_TLS_ENABLED` | `security.tls.enabled` | Defaults to `true` with RBAC. Only an explicit `false` disables TLS. |
| `MDB_SECURITY_CERT_FILE`, `MDB_SECURITY_KEY_FILE` | `security.cert_file`, `security.key_file` | Certificate and key for the gRPC server when TLS is enabled. |
| `MDB_SYSTEM_HOST`, `MDB_SYSTEM_PORT` | `system.host`, `system.port` | gRPC address and port. See [running in Docker](getting-started.en.md#docker). |
| `MDB_ADMIN_USER` or `MDB_SECURITY_BOOTSTRAP_USER` | `security.bootstrap_user` | Name of the first user. The longer variable name takes precedence if both are set. |
| `MDB_ADMIN_PASSWORD` | — | Plaintext password for the first user. There is no default password. |
| `MDB_SECURITY_BOOTSTRAP_PASSWORD_ENV` | `security.bootstrap_password_env` | Name of an alternative password variable to use in place of `MDB_ADMIN_PASSWORD`. |
| `MDB_SECURITY_BOOTSTRAP_HASH_ENV` | `security.bootstrap_hash_env` | Name of a variable containing a precomputed Argon2id hash. Defaults to `MDB_ADMIN_HASH` in `catalog` mode. In `file` mode, enable administrator hash import explicitly to preserve YAML references. |
| `MDB_SECURITY_IDENTITIES_MODE` | `security.identities.mode` | The default, `catalog`, uses Query for management. In `file` mode the server reads accounts, roles and assignments from YAML. |
| `MDB_SECURITY_ACCESS_CONTROL_MODE` | `security.access_control.mode` | `catalog` (default), `file` or `combined`. |
| `MDB_SECURITY_CONFIG_DIR` | `security.config_dir` | Required for any file-based source. Access control in `file` or `combined` mode requires `rules.json`. |
| `MDB_SECURITY_RECURSIVE` | `security.recursive` | Defaults to `false`. Enable to scan subdirectories. |
| `MDB_SECURITY_REFRESH_PERIOD` | `security.refresh_period` | File refresh interval. Defaults to `30s`. Must be a positive duration. |

Supply either a password or a hash. If both secrets are set when the server creates the user, it stops with an error. Restrict access to the process environment. Keep secrets out of Git, startup commands and logs.

Back up an existing database before enabling security. Keep `system.clear_on_start: false`. At first startup the server writes a security marker and the catalog to Pebble. Existing entities and unqualified definitions belong to `public`. The server then prevents the same database from starting with security disabled.

This YAML example uses TLS and file-based sources. Relative paths resolve from the directory containing the configuration file.

```yaml
security:
  enabled: true
  tls: {enabled: true}
  cert_file: tls/server.crt
  key_file: tls/server.key
  identities: {mode: file}
  access_control: {mode: file}
  config_dir: security
  recursive: true
  refresh_period: 30s
```

The database stores domains, definitions, owner policies and exposures in every mode. The server has read-only access to the selected file source. The operator controls its contents, directory permissions and deployment of files from Git.

## Example with Vasya

This example uses files for both sources in a database with `mdm` and `crm` already configured. Rules cannot create domains or expose nodes. First configure the [owner policy and exposure](domain-rbac.en.md#6-crm-configuration-example) or grant administrative permissions to a dedicated role.

```text
security/
  common/users.yaml
  common/roles.yaml
  crm/roles.yaml
  crm/bindings.yaml
  crm/rules.json
```

`common/users.yaml` defines individual users and a service account. Environment variables hold the hashes. `password_hash_env` points to an Argon2id PHC string using version 19, parameters `m=65536,t=3,p=1`, a 16-byte salt and a 32-byte result in unpadded Base64. `token_hash_env` requires the SHA-256 hash of a random token as 64 hexadecimal characters. Supply the original token to the client.

```yaml
users:
  - name: ivan
    default_domain: crm
    password_hash_env: IVAN_HASH
  - name: ext_olga
    default_domain: crm
    password_hash_env: OLGA_HASH
  - name: crm_sync
    kind: service
    default_domain: crm
    token_hash_env: CRM_SYNC_HASH
    roles: [crm_reader]
```

`common/roles.yaml` defines the base roles.

```yaml
roles:
  - name: staff
  - name: operators
    inherits: [staff]
```

`crm/roles.yaml` extends the role with the same name.

```yaml
roles:
  - name: crm_reader
  - name: operators
    inherits: [crm_reader]
```

`crm/bindings.yaml` binds users to roles.

```yaml
bindings:
  - role: operators
    users: [ivan]
  - role: crm_reader
    users: [ext_olga]
```

Use the [sample JSON](domain-rules.example.json) for `crm/rules.json`. If MDM exposes Vasya’s name and phone number, Ivan sees both fields. For Olga, the rule denying access to the phone number matches first. Other MDM nodes without an exposure stay hidden. To expand Vasya’s fragment, both the role and the policy must also allow `expand`.

## Merging files and selecting a rule

The loader reads only the four filenames listed above. It merges users and roles by case-sensitive name and removes duplicates from the lists of roles, inherited roles and assignments. Any `enabled: false` entry disables the user. Each user requires exactly one hash source. Loading fails on conflicting nonempty values for account kind, default domain or role description, on cycles or on assignments with missing references. The loader checks references after merging the files.

Each JSON file contains `version: 1` and a `rules` array. Each `id` must be unique across the directory tree. The first match determines the result. Rules are evaluated in ascending integer `priority` (default 0), then by path in lexicographic order, then by position in the file. To apply a general denial first across all directories, give it a lower numeric priority. If no rule matches, the server denies the action.

All specified conditions within a rule must match. You can use `user` or `user_regex` (Go RE2 matching the full name), `role` including inherited roles, the active `domain` and `resource`. For nodes and edges you can narrow the match by `scope` (`owned` or `exposed`), the `owner` domain and the fully qualified explicit `type`. Use `name` for named objects. Omitted conditions leave the rule unrestricted along that dimension. Set `effect` to `allow` or `deny` and supply a nonempty `actions` array.

| Resource | Actions |
| --- | --- |
| `node`, `edge` | `read`, `read_field`, `update_field`, `create`, `delete`, `expand`, `references`, `include`, `exclude`, `alter_structure`, `assign_type`, `expose`, `unexpose`, `grant`, `revoke`. Edges also support `traverse`. |
| `domain`, `type`, `view`, `function`, `constraint`, `policy` | `create`, `alter`, `drop`, `grant`, `revoke` where the corresponding commands are supported. Domains and types also support `usage`, views support `read` and functions support `execute`. |
| `user`, `role` | `create`, `alter`, `drop`. Roles also support `grant_role` and `revoke_role`. |
| `system` | `monitor` for plans and profiles, `audit` for access diagnostics, `manage_catalog` for administrative actions. |

Allowing `read_field` or `update_field` requires a `fields` list. Define field rules separately from other actions. Changing an existing property also requires permission to read it. Restrictions on objects owned by other domains and endpoint visibility requirements apply regardless of the rules.

## Catalog and first sign-in

For catalog-only mode, replace the `security` section with the following block.

```yaml
security:
  cert_file: tls/server.crt
  key_file: tls/server.key
  identities: {mode: catalog}
  access_control: {mode: catalog}
  bootstrap_user: admin
  bootstrap_hash_env: MDB_ADMIN_HASH
```

In this configuration, supply a precomputed hash in `MDB_ADMIN_HASH` or a plaintext password in `MDB_ADMIN_PASSWORD`. Both methods are described under [administrator account storage](#where-the-administrator-account-is-stored).

Send each line below as a separate Query call over TLS. Replace the example secrets with your own. Keep commands containing secrets out of client logs.

```sql
CREATE USER ivan PASSWORD 'replace-with-a-random-password' DEFAULT DOMAIN public;
CREATE SERVICE ACCOUNT loader TOKEN 'replace-with-a-random-token-of-at-least-32-bytes';
CREATE ROLE reader;
CREATE ROLE operator;
GRANT reader TO operator;
GRANT operator TO ivan;
GRANT USAGE ON DOMAIN public TO reader;
GRANT READ, READ (name, phone) ON OWNED NODE IN DOMAIN public TO reader;
REVOKE READ (phone) ON OWNED NODE IN DOMAIN public FROM reader;
SHOW GRANTS FOR reader;
SHOW EFFECTIVE PRIVILEGES FOR ivan;
EXPLAIN ACCESS FOR ivan READ (name) ON NODE 'node-1:1';
ALTER USER ivan DISABLE;
ALTER USER ivan ENABLE;
REVOKE operator FROM ivan;
```

`SHOW EFFECTIVE PRIVILEGES` lists catalog grants obtained through roles. To evaluate a specific entity against the rules and policy, run `EXPLAIN ACCESS` in the target domain with `audit` permission. The response includes the decision, the owner and the grounds for the decision. For file-based rules it also includes the revision and first match.

## Reloading files

If the initial load fails, the server cannot start. If a reload fails, protected calls return `Unavailable` and active sessions are revoked. The loader restores access automatically once the files have been corrected. The entire snapshot takes effect between requests. The SHA-256 revision covers both file paths and contents. Prepare a consistent directory tree before deployment because the loader may also accept a valid intermediate state. Changes to certificate files, server settings or environment variables require a process restart.
