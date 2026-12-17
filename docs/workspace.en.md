# Workspace

[Contents](README.en.md) · [Русский](workspace.md)

[Workspace](../cmd/workspace) runs as an HTTP service. The browser sends it queries, which it forwards to the chosen server over gRPC. The UI needs no access to the Pebble directory.

![Workspace displaying the MDB Query editor and the expanded shop graph](workspace.en.png)

**Language.** Select RU or EN in the top bar. Workspace remembers the setting in this browser. A link with `?lang=en` or `?lang=ru` overrides it on load. Switching languages preserves the query, parameters and result. Data and database diagnostics keep their original text.

For the [English demo](payment.en.md), start `go run ./cmd/workspace/demo -lang en`. Omit `-lang en` for Russian data. Select **Query examples → Full graph**.

**Editor.** Press `Ctrl+Space` for keyword suggestions and `Ctrl+Enter` to run a query. Examples cover [membership](query-sets.en.md), [fragment patterns](query-fragment-patterns.en.md), [correlated subqueries](query-subqueries.en.md) and [collection filters](query-lambdas.en.md).

**Node and edge types.** Pick an order type example and press `Ctrl+Enter`. The examples [declare types, create an order and find orders by type](query-types.en.md). Press `Ctrl+Space` after `FROM TYPE(` or `MATCH (n:` to fetch `SHOW TYPES` from the current server.

**Results.** The graph displays nodes, edges, fragments and paths. Scalars open in a table, which retains all columns of mixed results. Switching views never repeats a write. For a write returning only GraphIDs, opening the graph fetches the current objects separately.

**Navigation.** Expand a fragment in place. Solid outlines mark nodes and dashed outlines mark edges. Shared members appear once. External connections stay visible when you collapse a fragment. Select an edge for its endpoints, properties and known memberships. Choose node and edge labels independently. Automatic labels try `name`, `title`, then GraphID.

**Size.** The graph normally displays up to 350 objects while the table retains the full response. Expanding a fragment can fetch up to 100 more direct members. Run `FROM METAGRAPH AS x RETURN x` for the complete structure in a single snapshot, subject to server limits, the Workspace receive limit and browser memory.

## Connection and read-only mode

Change the **gRPC** field without restarting. Workspace resolves the hostname in `host:port` or `grpc://host:port`.

| Option | Purpose |
| --- | --- |
| `-connection` or `-grpc` | Database address. Overrides `MDB_WORKSPACE_CONNECTION`. Defaults to localhost and the local Workspace configuration’s `system.port` |
| `-host`, `-port` | HTTP address, default `127.0.0.1:3000` |
| `-read-only` | Blocks writes and catalog changes across this Workspace instance. Reads and `EXPLAIN` remain available |

Writes are enabled by default. The read-only checkbox covers the current address and tab. For shared access run `./build/workspace -read-only -connection localhost:8001`. This restriction applies only to requests through this instance.

> **RBAC sign-in.** Enter the address and sign in with your username, password and optional domain. By default, use localhost or HTTPS. The authorization header stays in tab memory until sign-out, an address change or reload. Workspace uses TLS by default and checks the server name and certificate against the system trust store. For a [local database without certificates](domain-rules.en.md#running-locally-without-certificates), uncheck TLS at login. TLS failures never trigger a plaintext fallback. Restrict HTTP access and outbound connections. A fresh database without [RBAC](domain-rules.en.md) runs without authentication.

Set `MDB_WORKSPACE_PUBLIC_URL` when running behind a reverse proxy, for example `http://workspace.example.org`. An `http://` URL allows sign-in over HTTP at that address. For `https://`, configure the certificate on the proxy. In this mode Workspace connects to the database configured by `MDB_WORKSPACE_CONNECTION`. In `MDB_WORKSPACE_CONNECTION`, use `grpc://` to connect without TLS or `grpcs://` to enable TLS. For addresses without a scheme, choose TLS in the sign-in form.

## Explore the route

Run the [route setup](model.en.md#create-a-route-in-one-transaction) once. Fetch the full graph in a separate query.

```text
FROM METAGRAPH AS x RETURN x
```

In a fresh database expect seven objects, comprising three cities, three edges and a fragment. Expand Express. Moscow and Kazan are both endpoints and members.

Copy the fragment ID. Open the parameters panel, enter `{"root":{"graphId":"fragment-1:1"}}` using your ID and run the [direct membership query](fragments.en.md#direct-membership). Expect five rows. Clear the map before running a query without parameters.

## Troubleshooting

Check the address and read-only mode. Workspace validates requests before sending them, so raising server limits alone may be insufficient. The database request timeout is 35 seconds and the receive limit is 64 MiB. For large results select fewer columns, sort and [paginate](read.en.md#sorting-and-pagination). If a write response is lost, check the data before retrying.

[Server settings](configuration.en.md) · [Diagnostics](operations.en.md#diagnostics)
