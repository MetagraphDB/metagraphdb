# Industrial master data management

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](mdm.md)

An industrial catalog reconciles product families, bills of materials and part identifiers from engineering and manufacturing. A family node contains product nodes. Each product owns a bill of materials. Two products can include the very same motor node, which in turn contains the mapping between PLM and ERP records. This supports identity resolution, source reconciliation and where-used analysis across product families.

![Two pumps in F-0042 share seal X and motor M-0042. The motor contains the PLM and ERP source records.](../brand/mdm.en.png)

The sample has 1,000 families, 2,000 pump models, 1,000 motor types and two seal types. Shared components represent catalog entries. The import supplies the identity mappings and uses PLM power ratings as the reference while retaining the original ERP values.

The importing application matches records and sets source priorities. The component nodes describe part types. Individual physical units can have their own serial numbers.

## Load the data

Use a fresh [demo and Workspace](../payment.en.md#start-the-demo) and Python 3 with the standard library. This example uses synthetic data and runs independently.

<details>
<summary>Load the graph</summary>

Create the two shared seals. The loader creates two pump models and one motor per family. For every motor number divisible by seven, the ERP rating exceeds the reference by 1 kW.

```text
WRITE {
  CREATE NODE AS sealX SET seal_id = 'X';
  CREATE NODE AS sealY SET seal_id = 'Y';
  RETURN sealX._id AS id_0, sealY._id AS id_1
}
```

Copy `id_0` and `id_1` to `ids` in that order. Run the Python 3 script and paste all of its JSON into the Workspace parameters field.

```python
import json

ids = ["node-12:1", "node-13:1"]
names = "series compact industrial motor erp plm small large".split()
prefixes = "F A B M ERP PLM C D".split()
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names]
cols += [{"name": k, "type": "QUERY_INPUT_TYPE_INT64"} for k in ("rated", "local")]
cols.append({"name": "shared_id", "type": "QUERY_INPUT_TYPE_GRAPH_ID"})
rows = []
for i in range(1000):
    cells = [{"stringValue": f"{p}-{i:04d}"} for p in prefixes]
    rated = [15, 22, 30, 45][i % 4]
    local = rated if i % 7 else rated + 1
    cells += [{"integerValue": str(v)} for v in (rated, local)]
    cells.append({"graphId": ids[i % 2]})
    rows.append({"values": cells})
print(json.dumps({"families": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

Run this [batch write](../write.en.md#batch-writes) once. Expect 1,000 rows. Clear the parameters field. To reload, restart the demo and repeat from the first block. Repeating the write in the same database creates duplicates.

```text
WRITE FOR r IN $families {
  CREATE NODE AS family SET series_id = r.series;
  CREATE NODE AS pumpA SET sku = r.compact;
  CREATE NODE AS pumpB SET sku = r.industrial;
  CREATE NODE AS motor SET component_id = r.motor, power_kw = r.rated;
  CREATE NODE AS erp SET source_system = 'ERP', external_code = r.erp, power_kw = r.local;
  CREATE NODE AS plm SET source_system = 'PLM', external_code = r.plm, power_kw = r.rated;
  CREATE EDGE FROM plm TO erp AS mapping SET link_type = 'same_component';
  CREATE FRAGMENT FOR motor AS codes;
  ADD erp TO codes; ADD plm TO codes; ADD mapping TO codes;
  CREATE NODE AS bodyA SET casing = r.small;
  CREATE NODE AS bodyB SET casing = r.large;
  CREATE FRAGMENT FOR pumpA AS specA;
  ADD motor TO specA; ADD bodyA TO specA;
  CREATE FRAGMENT FOR pumpB AS specB;
  ADD motor TO specB; ADD bodyB TO specB;
  LET seal = NODE(r.shared_id);
  ADD seal TO specA; ADD seal TO specB;
  CREATE FRAGMENT FOR family AS catalog;
  ADD pumpA TO catalog; ADD pumpB TO catalog;
  RETURN family.series_id AS series_id
}
```

</details>

## Find the master record by external code

Resolve an ERP code to the canonical component and its power rating.

```text
FROM NODE AS erp WHERE erp.external_code = 'ERP-0042'
MATCH FRAGMENT f CONTAINING erp DIRECTLY
RETURN NODE(f._owner).component_id AS part, NODE(f._owner).power_kw AS kw
```

| part | kw |
| --- | --- |
| M-0042 | 30 |

The ERP record belongs to the motor fragment. Its owner gives the component code and reference power.

## Reconcile source records

Compare source identifiers and original ratings for one component.

```text
FROM NODE AS item WHERE item.component_id = 'M-0042'
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(item._fragment)
RETURN rec.external_code AS source_id, rec.power_kw AS kw
ORDER BY source_id
```

| source_id | kw |
| --- | --- |
| ERP-0042 | 31 |
| PLM-0042 | 30 |

The two systems describe one motor type. Both source values are retained.

## Find where a part is used

Find every product that directly uses a component.

```text
FROM NODE AS motor WHERE motor.component_id = 'M-0042'
MATCH FRAGMENT f CONTAINING motor DIRECTLY
RETURN NODE(f._owner).sku AS product ORDER BY product
```

| product |
| --- |
| A-0042 |
| B-0042 |

Both bills of materials include M-0042. The lookup only needs the component ID.

## Trace a factory code to a product family

Trace a source record through the component and the products to the family.

```text
FROM NODE AS src WHERE src.external_code = 'ERP-0042'
MATCH FRAGMENT f CONTAINING src TRANSITIVELY WITH DEPTH AS d
WHERE d = 3
RETURN NODE(f._owner).series_id AS series_id, d AS depth
```

| series_id | depth |
| --- | --- |
| F-0042 | 3 |

The motor is at depth 1, the two models at depth 2 and the family at depth 3. Reverse traversal returns the shared family fragment once.

## Check the catalog for discrepancies

Group discrepancies by source system for the entire catalog.

```text
FROM NODE AS motor WHERE motor.component_id IS NOT NULL
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(motor._fragment)
WHERE rec.power_kw <> motor.power_kw
RETURN rec.source_system AS system_name, COUNT(*) AS mismatches
GROUP BY system_name
```

| system_name | mismatches |
| --- | --- |
| ERP | 143 |

The 143 discrepancies correspond to ERP records 0, 7, …, 994.

## Estimate the impact of replacing a part

Count affected bills of materials and product families separately.

```text
FROM NODE AS seal WHERE seal.seal_id = 'X'
MATCH FRAGMENT f CONTAINING seal TRANSITIVELY WITH DEPTH AS d
RETURN d AS depth, COUNT(*) AS containers
GROUP BY depth ORDER BY depth
```

| depth | containers |
| --- | --- |
| 1 | 1000 |
| 2 | 500 |

Seal X appears in 1,000 bills of materials across 500 families. Count by depth to plan model reviews separately from catalog revisions.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
