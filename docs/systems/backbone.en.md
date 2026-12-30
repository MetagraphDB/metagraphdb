# A backbone network with 1,000 destinations

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Small model](twin.en.md) · [Batch writes](../write.en.md#batch-writes) · [Русский](backbone.md)

The operator tracks 1,000 pairs of primary and backup circuits. Each circuit owns a cable linked to one of three shared river crossings. Find the cities that would lose both circuits if the bridge closed. North (`city-0000`) uses the bridge twice. East (`city-0001`) keeps its backup through the tunnel.

![North loses both circuits. East keeps its tunnel route.](../brand/twin.en.png)

## 1. Create the hub and three crossings

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run each write block once and each read separately. Use Python 3 with the standard library to generate the input data.

```text
WRITE {
  CREATE NODE AS hub SET site_id = 'HQ';
  CREATE NODE AS bridge SET access_point = 'Bridge';
  CREATE NODE AS tunnel SET access_point = 'Tunnel';
  CREATE NODE AS rail SET access_point = 'Rail';
  RETURN hub._id AS hub_id, bridge._id AS bridge_id,
         tunnel._id AS tunnel_id, rail._id AS rail_id
}
```

## 2. Prepare the data

Replace `hub, bridge, tunnel, rail` with the four returned GraphIDs in column order. Run this Python 3 snippet and paste the JSON into the Workspace parameters field.

```python
import json

hub, bridge, tunnel, rail = 'node-1:1', 'node-2:1', 'node-3:1', 'node-4:1'
pairs = [(bridge, bridge), (bridge, tunnel), (rail, bridge), (rail, tunnel)]
columns = [{"name": "code", "type": "QUERY_INPUT_TYPE_STRING"}]
columns += [{"name": k, "type": "QUERY_INPUT_TYPE_GRAPH_ID"}
            for k in ("hub", "primary_id", "backup_id")]
rows = []
for i in range(1000):
    a, b = pairs[i % len(pairs)]
    rows.append({"values": [{"stringValue": f"city-{i:04d}"},
                            {"graphId": hub}, {"graphId": a}, {"graphId": b}]})
params = {"routes": {"rowBatch": {"columns": columns, "rows": rows}}}
print(json.dumps(params))
```

## 3. Load 1,000 pairs of circuits

Run the block once with those parameters. Each row specifies a city and two routes from the hub. Running it again creates more objects.

```text
WRITE FOR r IN $routes {
  LET origin = NODE(r.hub);
  LET first = NODE(r.primary_id);
  LET second = NODE(r.backup_id);
  CREATE NODE AS dest SET site_id = r.code;
  CREATE EDGE FROM origin TO dest AS a SET circuit = r.code, path_role = 'main';
  CREATE EDGE FROM origin TO dest AS b SET circuit = r.code, path_role = 'backup';
  CREATE NODE AS primaryCable SET fiber_role = 'main';
  CREATE NODE AS backupCable SET fiber_role = 'backup';
  CREATE EDGE FROM primaryCable TO first AS spanA SET link_kind = 'crosses';
  CREATE EDGE FROM backupCable TO second AS spanB SET link_kind = 'crosses';
  ADD [a] >> (primaryCable); ADD [a] >> [spanA]; ADD [a] >> (first);
  ADD [b] >> (backupCable); ADD [b] >> [spanB]; ADD [b] >> (second);
  RETURN dest.site_id AS city
}
```

## 4. Check the impact of an outage

Clear the parameters field. Each city has two circuits with different roles. If the bridge occurs in the fragments of both, the city loses its connection to the hub.

```text
FROM EDGE AS link WHERE link.circuit IS NOT NULL
MATCH [link] >> (x)
WHERE x.access_point = 'Bridge'
WITH link.circuit AS city, COUNT(DISTINCT link.path_role) AS lost
GROUP BY city HAVING lost = 2
RETURN COUNT(*) AS disconnected
```

| disconnected |
| ---: |
| 250 |

Of every four cities, one crosses the bridge twice, two cross it once and one avoids it. In total 250 cities lose both circuits, 500 lose one and 250 retain both.

## 5. List the cities to reroute

Start at the bridge and find the fragments that contain it. Their owners are circuit edges. Return the first five affected cities.

```text
FROM NODE AS bridge WHERE bridge.access_point = 'Bridge'
MATCH (bridge) << [container]
RETURN container.circuit AS city,
       COUNT(DISTINCT container.path_role) AS lost
GROUP BY city HAVING lost = 2
ORDER BY city
LIMIT 5
```

| city | lost |
| --- | ---: |
| city-0000 | 2 |
| city-0004 | 2 |
| city-0008 | 2 |
| city-0012 | 2 |
| city-0016 | 2 |

**Check a different plan.** Repeat in a separate empty database. In `pairs`, replace the first pair `(bridge, bridge)` with `(bridge, rail)`. The 250 backup cables now use the rail crossing. The count should be zero and the list empty.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
