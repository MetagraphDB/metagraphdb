# Граф знаний для ИИ / AI Knowledge Graph

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

После обновления регламента два ответа ссылаются на устаревший пункт о сроке хранения. Ответ A17 также содержит утверждение о регионе, подкреплённое действующим документом. Каждый ответ связан с ассистентом ребром, внутри которого хранится граф обоснования. Оба графа включают одну и ту же ссылку на policy-v1.

![Граф знаний для ИИ / AI Knowledge Graph](../brand/knowledge.png)

При генерации ответа приложение сохраняет связи утверждений с источниками. После смены версии документа редактор получает очередь ответов на пересмотр и видит, у каких утверждений остался действующий источник. Актуальность источника и достоверность утверждения проверяются отдельно.

## English

Each edge from the assistant to an answer owns its evidence graph. A17 and A24 share one citation to the retired retention policy. A17 also cites a current document for its region claim.

The application records citations during generation. A document update produces a review queue. Editors inspect the remaining sources and assess the claims themselves.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS bot SET agent = 'assistant';
  CREATE NODE AS reply SET answer_id = 'A17';
  CREATE NODE AS reply2 SET answer_id = 'A24';
  CREATE NODE AS claim SET claim_id = 'retention';
  CREATE NODE AS claim2 SET claim_id = 'region';
  CREATE NODE AS doc SET source_id = 'policy-v1', state = 'retired';
  CREATE NODE AS doc2 SET source_id = 'policy-v2', state = 'active';
  CREATE EDGE FROM bot TO reply AS a SET trace = 'T17';
  CREATE EDGE FROM bot TO reply2 AS b SET trace = 'T24';
  CREATE EDGE FROM claim TO doc AS ev SET kind = 'cites';
  CREATE EDGE FROM claim2 TO doc2 AS ev2 SET kind = 'cites';
  CREATE FRAGMENT FOR a AS f_a;
  ADD claim TO f_a;
  ADD doc TO f_a;
  ADD ev TO f_a;
  ADD claim2 TO f_a;
  ADD doc2 TO f_a;
  ADD ev2 TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD claim TO f_b;
  ADD doc TO f_b;
  ADD ev TO f_b;
  RETURN a, b
}
```

## Какие ответы ссылаются на policy-v1? / Which answers cite policy-v1?

```text
FROM NODE AS src WHERE src.source_id = 'policy-v1'
MATCH FRAGMENT f CONTAINING src DIRECTLY
RETURN NODE(EDGE(f._owner)._to).answer_id AS answer
ORDER BY answer
```

| answer |
| --- |
| A17 |
| A24 |

## Какая часть A17 опирается на действующий источник? / Which A17 claim still has a current source?

```text
FROM EDGE AS t WHERE t.trace = 'T17'
MATCH MEMBER EDGE citation IN FRAGMENT FRAGMENT_BY_ID(t._fragment)
WHERE NODE(citation._to).state = 'active'
RETURN NODE(citation._from).claim_id AS claim,
       NODE(citation._to).source_id AS source_id
```

| claim | source_id |
| --- | --- |
| region | policy-v2 |
