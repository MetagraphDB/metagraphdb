# Cloud identity and access management

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](access.md)

An IAM inventory connects people and service accounts to groups, roles and cloud resources. Each effective access edge owns a graph of the grants that explain it. Multiple access edges can include the very same role grant. This supports access reviews, tracing inherited permissions, finding exceptions and assessing changes to shared policies.

![The two read edges share a role grant. The employee also has an individual grant.](../brand/access.en.png)

The sample covers 1,000 projects, 1,000 employees and two regional log collectors. Employees inherit a role through a group and also have an individual grant. Collectors receive the role directly. The application supplies a snapshot of effective read permissions. The model omits deny rules and expiry. It is independent of database authentication.

The application recalculates effective permissions after a policy change. The [database’s own roles and permissions](../domain-rbac.en.md) are configured separately.

## Load the data

Use a fresh [demo and Workspace](../payment.en.md#start-the-demo) and Python 3 with the standard library. This example uses synthetic data and runs independently.

<details>
<summary>Load the graph</summary>

Create two service accounts. Each collector reads the logs of 500 projects. Even and odd project numbers select different collectors.

```text
WRITE {
  CREATE NODE AS east SET iam_id = 'collector-east', principal_kind = 'service';
  CREATE NODE AS west SET iam_id = 'collector-west', principal_kind = 'service';
  RETURN east._id AS id_0, west._id AS id_1
}
```

Copy `id_0` and `id_1` to `ids` in that order. Run the Python 3 script and paste all of its JSON into the Workspace parameters field.

```python
import json

ids = ["node-12:1", "node-13:1"]
names = "engineer squad role logs policy".split()
prefixes = "user team reader logs rule".split()
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names]
cols.append({"name": "shared_id", "type": "QUERY_INPUT_TYPE_GRAPH_ID"})
rows = []
for i in range(1000):
    cells = [{"stringValue": f"{p}-{i:04d}"} for p in prefixes]
    cells.append({"graphId": ids[i % 2]})
    rows.append({"values": cells})
print(json.dumps({"projects": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

Run this [batch write](../write.en.md#batch-writes) once. Expect 1,000 rows. Clear the parameters field. To reload, restart the demo and repeat from the first block. Repeating the write in the same database creates duplicates.

```text
WRITE FOR r IN $projects {
  CREATE NODE AS human SET iam_id = r.engineer, principal_kind = 'employee';
  LET bot = NODE(r.shared_id);
  CREATE NODE AS squad SET iam_id = r.squad;
  CREATE NODE AS role SET iam_id = r.role;
  CREATE NODE AS logs SET iam_id = r.logs;
  CREATE EDGE FROM human TO squad AS membership SET basis = 'member';
  CREATE EDGE FROM squad TO role AS inherited SET basis = 'assigned';
  CREATE EDGE FROM bot TO role AS assigned SET basis = 'assigned';
  CREATE EDGE FROM role TO logs AS policy SET basis = 'read', policy_id = r.policy;
  CREATE EDGE FROM human TO logs AS specialGrant SET basis = 'exception';
  CREATE EDGE FROM human TO logs AS a SET effective = 'read';
  CREATE FRAGMENT FOR a AS fa;
  ADD human TO fa; ADD squad TO fa; ADD role TO fa; ADD logs TO fa;
  ADD membership TO fa; ADD inherited TO fa; ADD policy TO fa; ADD specialGrant TO fa;
  CREATE EDGE FROM bot TO logs AS b SET effective = 'read';
  CREATE FRAGMENT FOR b AS fb;
  ADD bot TO fb; ADD role TO fb; ADD logs TO fb;
  ADD assigned TO fb; ADD policy TO fb;
  RETURN logs.iam_id AS resource_id
}
```

</details>

## Inventory effective permissions

List effective permissions without expanding the underlying grants.

```text
FROM NODE AS u WHERE u.iam_id = 'user-0042'
MATCH (u)-[a]->(dst) WHERE a.effective IS NOT NULL
RETURN dst.iam_id AS resource_id, a.effective AS permission
```

| resource_id | permission |
| --- | --- |
| logs-0042 | read |

The employee has one effective read permission, regardless of how many grants support it.

## Explain access

Expand the access edge into group membership, role assignments, policy grants and exceptions.

```text
FROM EDGE AS a WHERE a.effective = 'read' AND NODE(a._from).iam_id = 'user-0042'
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(a._fragment)
RETURN e.basis AS reason, NODE(e._from).iam_id AS origin,
       NODE(e._to).iam_id AS destination
ORDER BY reason
```

| reason | origin | destination |
| --- | --- | --- |
| assigned | team-0042 | reader-0042 |
| exception | user-0042 | logs-0042 |
| member | user-0042 | team-0042 |
| read | reader-0042 | logs-0042 |

Three edges take the user through a group and a role to the log. A fourth edge goes directly from user to log.

## Review a policy change

Trace a role grant back to every effective permission that uses it.

```text
FROM EDGE AS p WHERE p.policy_id = 'rule-0042'
MATCH FRAGMENT f CONTAINING p DIRECTLY
RETURN NODE(EDGE(f._owner)._from).iam_id AS principal,
       NODE(EDGE(f._owner)._to).iam_id AS resource_id
ORDER BY principal
```

| principal | resource_id |
| --- | --- |
| collector-east | logs-0042 |
| user-0042 | logs-0042 |

Review both accounts. If this policy is removed, the employee retains an individual grant. The collector has no other grant in this snapshot.

## Find duplicate grants

Count effective permissions with one or two independent grant paths.

```text
FROM EDGE AS a WHERE a.effective = 'read'
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(a._fragment)
WHERE e.basis IN ['read', 'exception']
WITH a._id AS grant_id, COUNT(*) AS routes
GROUP BY grant_id
RETURN routes, COUNT(*) AS grants
GROUP BY routes ORDER BY routes
```

| routes | grants |
| --- | --- |
| 1 | 1000 |
| 2 | 1000 |

Here each path ends in a distinct role or individual grant, so counting the final edges works. In a deeper hierarchy, several paths can end in the same edge.

## Audit service accounts

Measure how many distinct resources each collector can read.

```text
FROM NODE AS bot WHERE bot.principal_kind = 'service'
MATCH (bot)-[a]->(dst) WHERE a.effective = 'read'
RETURN bot.iam_id AS service_id, COUNT(DISTINCT dst._id) AS resources
GROUP BY service_id ORDER BY service_id
```

| service_id | resources |
| --- | --- |
| collector-east | 500 |
| collector-west | 500 |

Each regional collector has one ID across all its projects. Use that ID to list the resources to review.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
