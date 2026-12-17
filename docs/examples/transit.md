# Транспорт / Public transit

[Все примеры / All examples](README.md) · [Запуск / Setup](../payment.md)

## Какие маршруты используют закрытый перегон?

Каждый маршрут содержит остановки и направленные перегоны. Два маршрута проходят по общему участку A → B. Обратный рейс B → A использует другое ребро.

**Which lines use the closed track segment?** Two lines share A → B. The reverse service connects the same stops using a different edge.

### 1. Данные / Sample data

Выполните блок один раз в демобазе. / Run this block once in the demo database.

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
  CREATE FRAGMENT FOR l1 AS f_l1;
  ADD a TO f_l1; ADD b TO f_l1; ADD ab TO f_l1;
  CREATE FRAGMENT FOR l2 AS f_l2;
  ADD a TO f_l2; ADD b TO f_l2; ADD c TO f_l2; ADD ab TO f_l2; ADD bc TO f_l2;
  CREATE FRAGMENT FOR l3 AS f_l3;
  ADD a TO f_l3; ADD b TO f_l3; ADD ba TO f_l3;
  RETURN l1, l2, l3
}
```

### 2. Запрос / Query

```text
FROM EDGE AS section WHERE section.segment = 'AB'
MATCH FRAGMENT f CONTAINING section DIRECTLY
RETURN NODE(f._owner).line_code AS line
ORDER BY line
```

### 3. Результат / Result

| line |
| --- |
| L1 |
| L2 |
