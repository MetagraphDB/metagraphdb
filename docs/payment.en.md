# Payment and bank verification

[MetagraphDB](../README.en.md) · [Examples](examples/README.en.md) · [Русский](payment.md)

## Start the demo

Use Git and Go 1.22.9. If you already have the sources, run just the last command from the repository root.

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo -lang en
```

Start Workspace from the same directory in a second terminal.

```bash
go run ./cmd/workspace -connection localhost:8011
```

Visit [localhost:3000](http://localhost:3000/?lang=en). The shop graph is preloaded. Paste one query at a time into the editor and press Ctrl+Enter. All queries on this page are read-only. To reset the data, stop the demo server with Ctrl+C and start it again. Reloading the browser keeps your changes.

## From the API to the bank

The demo has two paths from the API to the bank. This [query](query-paths.en.md#acyclic) finds paths of up to four directed edges without revisiting a node. `NODES(p)` returns node IDs in traversal order. `MAP` looks up their names.

```text
FROM NODE AS api WHERE api.name = 'API'
MATCH p = ACYCLIC (api)-->{1,4}(bank)
WHERE bank.name = 'Bank'
RETURN LENGTH(p) AS hops,
       MAP(id IN NODES(p) | NODE(id).name) AS route
ORDER BY hops
```

| hops | route |
| ---: | --- |
| 3 | API → Orders → Billing → Bank |
| 4 | API → Queue → Orders DB → Verification → Bank |

**How the path crosses fragments.** The API sends data directly to the queue inside Orders. The queue writes to the orders database. The audit edge links that database to the verification service inside the payment edge. Verification and Billing call the same bank.

In the [demo data](../cmd/workspace/demo/demo.en.mdb), the audit edge connects nodes in different fragments and belongs to neither. A regular traversal finds both paths. Restrict the search to the direct members of the shop fragment with [`IN FRAGMENT`](fragments.en.md#matching-within-a-fragment) and only the path through Orders and Billing remains.

## Inside the edge

Run `FROM METAGRAPH AS x RETURN x` in Workspace. Inside **Shop**, find the **payment** edge from Billing to Bank. Inside that edge, Verification calls the same bank.

```text
FROM EDGE AS payment WHERE payment.name = 'payment'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | verify | 41 |

In MDB Query 0.13, `[payment] >> [step]` selects edges directly inside the payment edge. The latency values come from the [sample data](../cmd/workspace/demo/demo.en.mdb).

## Bank membership

Which graphs contain the bank?

```text
FROM NODE AS bank WHERE bank.name = 'Bank'
MATCH (bank) << (shop)
RETURN shop._id AS owner, bank._id AS bank_id
UNION ALL
FROM NODE AS bank WHERE bank.name = 'Bank'
MATCH (bank) << [payment]
RETURN payment._id AS owner, bank._id AS bank_id
```

Both rows have the same `bank_id`. The two owners are the shop node and the payment edge.

## Next steps

[Pick a model](systems/README.en.md) or [try a short example](examples/README.en.md) in the same demo database. Run each example’s `WRITE` block only once. Repeating it creates more objects and can change the number of rows returned.
