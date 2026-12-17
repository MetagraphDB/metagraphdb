# База знаний для ИИ-ассистентов

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [Загрузка данных](#загрузка-данных) · [English](#english)

Ассистенту нужны факты по теме запроса, связи между ними и материалы, по которым можно проверить ответ. В базе знаний можно собирать контекст для разных аудиторий, передавать языковой модели выдержки с указанием источника, отслеживать повторное использование утверждений и пересматривать зависимые материалы после обновления архива.

**Контекст — узел с графом фактов внутри. Утверждение — ребро со своим графом источников.** В музейном архиве гид использует сведения об авторстве и экспозиции, куратор — об авторстве и принадлежности к коллекции. В обе подборки входит одно ребро авторства. Его можно раскрыть до каталожной записи, цитаты и архивного тома.

![В графах гида и куратора одно общее ребро авторства. Внутри него каталог ссылается на цитату из архивного тома.](../brand/knowledge.png)

В учебном архиве **1 000 произведений, 1 000 утверждений об авторстве и 2 000 контекстов**. Выбор источников для конкретного утверждения и выбор утверждений для задачи — два разных уровня модели. Архивный том может служить источником для многих утверждений.

Приложение загружает подготовленные связи и тексты. Запросы извлекают данные для модели и показывают происхождение сведений. Оценка достоверности, выбор релевантного контекста и генерация ответа остаются в приложении.

## English

**Knowledge infrastructure for AI assistants**

AI assistants need task-specific context, traceable claims and passages they can cite. A context node contains a graph of selected facts. Each attribution edge owns a graph of supporting evidence. The museum guide and the curator use different contexts, yet both include the same attribution edge and share its evidence. A reverse lookup identifies contexts affected by source changes.

<details>
<summary>Diagram in English</summary>

![Guide and curator share one attribution edge. Its evidence graph connects the catalogue entry, quotation and archive volume.](../brand/knowledge.en.png)

</details>

The archive contains 1,000 fictional works, 1,000 attributions and 2,000 contexts. The application supplies the claims, passages and relationships, chooses the context, evaluates evidence and runs the language model. The queries below retrieve the model input and trace provenance.

## Загрузка данных

Это самостоятельный пример с синтетическими данными. Для него достаточно [демосервера и Workspace](../payment.md#запуск) и Python 3 со стандартной библиотекой. Примеры из других разделов загружать не нужно.

Start a fresh [demo and Workspace](../payment.md#english). This example uses synthetic data and runs independently. Expand the setup below. Run the first block once. Replace the two IDs in the Python 3 snippet with the returned values in column order. Paste the JSON output into the Workspace parameters field. Run the batch once, clear the field and run the read queries separately.

<details>
<summary>Подготовить граф в Workspace / Load the graph</summary>

Создайте два архивных тома. Каждый используется в обоснованиях 500 утверждений. Названия, имена и цитаты вымышлены. Для записи с номером 42 задан отдельный текст, который виден в результате запроса.

```text
WRITE {
  CREATE NODE AS volumeA SET evidence_id = 'vol-A', evidence_kind = 'archive';
  CREATE NODE AS volumeB SET evidence_id = 'vol-B', evidence_kind = 'archive';
  RETURN volumeA._id AS id_0, volumeB._id AS id_1
}
```

Скопируйте значения `id_0` и `id_1` из ответа в список `ids` в том же порядке. Запустите программу в Python 3. Скопируйте весь JSON в поле «Параметры» Workspace.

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

Выполните [пакетную запись](../write.md#пакетная-запись) один раз. В ответе будет 1 000 строк. Очистите поле «Параметры». Для повторной загрузки перезапустите демосервер и начните с первого блока. Повторная запись в прежнюю базу создаст дубликаты.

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

## Подбор фактов для разных аудиторий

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

Отношение авторства есть в обоих графах. Сведения о зале входят только в контекст гида, сведения о коллекции — только в контекст куратора.

## Извлечение текста для языковой модели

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

Утверждение связывает произведение и художника. Цитата хранится в его фрагменте. Её можно передать модели вместе с утверждением.

## Происхождение утверждения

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

Раскрыв ребро авторства, приложение получает путь от записи каталога к первоисточнику. Идентификаторы позволяют связать ответ с архивным описанием.

## Пересмотр материалов при изменении источника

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

Цитата входит в обоснование авторства на первом уровне. На втором уровне находятся подборки фактов для двух аудиторий.

## Повторное использование знаний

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

У каждого утверждения один идентификатор независимо от числа контекстов, в которые оно включено.

## Охват архивного тома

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

Для тома A проверке подлежат 500 обоснований и 1 000 контекстов. Зависимость от тома сама по себе не означает ошибку в утверждении.

[Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb)
