# База знаний для ИИ-ассистента службы поддержки

[Загрузить данные](suppliers.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english)

Покупатель спрашивает, куда вернуть товар поставщика `S-0040`. В истории чата есть рекомендация отправить его на WH-07, а в новой редакции договора указан WH-12. Ассистенту нужен действующий склад и источник, который можно показать оператору.

Приложение хранит в [мастер-записи поставщика](mdm.md) связь между фактом и пунктом договора. При публикации ответа приложение включает использованные факты, источники и связи между ними во фрагмент ребра от поставщика к ответу. Так можно восстановить основания старого ответа после смены договора.

![В ответе A-0040 осталась ссылка на V1-0040. На сайте и в действующей редакции V2-0040 указан WH-12.](../brand/knowledge.png)

## English

**A knowledge base for an AI support assistant**

A customer wants to return a product from supplier S-0040. An old chat reply says WH-07. The new contract says WH-12. The assistant retrieves a fact and its source from the supplier fragment. Every published answer has an edge whose fragment records the evidence used at generation time. The current web answer and the master record share the same evidence. The application supplies the facts and runs the language model.

<details>
<summary>Diagram in English</summary>

![Chat reply A-0040 cites V1-0040. The current web reply cites V2-0040 and points to WH-12.](../brand/knowledge.en.png)

</details>

## Запросы / Queries

[Загрузите справочник поставщиков](suppliers.md) один раз для всех трёх примеров. Запускайте запросы по отдельности в Workspace.

[Load the supplier data](suppliers.md#english) once for all three examples. Run the queries separately in Workspace.

### Что передать языковой модели

Retrieve the current return warehouse and its supporting clause.

```text
FROM NODE AS v WHERE v.supplier_id = 'S-0040'
MATCH MEMBER EDGE proof IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
WHERE proof.evidence = 'returns' AND NODE(proof._to).in_force = true
RETURN NODE(proof._from).return_site AS depot, NODE(proof._to).clause AS source_id
```

| depot | source_id |
| --- | --- |
| WH-12 | V2-0040 |

Приложение может передать модели эти два поля и показать оператору ответ «Отправьте товар на склад WH-12. Основание — пункт V2-0040». Формулировку создаёт приложение. Запрос возвращает только проверяемые данные.

### Какой ответ нужно исправить

Trace the published reply that still cites an expired clause.

```text
FROM EDGE AS trace WHERE NODE(trace._from).supplier_id = 'S-0040'
  AND NODE(trace._to).published = true
MATCH MEMBER EDGE proof IN FRAGMENT FRAGMENT_BY_ID(trace._fragment)
WHERE NODE(proof._to).in_force = false
RETURN NODE(trace._to).reply_id AS answer, trace.medium AS channel,
       NODE(proof._from).return_site AS depot, NODE(proof._to).clause AS source_id
```

| answer | channel | depot | source_id |
| --- | --- | --- | --- |
| A-0040 | chat | WH-07 | V1-0040 |

У ответа `B-0040` на сайте и у мастер-записи одна и та же связь с V2-0040. Он не попадает в очередь.

### Проверка 2 000 сохранённых ответов

Count published replies that cite an expired clause. Exclude archived replies.

```text
FROM EDGE AS trace WHERE trace.medium IS NOT NULL AND NODE(trace._to).published = true
MATCH MEMBER EDGE proof IN FRAGMENT FRAGMENT_BY_ID(trace._fragment)
WHERE NODE(proof._to).in_force = false
RETURN trace.medium AS channel, COUNT(DISTINCT trace._to) AS replies
GROUP BY channel
```

| channel | replies |
| --- | --- |
| chat | 250 |

На проверку попадут 250 ответов в чате. Ещё 750 ответов со старой редакцией уже сняты с публикации. Все 1 000 ответов на сайте используют действующую редакцию.

Приложение заранее извлекает факты и отмечает статус источников. Поиск по графу проверяет сохранённые ссылки. Для проверки смысла самого текста нужна отдельная сверка.

[Управление доступом](access.md) · [MDM](mdm.md) · [База знаний для ИИ](knowledge.md) · [MDB Query](../query.md)
