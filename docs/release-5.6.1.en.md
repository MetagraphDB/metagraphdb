# MetagraphDB 5.6.1

[Documentation](README.en.md) · [Upgrade from 5.5.0 to 5.6.0](release-5.6.0.en.md) · [Русский](release-5.6.1.md)

You can [run locally with a password](domain-rules.en.md#running-locally-without-certificates) without certificates and configure RBAC through environment variables. MDB Query 0.12 and gRPC API v2 are unchanged.

## First sign-in

- Set `MDB_SECURITY_ENABLED=true` and supply a plain password via `MDB_ADMIN_PASSWORD`. Override the default `admin` user with `MDB_ADMIN_USER`. The server derives an Argon2id hash.
- In `catalog` mode the password bootstraps the administrator. In `file` mode supply it at each startup or manage all users through YAML. In `file` and `combined` permission modes, JSON rules apply, including domain access.
- For local use set `MDB_SECURITY_TLS_ENABLED=false`. The server then defaults to `127.0.0.1`. For Docker [set the address inside the container](getting-started.en.md#local-container-with-password-access).
- In [Workspace](workspace.en.md) disable TLS at login only for a local server without certificates.

## Upgrading from 5.6.0

Back up the data and security settings. Existing certificates and hash configurations remain valid. RBAC still enables TLS by default. Changing bootstrap variables does not reset the catalog password. Set [bootstrap administrator variables](domain-rules.en.md#server-configuration) only where required.

Disabling TLS sends passwords, tokens and data in plaintext. Never expose this port to untrusted networks. Replication still requires mTLS.
