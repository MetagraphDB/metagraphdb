# Транспорт

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](transit.en.md)

## Какие маршруты используют закрытый перегон?

Каждый маршрут содержит остановки и направленные перегоны. Два маршрута проходят по общему участку A → B. Обратный рейс B → A использует другое ребро.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

```text
WRITE {
  CREATE NODE AS a SET stop_code = 'A';
  CREATE NODE AS b SET stop_code = 'B';
  CREATE NODE AS c SET stop_code = 'C';
  CREATE NODE AS l1 SET line_code = 'L1';
  CREATE NODE AS l2 SET line_code = 'L2';
  CREATE NODE AS l3 SET line_code = 'L3';
  CREATE EDGE FROM a TO b AS ab SET segment = 'AB';
  CREATE EDGE FROM b TO c AS bc SET segment = 'BC';
  CREATE EDGE FROM b TO a AS ba SET segment = 'BA';
  ADD (l1) >> (a); ADD (l1) >> (b); ADD (l1) >> [ab];
  ADD (l2) >> (a); ADD (l2) >> (b); ADD (l2) >> (c); ADD (l2) >> [ab]; ADD (l2) >> [bc];
  ADD (l3) >> (a); ADD (l3) >> (b); ADD (l3) >> [ba];
  RETURN l1, l2, l3
}
```

### 2. Запрос

```text
FROM EDGE AS section WHERE section.segment = 'AB'
MATCH [section] << (container)
RETURN container.line_code AS line
ORDER BY line
```

### 3. Результат

| line |
| --- |
| L1 |
| L2 |
