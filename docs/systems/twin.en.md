# Backbone network

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](twin.md)

A carrier leases primary and backup circuits from separate providers. A bridge closure could cut both paths to a city. Each logical edge contains a cable linked to a river crossing. The same bridge node belongs to several edges. The diagram shows two of the four destinations. North and West lose both paths, East keeps its tunnel route, and South does not use the bridge.

![Both northern circuits share a bridge. The eastern backup uses a tunnel.](../brand/twin.en.png)

## Sample data

Run this block once in the [demo database](../payment.en.md), then run each query separately. All data is fictional.

<details>
<summary>Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS hub SET city = 'Hub';
  CREATE NODE AS north SET city = 'North';
  CREATE NODE AS east SET city = 'East';
  CREATE NODE AS south SET city = 'South';
  CREATE NODE AS west SET city = 'West';
  CREATE NODE AS viaBridge SET crossing = 'Bridge';
  CREATE NODE AS viaTunnel SET crossing = 'Tunnel';
  CREATE NODE AS viaRail SET crossing = 'Rail';
  CREATE EDGE FROM hub TO north AS main0 SET circuit = 'North', path_role = 'main';
  CREATE NODE AS fibermain0 SET fiber = 'North-main';
  CREATE EDGE FROM fibermain0 TO viaBridge AS spanmain0 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR main0 AS f_main0;
  ADD fibermain0 TO f_main0; ADD spanmain0 TO f_main0; ADD viaBridge TO f_main0;
  CREATE EDGE FROM hub TO north AS backup0 SET circuit = 'North', path_role = 'backup';
  CREATE NODE AS fiberbackup0 SET fiber = 'North-backup';
  CREATE EDGE FROM fiberbackup0 TO viaBridge AS spanbackup0 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR backup0 AS f_backup0;
  ADD fiberbackup0 TO f_backup0; ADD spanbackup0 TO f_backup0; ADD viaBridge TO f_backup0;
  CREATE EDGE FROM hub TO east AS main1 SET circuit = 'East', path_role = 'main';
  CREATE NODE AS fibermain1 SET fiber = 'East-main';
  CREATE EDGE FROM fibermain1 TO viaBridge AS spanmain1 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR main1 AS f_main1;
  ADD fibermain1 TO f_main1; ADD spanmain1 TO f_main1; ADD viaBridge TO f_main1;
  CREATE EDGE FROM hub TO east AS backup1 SET circuit = 'East', path_role = 'backup';
  CREATE NODE AS fiberbackup1 SET fiber = 'East-backup';
  CREATE EDGE FROM fiberbackup1 TO viaTunnel AS spanbackup1 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR backup1 AS f_backup1;
  ADD fiberbackup1 TO f_backup1; ADD spanbackup1 TO f_backup1; ADD viaTunnel TO f_backup1;
  CREATE EDGE FROM hub TO south AS main2 SET circuit = 'South', path_role = 'main';
  CREATE NODE AS fibermain2 SET fiber = 'South-main';
  CREATE EDGE FROM fibermain2 TO viaRail AS spanmain2 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR main2 AS f_main2;
  ADD fibermain2 TO f_main2; ADD spanmain2 TO f_main2; ADD viaRail TO f_main2;
  CREATE EDGE FROM hub TO south AS backup2 SET circuit = 'South', path_role = 'backup';
  CREATE NODE AS fiberbackup2 SET fiber = 'South-backup';
  CREATE EDGE FROM fiberbackup2 TO viaTunnel AS spanbackup2 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR backup2 AS f_backup2;
  ADD fiberbackup2 TO f_backup2; ADD spanbackup2 TO f_backup2; ADD viaTunnel TO f_backup2;
  CREATE EDGE FROM hub TO west AS main3 SET circuit = 'West', path_role = 'main';
  CREATE NODE AS fibermain3 SET fiber = 'West-main';
  CREATE EDGE FROM fibermain3 TO viaBridge AS spanmain3 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR main3 AS f_main3;
  ADD fibermain3 TO f_main3; ADD spanmain3 TO f_main3; ADD viaBridge TO f_main3;
  CREATE EDGE FROM hub TO west AS backup3 SET circuit = 'West', path_role = 'backup';
  CREATE NODE AS fiberbackup3 SET fiber = 'West-backup';
  CREATE EDGE FROM fiberbackup3 TO viaBridge AS spanbackup3 SET link_kind = 'crosses';
  CREATE FRAGMENT FOR backup3 AS f_backup3;
  ADD fiberbackup3 TO f_backup3; ADD spanbackup3 TO f_backup3; ADD viaBridge TO f_backup3;
  RETURN hub
}
```

</details>

## Circuits crossing the bridge

**List every circuit on the bridge.**

```text
FROM NODE AS x WHERE x.crossing = 'Bridge'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN EDGE(f._owner).circuit AS city, EDGE(f._owner).path_role AS route
ORDER BY city, route
```

| city | route |
| --- | --- |
| East | main |
| North | backup |
| North | main |
| West | backup |
| West | main |

Five fragments include the bridge. Five distinct circuit edges own them.

## Destinations with no alternative route

**Find cities that lose both routes.**

```text
FROM NODE AS x WHERE x.crossing = 'Bridge'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN EDGE(f._owner).circuit AS city,
       COUNT(DISTINCT EDGE(f._owner).path_role) AS lost
GROUP BY city HAVING lost = 2
ORDER BY city
```

| city | lost |
| --- | --- |
| North | 2 |
| West | 2 |

Each destination has two routes with different roles. If the carrier adds a third route, compare the affected routes with the total for each destination.

[Try 1,000 destinations](backbone.en.md)

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
