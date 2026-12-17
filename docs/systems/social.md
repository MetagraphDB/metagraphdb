# Анализ социальных сетей

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [English](social.en.md)

У студии и лаборатории два проекта, «Исследование» и «Дизайн». В каком проекте вся переписка с партнёром проходит через Миру?

В программе «Атлас» команды связаны двумя рёбрами, по одному на проект. Внутри каждого ребра хранится граф контактов. Узел Миры входит в оба графа, узел Сэма — только в «Дизайне».

![Мира общается с Ли в проекте «Исследование». В проекте «Дизайн» с Ари общаются Мира и Сэм.](../brand/social.png)

Аналитик сравнивает состав команд с фактическими контактами. Второй запрос исключает исходящие сообщения Миры из выборки. В модели остаётся контакт Сэма и Ари в проекте «Дизайн». Такой срез показывает зависимость от участника в пределах записанных контактов.

## Данные

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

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
  CREATE FRAGMENT FOR a AS f_a;
  ADD x TO f_a;
  ADD u TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD y TO f_b;
  ADD z TO f_b;
  CREATE FRAGMENT FOR p AS f_p;
  ADD x TO f_p;
  ADD y TO f_p;
  ADD e TO f_p;
  CREATE FRAGMENT FOR q AS f_q;
  ADD x TO f_q;
  ADD z TO f_q;
  ADD u TO f_q;
  ADD e2 TO f_q;
  ADD e3 TO f_q;
  CREATE FRAGMENT FOR project AS f_project;
  ADD p TO f_project;
  ADD q TO f_project;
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
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN EDGE(f._owner).channel AS channel, NODE(e._from).person AS sender,
       NODE(e._to).person AS recipient
```

| channel | sender | recipient |
| --- | --- | --- |
| Дизайн | Сэм | Ари |

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
