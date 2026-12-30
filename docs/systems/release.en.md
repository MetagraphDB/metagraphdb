# Base image recall across three regions

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](release.md)

The registry withdrew runtime:17. Four service builds were deployed across three regions. Each deployment edge contains a build whose own fragment records its base image. Find the builds to replace, then exclude retired deployments from the rollout list.

![Orders and payments share runtime:17. Four of their six deployments are live.](../brand/release.en.png)

## Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run each write block once and each read separately.

<details>
<summary>Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS registry SET registry_id = 'central';
  CREATE NODE AS base17 SET base_image = 'runtime:17';
  CREATE NODE AS base18 SET base_image = 'runtime:18';
  CREATE NODE AS imgorders SET service_id = 'orders';
  CREATE EDGE FROM imgorders TO base17 AS deporders SET kind = 'built_from';
  ADD (imgorders) >> (base17); ADD (imgorders) >> [deporders];
  CREATE NODE AS imgcart SET service_id = 'cart';
  CREATE EDGE FROM imgcart TO base18 AS depcart SET kind = 'built_from';
  ADD (imgcart) >> (base18); ADD (imgcart) >> [depcart];
  CREATE NODE AS imgpay SET service_id = 'pay';
  CREATE EDGE FROM imgpay TO base17 AS deppay SET kind = 'built_from';
  ADD (imgpay) >> (base17); ADD (imgpay) >> [deppay];
  CREATE NODE AS imgsearch SET service_id = 'search';
  CREATE EDGE FROM imgsearch TO base18 AS depsearch SET kind = 'built_from';
  ADD (imgsearch) >> (base18); ADD (imgsearch) >> [depsearch];
  CREATE NODE AS zone0 SET region_id = 'eu';
  CREATE EDGE FROM registry TO zone0 AS roll00 SET workload = 'orders', phase = 'live';
  ADD [roll00] >> (imgorders);
  CREATE EDGE FROM registry TO zone0 AS roll01 SET workload = 'cart', phase = 'live';
  ADD [roll01] >> (imgcart);
  CREATE EDGE FROM registry TO zone0 AS roll02 SET workload = 'pay', phase = 'retired';
  ADD [roll02] >> (imgpay);
  CREATE EDGE FROM registry TO zone0 AS roll03 SET workload = 'search', phase = 'live';
  ADD [roll03] >> (imgsearch);
  CREATE NODE AS zone1 SET region_id = 'us';
  CREATE EDGE FROM registry TO zone1 AS roll10 SET workload = 'orders', phase = 'live';
  ADD [roll10] >> (imgorders);
  CREATE EDGE FROM registry TO zone1 AS roll11 SET workload = 'cart', phase = 'live';
  ADD [roll11] >> (imgcart);
  CREATE EDGE FROM registry TO zone1 AS roll12 SET workload = 'pay', phase = 'live';
  ADD [roll12] >> (imgpay);
  CREATE EDGE FROM registry TO zone1 AS roll13 SET workload = 'search', phase = 'live';
  ADD [roll13] >> (imgsearch);
  CREATE NODE AS zone2 SET region_id = 'ap';
  CREATE EDGE FROM registry TO zone2 AS roll20 SET workload = 'orders', phase = 'retired';
  ADD [roll20] >> (imgorders);
  CREATE EDGE FROM registry TO zone2 AS roll21 SET workload = 'cart', phase = 'live';
  ADD [roll21] >> (imgcart);
  CREATE EDGE FROM registry TO zone2 AS roll22 SET workload = 'pay', phase = 'live';
  ADD [roll22] >> (imgpay);
  CREATE EDGE FROM registry TO zone2 AS roll23 SET workload = 'search', phase = 'live';
  ADD [roll23] >> (imgsearch);
  RETURN registry
}
```

</details>

## Which services need a rebuild?

**Find builds that use the withdrawn image.**

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH (x) << (container)
RETURN container.service_id AS service
ORDER BY service
```

| service |
| --- |
| orders |
| pay |

Cart and search use `runtime:18`, so the result excludes both.

## Where are the affected builds running?

**Locate live deployments by region.**

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH (x) <<{1,2} [container] WITH DEPTH AS d
WHERE d = 2 AND container.phase = 'live'
MATCH (srcNode)-[container]->(dstNode)
RETURN dstNode.region_id AS region,
       container.workload AS service
ORDER BY region, service
```

| region | service |
| --- | --- |
| ap | pay |
| eu | orders |
| us | orders |
| us | pay |

There are two builds at depth 1 and six deployments at depth 2. Two deployments have retired, leaving four live ones.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
