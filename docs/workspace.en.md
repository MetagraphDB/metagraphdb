# Workspace

[Contents](README.en.md) · [Русский](workspace.md)

[Workspace](../cmd/workspace) runs as an HTTP service. The browser sends it queries, which it forwards to the chosen server over gRPC. The UI needs no access to the Pebble directory.

![Workspace displaying the MDB Query editor and the expanded shop graph](workspace.en.png)

**Language.** Select RU or EN in the top bar. Workspace remembers the setting in this browser. A link with `?lang=en` or `?lang=ru` overrides it on load. Switching languages preserves the query, parameters and result. Data and database diagnostics keep their original text.

The screenshot shows the [payment model](payment.en.md). Open [Workspace with Docker](getting-started.en.md) and query the objects in your database.

**Theme.** Use the moon or sun in the top right to switch all tabs. The browser remembers your choice. [Preview dark mode](workspace-dark.en.png)

## Connections and tabs

Click **+** beside **Connections**, enter an address and test it. The new profile opens in its own tab. Create two profiles to work as different users at the same time. Group profiles or mark favorites. Import and export JSON from **⋯** beside **Connections**. Profiles store the address, username, domain, environment and TLS setting. Verify the address and TLS settings of an imported profile before entering credentials.

After RBAC sign-in the tree lists domains where you have `USAGE`. Right-click a domain or click its **⋯** and choose **New query**. The tab identifies its profile and domain. The status bar shows the environment, server, user and TLS mode. Expand catalog branches to load them. Right-click a type for its definition and actions. **Refresh** reloads domains and clears cached branches.

Each tab has its own parameters, read-only state, running query and result. Right-click a tab or use **⋯** at the end of the tab bar. **Copy text to…** opens a read-only tab with the query text. Parameters stay in the original tab.

When multiple connections or domains are available, choose **Compare with…** in a connection or domain menu. For instance, check which definitions exist only in staging before moving to production. Choose the other side and compare schemas, available domains, privileges or the active query result. Workspace runs two reads and compares columns, value types and duplicate counts. Result comparison is unavailable for parameterized queries. Schema transfer opens a draft with missing definitions. Check the domains, dependencies and command order before running it.

**History** and saved queries live in page memory. On reload Workspace can restore up to 20 text drafts from `sessionStorage` without connecting to their profiles. It excludes parameters, results, quoted strings, comments and commands with password or token markers. Keep secrets out of query text. Press `Ctrl+K` to search profiles, tabs and history.

## Queries and results

**Editor.** Press `Ctrl+Space` for keyword suggestions and `Ctrl+Enter` to run a selection or the entire query. The arrow beside **Run** opens the editor menu. Run the statement at the cursor, explain or profile it, format text, find and replace text or save the query until reload. Examples open in a new tab and wait for you to run them. **Stop** stops waiting for the response. Check the data before retrying an interrupted write. Examples cover [membership](query-sets.en.md), [fragment patterns](query-fragment-patterns.en.md), [correlated subqueries](query-subqueries.en.md) and [collection filters](query-lambdas.en.md).

**Node and edge types.** Pick an order type example and press `Ctrl+Enter`. The examples [declare types, create an order and find orders by type](query-types.en.md). Press `Ctrl+Space` after `FROM TYPE(` or `MATCH (n:` to fetch `SHOW TYPES` from the current server. Suggestions after a dot use `SHOW PROPERTIES`, which can scan data.

**Results.** The graph displays nodes, edges, fragments and paths. Scalars open in a table, which retains all columns of mixed results. Switching views never repeats a write. For a write returning only GraphIDs, opening the graph fetches the current objects separately.

The table shows 100 rows per page. Filtering and column sorting apply to the full response. TSV copy includes all checked rows, even those hidden by a filter. Without a selection it copies the filtered rows. Right-click a cell to copy a value or a row with headers, or graph that row. CSV respects the filter. JSON saves the entire response. SVG and PNG export the current graph view. GraphML exports vertex IDs and directed edges in the loaded model, omitting properties and membership. For a path-only response from a legacy server, include edge objects in the result to enable GraphML export. Unknown directions appear without arrows. Sorting preserves Int64 and Decimal precision, with NULL last. A third click on the column header restores the original order.

**Navigation.** Expand a fragment in place. Solid outlines mark nodes and dashed outlines mark edges. Shared members appear once. In **Containers** mode the shared members of adjacent fragments sit in their overlap.

