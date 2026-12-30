# Networking

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](network.md)

## Which VPNs share a router?

Two tunnels from one office share R1. Each edge owns its route. Reverse membership finds both tunnels and excludes the backup via R3.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS hq SET site = 'HQ';
  CREATE NODE AS dc1 SET site = 'East';
  CREATE NODE AS dc2 SET site = 'West';
  CREATE NODE AS r1 SET router = 'R1';
  CREATE NODE AS r2 SET router = 'R2';
  CREATE NODE AS r3 SET router = 'R3';
  CREATE EDGE FROM hq TO dc1 AS a SET vpn = 'east';
  CREATE EDGE FROM hq TO dc2 AS b SET vpn = 'west';
  CREATE EDGE FROM hq TO dc2 AS c SET vpn = 'backup';
  CREATE EDGE FROM r1 TO r2 AS hop SET link = 'fiber';
  ADD [a] >> (r1); ADD [a] >> (r2); ADD [a] >> [hop];
  ADD [b] >> (r1);
  ADD [c] >> (r3);
  RETURN a, b, c
}
```

### 2. Query

```text
FROM NODE AS r WHERE r.router = 'R1'
MATCH (r) << [container]
RETURN container.vpn AS tunnel
ORDER BY tunnel
```

### 3. Result

| tunnel |
| --- |
| east |
| west |
