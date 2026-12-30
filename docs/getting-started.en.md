# Deploy MetagraphDB with Docker

[Documentation](README.en.md) · [Русский](getting-started.md)

Deploy MetagraphDB and Workspace on one Linux x86-64 host with Docker Engine, Compose v2 supporting `--wait`, curl, sh and OpenSSL 1.1.1 or later. Allow outgoing HTTPS to GitHub and Docker Hub.

## Docker

Run the following once from a private parent directory. Download the Compose file and credential generator from the same pinned revision. Review both before running the second block. The images `daniknik/metagraph_db:6.0.0` and `daniknik/metagraph_workspace:6.0.0` are public. No registry token is required.

```sh
mkdir -m 700 metagraphdb && cd metagraphdb &&
mkdir deploy &&
base=https://raw.githubusercontent.com/MetagraphDB/metagraphdb/0786a8281d94b58f6abd8144b13ef1ea8acdb3c6 &&
curl -fsSL "$base/compose.yaml" -o compose.yaml &&
curl -fsSL "$base/deploy/init.sh" -o deploy/init.sh
```

```sh
docker compose pull &&
sh deploy/init.sh &&
docker compose up -d --wait &&
docker compose ps
```

The script creates `.metagraphdb/` once with the initial `admin` password, a certificate and a private key. It refuses to overwrite an existing directory. Save the password in a password manager and restrict access to this directory and its backups. Both containers run as UID 65532. Workspace receives only the public certificate.

Expect `metagraphdb` to become `healthy` and `workspace` to be `running`. The port check confirms that the process is listening. Verify sign-in and reads separately.

## Check the connection

1. Open [Workspace](http://localhost:3000/?lang=en) on the same host. For a remote server, run `ssh -N -L 3000:127.0.0.1:3000 user@host` on your machine, substituting your username and host.
2. Select **Sign in…** on the `metagraphdb:8000` connection. Keep TLS enabled. Use `admin`, the password from `.metagraphdb/admin-password` and the `public` domain.
3. Run `SHOW CURRENT USER` with **Ctrl+Enter**. Expect `admin`. Then run the query below.

```text
FROM NODE AS n RETURN COUNT(*) AS nodes
```

A new volume returns `0`. An existing volume retains its graph and accounts. Changing the bootstrap file does not reset a catalog password. Create [separate accounts and roles](domain-rules.en.md) for applications.

## Network and access

The isolated Compose network exposes gRPC as `metagraphdb:8000`. Only the HTTP interface at `127.0.0.1:3000` is published to the host. TLS protects the separate connection from Workspace to the database. For shared access use a gateway with HTTPS and access control. Preserve the Workspace Host check and keep its port off the public internet.

The certificate lasts 365 days. Check the expiry with `openssl x509 -in .metagraphdb/server.crt -noout -enddate`. Before it expires, replace the certificate and key with a matching pair for the DNS name `metagraphdb`. Preserve read access for UID 65532 and recreate both containers with `docker compose up -d --force-recreate --wait`. Verify sign-in again.

**Application connections.** Attach your application service to the project’s `database` network. Connect to `metagraphdb:8000` and trust the public certificate in `.metagraphdb/server.crt`. Keep the private key and administrator password on the database side. Authenticate with the application account.

## Data and backups

The named `data` volume stores Pebble at `/var/lib/metagraphdb`. Your Compose project name selects the volume. Record the deployment path and project name. Check the volume with `docker volume ls` before moving the installation.

- Stop the services with `docker compose stop`. Run `docker compose up -d --wait` to reuse the data.
- For an existing volume, first verify on a copy that UID 65532 can read and write the data. Before upgrading, make a [cold backup](operations.en.md#backup-and-recovery) of the volume. Protect the configuration and key backups. Verify recovery in isolation. For 5.x, follow the [upgrade plan](upgrade-6.en.md).
- **Running `docker compose down -v` deletes the data volume.** After verifying backups, pin a published version for both services in `.env`, for example `MDB_VERSION=6.0.0`. Review the release’s Compose changes, then run `docker compose pull && docker compose up -d --wait`. Keep the same project name, volume and credentials.

## Fresh database

Each installation starts with an empty graph. For [write examples](nesting.en.md), use a separate deployment with its own credentials and data volume. On the same host, use a different project directory name and a free port. For example, set `MDB_WORKSPACE_PORT=3001` in the new project's `.env` before startup. Open `http://localhost:3001/?lang=en`. Restarts preserve data.

## Troubleshooting

Check `docker compose ps -a` and `docker compose logs --tail 80 metagraphdb workspace`. If the port is busy, change `MDB_WORKSPACE_PORT`. For TLS errors, check the connection name and certificate expiry. If the graph unexpectedly looks empty, pause writes and check the project name and volume. Keep the existing keys.
