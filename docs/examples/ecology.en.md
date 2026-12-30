# Biology

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](ecology.md)

## Which plants did one bumblebee visit across two sites?

Each site owns an observation graph. The same tagged bumblebee B7 appears at both sites. The visit edge identifies the site through membership. A visit alone does not establish pollination.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS m SET site_code = 'meadow';
  CREATE NODE AS g SET site_code = 'garden';
  CREATE NODE AS bee SET tag = 'B7';
  CREATE NODE AS other SET tag = 'B8';
  CREATE NODE AS c SET plant = 'clover';
  CREATE NODE AS s SET plant = 'sage';
  CREATE EDGE FROM bee TO c AS v1 SET activity = 'visit';
  CREATE EDGE FROM bee TO s AS v2 SET activity = 'visit';
  CREATE EDGE FROM other TO s AS v3 SET activity = 'visit';
  ADD (m) >> (bee); ADD (m) >> (other); ADD (m) >> (c); ADD (m) >> (s); ADD (m) >> [v1]; ADD (m) >> [v3];
  ADD (g) >> (bee); ADD (g) >> (s); ADD (g) >> [v2];
  RETURN m, g
}
```

### 2. Query

```text
FROM EDGE AS visit
WHERE visit.activity = 'visit' AND NODE(visit._from).tag = 'B7'
MATCH [visit] << (container)
MATCH (srcNode)-[visit]->(dstNode)
RETURN container.site_code AS site, dstNode.plant AS flower
ORDER BY site
```

### 3. Result

| site | flower |
| --- | --- |
| garden | sage |
| meadow | clover |
