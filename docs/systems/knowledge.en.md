# A knowledge graph for AI assistants

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](knowledge.md)

AI assistants need task-specific context, traceable claims and passages they can cite. A context node contains a graph of selected facts. Each attribution edge owns a graph of supporting evidence. The museum guide and the curator use different contexts, yet both include the same attribution edge and share its evidence. A reverse lookup identifies contexts affected by source changes.

![Guide and curator share one attribution edge. Its evidence graph connects the catalogue entry, quotation and archive volume.](../brand/knowledge.en.png)

The archive contains 1,000 fictional works, 1,000 attributions and 2,000 contexts. The application supplies the claims, passages and relationships, chooses the context, evaluates evidence and runs the language model. The queries below retrieve the model input and trace provenance.

## Load the data

Use a fresh [demo and Workspace](../payment.en.md#start-the-demo) and Python 3 with the standard library. This example uses synthetic data and runs independently.

<details>
<summary>Load the graph</summary>

Create two archive volumes. Each supports 500 attributions. All names, titles and quotations are fictional. Record 42 has a distinct passage for the example below.

```text
WRITE {
  CREATE NODE AS volumeA SET evidence_id = 'vol-A', evidence_kind = 'archive';
  CREATE NODE AS volumeB SET evidence_id = 'vol-B', evidence_kind = 'archive';
  RETURN volumeA._id AS id_0, volumeB._id AS id_1
}
```

Copy `id_0` and `id_1` to `ids` in that order. Run the Python 3 script and paste all of its JSON into the Workspace parameters field.

```python
import json

ids = ["node-12:1", "node-13:1"]
names = "work artist claim entry excerpt room collection guide curator".split()
prefixes = "work artist claim cat quote hall fund guide curator".split()
names += ["title", "byline", "passage"]
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names]
cols.append({"name": "shared_id", "type": "QUERY_INPUT_TYPE_GRAPH_ID"})
rows = []
for i in range(1000):
    cells = [{"stringValue": f"{p}-{i:04d}"} for p in prefixes]
    title, byline = f"Study {i}", f"Artist {i}"
    if i == 42:
        title, byline = "Low Tide", "E. Vale"
    passage = f"{title}, signed {byline}, item {i}."
    cells += [{"stringValue": v} for v in (title, byline, passage)]
    cells.append({"graphId": ids[i % 2]})
    rows.append({"values": cells})
print(json.dumps({"works": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

Run this [batch write](../write.en.md#batch-writes) once. Expect 1,000 rows. Clear the parameters field. To reload, restart the demo and repeat from the first block. Repeating the write in the same database creates duplicates.

```text
WRITE FOR r IN $works {
  CREATE NODE AS work SET work_id = r.work, title = r.title;
  CREATE NODE AS artist SET artist_id = r.artist, byline = r.byline;
  CREATE EDGE FROM work TO artist AS attribution SET claim_id = r.claim, predicate = 'attributed_to';
  CREATE NODE AS entry SET evidence_id = r.entry, evidence_kind = 'catalogue';
  LET scan = NODE(r.shared_id);
  CREATE NODE AS excerpt SET evidence_id = r.excerpt, evidence_kind = 'excerpt', passage = r.passage;
  CREATE EDGE FROM entry TO excerpt AS cites SET citation = 'quotes';
  CREATE EDGE FROM excerpt TO scan AS refers SET citation = 'from';
  CREATE FRAGMENT FOR attribution AS proof;
  ADD entry TO proof; ADD excerpt TO proof; ADD scan TO proof;
  ADD cites TO proof; ADD refers TO proof;
  CREATE NODE AS room SET room_id = r.room;
  CREATE EDGE FROM work TO room AS exhibit SET predicate = 'displayed_in';
  CREATE NODE AS collection SET collection_id = r.collection;
  CREATE EDGE FROM work TO collection AS holding SET predicate = 'part_of';
  CREATE NODE AS guide SET context_id = r.guide, audience = 'visitor';
  CREATE FRAGMENT FOR guide AS visit;
  ADD work TO visit; ADD artist TO visit; ADD attribution TO visit;
  ADD room TO visit; ADD exhibit TO visit;
  CREATE NODE AS curator SET context_id = r.curator, audience = 'curator';
  CREATE FRAGMENT FOR curator AS research;
  ADD work TO research; ADD artist TO research; ADD attribution TO research;
  ADD collection TO research; ADD holding TO research;
  RETURN work.work_id AS work_id
}
```

</details>

## Choose facts for each audience

Compare the facts available to a visitor guide and a curator.

```text
FROM NODE AS ctx WHERE ctx.context_id IN ['guide-0042', 'curator-0042']
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(ctx._fragment)
RETURN ctx.audience AS audience, e.predicate AS relation
ORDER BY audience, relation
```

| audience | relation |
| --- | --- |
| curator | attributed_to |
| curator | part_of |
| visitor | attributed_to |
| visitor | displayed_in |

Both contexts share the attribution. Only the guide needs the gallery, and only the curator needs the collection.

## Retrieve evidence for a language model

Retrieve a work, an attributed artist and the passage supporting the claim.

```text
FROM EDGE AS claim WHERE claim.claim_id = 'claim-0042'
MATCH MEMBER NODE src IN FRAGMENT FRAGMENT_BY_ID(claim._fragment)
WHERE src.evidence_kind = 'excerpt'
RETURN NODE(claim._from).title AS work, NODE(claim._to).byline AS artist,
       src.passage AS excerpt
```

| work | artist | excerpt |
| --- | --- | --- |
| Low Tide | E. Vale | Low Tide, signed E. Vale, item 42. |

The claim links the work to its artist. The fragment holds the supporting excerpt. The application can pass both to the language model.

## Trace a claim to its source

Follow citations from the catalogue entry to the archival volume.

```text
FROM EDGE AS a WHERE a.claim_id = 'claim-0042'
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(a._fragment)
RETURN NODE(e._from).evidence_id AS source_id, e.citation AS relation,
       NODE(e._to).evidence_id AS target_id
ORDER BY source_id
```

| source_id | relation | target_id |
| --- | --- | --- |
| cat-0042 | quotes | quote-0042 |
| quote-0042 | from | vol-A |

Expanding the attribution gives a path from catalogue entry to primary source. Use the IDs to link the answer to the archival record.

## Review materials when a source changes

Find all contexts that depend on a particular excerpt.

```text
FROM NODE AS src WHERE src.evidence_id = 'quote-0042'
MATCH FRAGMENT f CONTAINING src TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).context_id AS context_id ORDER BY context_id
```

| context_id |
| --- |
| curator-0042 |
| guide-0042 |

The excerpt belongs to the evidence at depth 1. The two audience contexts appear at depth 2.

## Measure claim reuse

Count uses of attribution edges separately from distinct claims.

```text
FROM NODE AS ctx WHERE ctx.context_id IS NOT NULL
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(ctx._fragment)
WHERE e.predicate = 'attributed_to'
RETURN COUNT(*) AS mentions, COUNT(DISTINCT e._id) AS claims
```

| mentions | claims |
| --- | --- |
| 2000 | 1000 |

Each claim keeps one identifier across all contexts.

## Find everything that depends on a volume

Trace a volume to all evidence graphs and then to all dependent contexts.

```text
FROM NODE AS src WHERE src.evidence_id = 'vol-A'
MATCH FRAGMENT f CONTAINING src TRANSITIVELY WITH DEPTH AS d
RETURN d AS depth, COUNT(*) AS containers
GROUP BY depth ORDER BY depth
```

| depth | containers |
| --- | --- |
| 1 | 500 |
| 2 | 1000 |

Review 500 evidence graphs and 1,000 contexts for volume A. Dependence on the volume alone says nothing about whether a claim is accurate.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
