# Анализ социальных сетей

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [English](social.en.md)

У студии и лаборатории два проекта, «Исследование» и «Дизайн». В каком проекте вся переписка с партнёром проходит через Миру?

В программе «Атлас» команды связаны двумя рёбрами, по одному на проект. Внутри каждого ребра хранится граф контактов. Узел Миры входит в оба графа, узел Сэма — только в «Дизайне».

![Мира общается с Ли в проекте «Исследование». В проекте «Дизайн» с Ари общаются Мира и Сэм.](../brand/social.png)

Аналитик сравнивает состав команд с фактическими контактами. Второй запрос исключает исходящие сообщения Миры из выборки. В модели остаётся контакт Сэма и Ари в проекте «Дизайн». Такой срез показывает зависимость от участника в пределах записанных контактов.

## Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните каждый блок записи один раз, затем запускайте запросы чтения по отдельности.

```text
WRITE {
  CREATE NODE AS a SET org = 'Студия';
  CREATE NODE AS b SET org = 'Лаборатория';
  CREATE NODE AS x SET person = 'Мира';
  CREATE NODE AS y SET person = 'Ли';
  CREATE NODE AS z SET person = 'Ари';
  CREATE NODE AS u SET person = 'Сэм';
  CREATE NODE AS project SET program = 'Атлас';
  CREATE EDGE FROM a TO b AS p SET channel = 'Исследование';
  CREATE EDGE FROM a TO b AS q SET channel = 'Дизайн';
  CREATE EDGE FROM x TO y AS e SET contact = 'рецензия';
  CREATE EDGE FROM x TO z AS e2 SET contact = 'задание';
  CREATE EDGE FROM u TO z AS e3 SET contact = 'обсуждение';
  ADD (a) >> (x);
  ADD (a) >> (u);
  ADD (b) >> (y);
  ADD (b) >> (z);
  ADD [p] >> (x);
  ADD [p] >> (y);
  ADD [p] >> [e];
  ADD [q] >> (x);
  ADD [q] >> (z);
  ADD [q] >> (u);
  ADD [q] >> [e2];
  ADD [q] >> [e3];
  ADD (project) >> [p];
  ADD (project) >> [q];
  RETURN a, b, p, q, project
}
```

## С кем и по какому поводу общалась Мира?

```text
FROM NODE AS person WHERE person.person = 'Мира'
MATCH (person)-[e]->(peer)
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN peer.person AS colleague, e.contact AS contact
ORDER BY colleague
```

| colleague | contact |
| --- | --- |
| Ари | задание |
| Ли | рецензия |

## В каких проектах остаются контакты других участников?

```text
FROM EDGE AS e WHERE e.contact IS NOT NULL AND NODE(e._from).person <> 'Мира'
MATCH [e] << [container]
MATCH (srcNode)-[e]->(dstNode)
RETURN container.channel AS channel, srcNode.person AS sender,
       dstNode.person AS recipient
```

| channel | sender | recipient |
| --- | --- | --- |
| Дизайн | Сэм | Ари |

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
