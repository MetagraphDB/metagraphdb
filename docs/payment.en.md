# Payment and bank verification

[MetagraphDB](../README.en.md) · [Examples](examples/README.en.md) · [Русский](payment.md)

In the shop graph, the payment edge connects Billing to Bank. Expand it to see a call from Verification to the same bank. Then find every fragment that includes the bank.

## Load the data

Run this block once in a [separate empty database](getting-started.en.md#fresh-database). Paste the query into [Workspace](http://localhost:3000/?lang=en) and press **Ctrl+Enter**. Memberships and edges persist across restarts.

<details>
<summary>Create the shop graph</summary>

```text
WRITE {
  CREATE NODE AS shop;
  CREATE NODE IN shop AS client;
  CREATE NODE IN shop AS gateway;
  CREATE NODE IN shop AS catalog;
  CREATE NODE IN shop AS orders;
  CREATE NODE IN shop AS stock;
  CREATE NODE IN shop AS payment;
  CREATE NODE IN shop AS bank;
  CREATE NODE IN orders AS queue;
  CREATE NODE IN orders AS storage;
  CREATE NODE AS checkcard;
  UPDATE shop SET kind = 'Shop';
  UPDATE shop SET name = 'Shop';
  UPDATE client SET name = 'Customer';
  UPDATE client SET kind = 'Client';
  UPDATE gateway SET name = 'API';
  UPDATE gateway SET kind = 'Gateway';
  UPDATE catalog SET name = 'Catalog';
  UPDATE catalog SET kind = 'Service';
  UPDATE orders SET name = 'Orders';
  UPDATE orders SET kind = 'Service';
  UPDATE orders SET team = 'Commerce';
  UPDATE orders SET replicas = 3;
  UPDATE stock SET name = 'Stock';
  UPDATE stock SET kind = 'Storage';
  UPDATE payment SET name = 'Billing';
  UPDATE payment SET kind = 'Service';
  UPDATE bank SET name = 'Bank';
  UPDATE bank SET kind = 'Partner';
  UPDATE queue SET name = 'Queue';
  UPDATE queue SET kind = 'Gateway';
  UPDATE storage SET name = 'Orders DB';
  UPDATE storage SET kind = 'Storage';
  UPDATE checkcard SET name = 'Verification';
  UPDATE checkcard SET kind = 'Service';

  CREATE EDGE FROM client TO gateway IN shop AS request;
  CREATE EDGE FROM gateway TO catalog IN shop AS list;
  CREATE EDGE FROM gateway TO orders IN shop AS createOrder;
  CREATE EDGE FROM catalog TO stock IN shop AS lookup;
  CREATE EDGE FROM orders TO stock IN shop AS reserve;
  CREATE EDGE FROM orders TO payment IN shop AS pay;
  CREATE EDGE FROM payment TO bank IN shop AS auth;
  CREATE EDGE FROM queue TO storage IN orders AS save;
  CREATE EDGE FROM storage TO stock IN orders AS syncStock;
  CREATE EDGE FROM checkcard TO bank IN auth AS verify;
  CREATE EDGE FROM storage TO checkcard AS audit;
  CREATE EDGE FROM gateway TO queue IN orders AS publish;
  UPDATE audit SET latency_ms = 0;
  UPDATE audit SET name = 'audit';
  UPDATE publish SET latency_ms = 18;
  UPDATE publish SET name = 'publish';
  UPDATE request SET latency_ms = 12;
  UPDATE request SET name = 'request';
  UPDATE list SET latency_ms = 7;
  UPDATE list SET name = 'search';
  UPDATE createOrder SET latency_ms = 24;
  UPDATE createOrder SET name = 'create';
  UPDATE lookup SET latency_ms = 11;
  UPDATE lookup SET name = 'availability';
  UPDATE reserve SET latency_ms = 36;
  UPDATE reserve SET name = 'reserve';
  UPDATE pay SET latency_ms = 16;
  UPDATE pay SET name = 'bill';
  UPDATE auth SET latency_ms = 84;
  UPDATE auth SET name = 'payment';
  UPDATE save SET latency_ms = 5;
  UPDATE save SET name = 'save';
  UPDATE syncStock SET latency_ms = 10;
  UPDATE syncStock SET name = 'sync';
  UPDATE verify SET latency_ms = 41;
  UPDATE verify SET name = 'verify';

  ADD (orders) >> (stock);
  ADD [auth] >> (checkcard);
  ADD [auth] >> (bank);
}
```

</details>

To explore the connections, run `FROM METAGRAPH AS x RETURN x` and select **Graph** above the results. Switch to **Table** to check the rows returned by the following queries.

## From the API to the bank

The graph has two paths from the API to the bank. This [query](query-paths.en.md#acyclic) finds paths of up to four directed edges without revisiting a node. `NODES(p)` returns node IDs in traversal order. `MAP` looks up their names.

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

In this graph, the audit edge connects nodes in different fragments and belongs to neither. A regular traversal finds both paths. Restrict the search to the direct members of the shop fragment with [`IN FRAGMENT`](fragments.en.md#matching-within-a-fragment) and only the path through Orders and Billing remains.

## Inside the edge

Run `FROM METAGRAPH AS x RETURN x`. If Shop is collapsed, right-click it and choose **Expand fragment**. Do the same for the payment edge between Billing and Bank. Inside it, Verification calls Bank. Run the following query separately to check both latencies.

```text
FROM EDGE AS payment WHERE payment.name = 'payment'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | verify | 41 |

`[payment] >> [step]` selects the edges inside the payment. Both latencies are in milliseconds.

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