Use **Graph view → Fragments** to choose **Rectangles** or **Bubbles**. Changing the shape resets pinned positions and recomputes the layout. For up to six neighboring fragments, the layout searches for an order and spacing that accommodate both shared and exclusive members. For larger or complex groups it prioritizes pairs with the most shared objects. Distant members keep a separate outline and color markers.

Hatching and colored dots mark direct membership in several expanded fragments. Crossing edges alone do not indicate membership. Use **Intersections** to find an object and its fragments. Select **∩ Shared area** in the inspector to compare their contents. With partial results the comparison covers only loaded objects. External connections stay visible when you collapse a fragment. Select an edge for its endpoints, properties and known memberships. Choose node and edge labels independently. Automatic labels try `name`, `title`, then GraphID.

![Sales and Shipping share an order and a customer](workspace-intersection.en.png)

**Zoom and nesting.** Large graphs start with an overview of groups and links. Purple markers indicate shared objects. Zoom in to see labels, direct member counts and shared objects in the displayed branch. Click a group or use the wheel over a point of interest. Some intermediate boundaries in deep hierarchies appear only at higher zoom levels. Use the minimap to move to another area. SVG exports of the overview include a raster layer.

Right-click an object or use **⋯** in its inspector to copy a GraphID or choose an action. The background menu offers fit and reset layout actions.

Choose an object in **Intersections** to zoom to the overlap and highlight its members. The breadcrumb shows the branch used to place the object. Its inspector lists every direct membership. Click a breadcrumb or **Isolate fragment** to show the loaded contents, nested members and edge endpoints. Choose **Full graph** to return. These actions run locally.

**Size.** The graph normally displays up to 350 objects while the table retains the full response. Check rows and click **Graph selection** to graph a subset. Select all rows on a page containing nodes, edges, fragments or paths in one step. Selection persists across pages, filters and sorts. The 350-object limit does not apply to checked rows. **Restore original graph** returns to the previous layout. Expanding a fragment can fetch up to 100 more direct members at a time, with a separate read per page. Run `FROM METAGRAPH AS x RETURN x` for the complete structure in a single snapshot, subject to server limits, the Workspace receive limit and browser memory.

## Connection and read-only mode

Choose **Connection settings…** in the connection menu. Existing tabs retain their original address. Workspace resolves the hostname in `host:port` or `grpc://host:port`.

| Option | Purpose |
| --- | --- |
| `-connection` or `-grpc` | Database address. Overrides `MDB_WORKSPACE_CONNECTION`. Defaults to localhost and the local Workspace configuration’s `system.port` |
| `-host`, `-port` | HTTP address, default `127.0.0.1:3000` |
| `MDB_WORKSPACE_TLS=true` | Enables TLS for the initial connection. Docker Compose sets this option. Keep TLS enabled for new profiles. |
| `-read-only` | Blocks writes and catalog changes across this Workspace instance. Reads and `EXPLAIN` remain available |

Right-click a connection or open its **⋯** menu and select **Read-only**. A check mark means the setting covers all current and future tabs on the connection. You cannot change it while a query is running. Production starts in read-only mode. With writes enabled, Staging and Production ask for confirmation of writes from the editor.

A lock at the start of a tab indicates a Workspace read restriction. Hover over the lock to see its source. If the connection allows writes, the tab menu offers **Read-only tab**. Copies of query text and queries opened from the catalog start with this protection. It survives changes to the connection setting.

With `-read-only` the locks remain visible and the controls are hidden. An unlocked tab does not guarantee database write permission. Use RBAC or the service flag for enforcement. For shared read access append `-read-only` to the `workspace` service command in Compose. This restriction applies to requests through this instance only.

> **RBAC sign-in.** Click **+** by **Connections** or choose **Sign in…** from the connection menu. Enter the address, username, password and optional domain. Use localhost or HTTPS. Workspace uses `LOGIN` to obtain a one-hour session key kept in page memory. **Sign out** sends `LOGOUT` and clears all tabs in the session. Sign in again when the key expires. Workspace uses TLS by default and checks the server name and certificate against the system trust store. For a [local database without certificates](domain-rules.en.md#running-locally-without-certificates), uncheck TLS at login. TLS failures never trigger a plaintext fallback. Restrict HTTP access and outbound connections. A fresh database without [RBAC](domain-rules.en.md) runs without authentication.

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
