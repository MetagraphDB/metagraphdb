# Группировка, подсчёт и устранение повторов

[Справочник MDB Query](query.md) · [GROUP BY](#group-by) · [HAVING](#having) · [DISTINCT](#distinct) · [COUNT](#count) · [SUM и AVG](#sum-и-avg) · [MIN и MAX](#min-и-max) · [COLLECT](#collect) · [COUNT по шаблону](#count-в-фигурных-скобках) · [English](query-aggregation.en.md)

Агрегат вычисляет одно значение на группу входных строк. Для подсчёта по всему входу опустите `GROUP BY`. В `RETURN` агрегированный результат становится ответом. В `WITH` каждая группа даёт строку следующему этапу.

```ebnf
проекция = ( RETURN | WITH ) [ DISTINCT ] столбец { "," столбец }
           [ GROUP BY ключ { "," ключ } ] [ HAVING условие ]
           [ ORDER BY сортировка ] [ страница ]
столбец  = выражение [ AS имя ] | агрегат AS имя
агрегат  = COUNT "(" "*" ")"
         | ( COUNT | SUM | AVG | MIN | MAX | COLLECT )
           "(" [ DISTINCT ] выражение ")"
```

В проекции у каждого агрегата обязательно собственное имя `AS`. Вычисленное значение можно использовать в `HAVING`, `ORDER BY` или следующем этапе. Нельзя вложить один агрегат в другой, поместить агрегат в `WHERE` или сослаться на его имя из соседнего столбца той же проекции. Для дополнительного вычисления используйте [`WITH`](query-pipeline.md#with).

Примеры используют [маршрут Москва → Казань](model.md#маршрут-в-одной-транзакции), созданный в пустой базе с `machine_id = 1`. Из трёх рёбер у двух есть свойство `hours` со значениями 4 и 6. У «Экспресса» оно отсутствует.

## Пустые входы и типы

| Агрегат | Допустимый вход | Тип результата | Пустой вход без `GROUP BY` |
|---|---|---|---|
| `COUNT(*)` | Все строки | Int64 | 0 |
| `COUNT(x)` | Значения, включая сущности, пути и коллекции | Int64 | 0 |
| `SUM(x)` | Int64, float64 или decimal | Тип слагаемых | NULL |
| `AVG(x)` | Int64, float64 или decimal | float64 для первых двух, decimal для decimal | NULL |
| `MIN(x)`, `MAX(x)` | Скалярные значения | Тип выбранного значения | NULL |
| `COLLECT(x)` | Значения, включая сущности, пути и коллекции | Список | `[]` |

Все агрегаты с аргументом пропускают NULL, в том числе отсутствующие свойства. Если в непустой группе все значения NULL, итог по этому столбцу совпадает с последней графой таблицы. `COUNT(*)` в такой группе по-прежнему считает строки.

На пустом входе без `GROUP BY` формируется одна строка, с `GROUP BY` — ни одной. После агрегации `HAVING` и границы страницы могут исключить строку.

```text
FROM EDGE AS e WHERE e.hours > 24
RETURN COUNT(*) AS rowsSeen, COUNT(e.hours) AS observations,
       SUM(e.hours) AS total, AVG(e.hours) AS mean,
       MIN(e.hours) AS shortest, MAX(e.hours) AS longest,
       COLLECT(e.hours) AS durations
```

**Ответ** — `rowsSeen = 0, observations = 0, total = NULL, mean = NULL, shortest = NULL, longest = NULL, durations = []`.

## GROUP BY

`GROUP BY ключ [, ключ …]` собирает одну группу на каждое сочетание значений ключей. Ключ задаётся выражением или именем выходного столбца. Агрегат не может быть ключом. При группировке все обычные столбцы проекции должны входить в ключи. Для глобальной агрегации без `GROUP BY` оставьте в проекции только агрегаты.

Ключ может отсутствовать в проекции. Для группировки по выражению повторите само выражение или его имя. Группировки по `n` недостаточно для проекции `n.name`. Без агрегатов `GROUP BY` по-прежнему даёт одну строку на ключ.

```text
FROM EDGE AS e
RETURN e._to AS destination, COUNT(*) AS arrivals,
       COUNT(e.hours) AS known, SUM(e.hours) AS hours
GROUP BY destination
ORDER BY destination
```

**Ответ** — `(node-2:1, 2, 1, 6)`, `(node-3:1, 1, 1, 4)`.

```text
FROM EDGE AS e
RETURN e._from AS origin, e._to AS destination, COUNT(*) AS parallel
GROUP BY origin, destination
ORDER BY origin, destination
```

**Ответ** — `(node-1:1, node-2:1, 1)`, `(node-1:1, node-3:1, 1)`, `(node-3:1, node-2:1, 1)`.

## HAVING

`HAVING условие` применяется после расчёта каждой группы. Видны выходные имена, сгруппированные поля и вызовы агрегатов. Аргумент агрегата вычисляется в области исходных строк. Дополнительный агрегат в `HAVING` не добавляет столбец ответа. Пропускаются только группы с результатом TRUE. Без `GROUP BY` или агрегата в проекции `HAVING` недопустим.

```text
FROM EDGE AS e
RETURN e._to AS destination, COUNT(*) AS arrivals
GROUP BY destination
HAVING arrivals >= 2 AND MAX(e.hours) <= 6
ORDER BY arrivals DESC
```

**Ответ** — `destination = node-2:1, arrivals = 2`.

### Продолжение запроса после группировки

После `WITH` доступны только имена проекции. Если ключ группы — GraphID узла, его можно передать в `NODE(ключ)`.

```text
FROM EDGE AS e
WITH e._to AS destination, COUNT(*) AS arrivals
GROUP BY destination HAVING arrivals >= 2
RETURN SCALAR {
  FROM NODE(destination) AS n RETURN n.name
} AS city, arrivals
```

**Ответ** — `city = 'Казань', arrivals = 2`.

## DISTINCT

Порядок обработки в одной проекции — входные строки с их `WHERE`, группировка и агрегаты, `HAVING`, удаление повторов результата, сортировка, пропуск `OFFSET` и выдача `LIMIT`.

| Позиция | Единица сравнения | Область действия |
|---|---|---|
| `RETURN DISTINCT x, y` | Пара `(x, y)` | Весь выход ветви |
| `WITH DISTINCT x` | Строка из одного столбца | Промежуточный результат |
| `COUNT(DISTINCT x)` и другие агрегаты с аргументом | Значение аргумента, кроме NULL | Только этот агрегат, отдельно в каждой группе |
| [`LIST_DISTINCT(xs)`](query-lambdas.md#distinct-и-list_distinct) | Элемент списка, включая NULL | Одна ячейка |

После `DISTINCT` или агрегации сортировать можно лишь по скалярным выходным столбцам.

```text
FROM EDGE AS e
RETURN DISTINCT e._to AS destination
ORDER BY destination
```

**Ответ** — `(node-2:1)`, `(node-3:1)`.

### Как сравниваются ключи

Эти правила общие для `GROUP BY`, `DISTINCT` и [операций над строками](query-pipeline.md#union-union-all-intersect-и-except).

- NULL соответствует одному ключу независимо от причины отсутствия значения.
- У скаляров учитывается тип. Целое `1` и строка `'1'` различны.
- Сущности сравниваются по GraphID, даже если доступные сведения об их связях различаются. Сама сущность и отдельно выведенный идентификатор имеют разные типы.
- У пути учитываются последовательности узлов и рёбер. Параллельные рёбра могут различать два пути с одними и теми же узлами.
- У списка существенны порядок и число элементов. В словаре сравниваются имена ключей и их значения, порядок полей роли не играет.

Без `ORDER BY` порядок групп не гарантирован.

```text
FROM NODE('node-1:1') AS n
UNWIND [1, '1', 1, NULL, NULL] AS x
RETURN x, COUNT(*) AS copies
GROUP BY x
```

**Ответ** — `(1, 2)`, `('1', 1)`, `(NULL, 2)`.

## COUNT

`COUNT(*)` считает строки, `COUNT(x)` — значения, отличные от NULL, `COUNT(DISTINCT x)` — различные значения после исключения NULL. Форма `COUNT(DISTINCT *)` недопустима. Для подсчёта различных сочетаний полей сначала выполните `WITH DISTINCT a, b`.

После `MATCH` каждое совпадение с узлом `b` увеличивает `COUNT(b)`. В `COUNT(DISTINCT b)` каждый узел учитывается один раз.

```text
FROM EDGE AS e
RETURN COUNT(*) AS edges, COUNT(e.hours) AS measured,
       COUNT(DISTINCT e._to) AS destinations
```

**Ответ** — `edges = 3, measured = 2, destinations = 2`.

## SUM и AVG

`SUM([DISTINCT] x)` складывает значения одного числового типа внутри группы. `AVG([DISTINCT] x)` делит сумму на количество учтённых значений. `DISTINCT` сначала исключает повторы, поэтому меняет и числитель, и знаменатель среднего.

- Переполнение целочисленной суммы или получение бесконечности при суммировании float64 вызывает ошибку. Для среднего Int64 и float64 исполнитель накапливает точное отношение перед преобразованием в float64.
- У decimal при делении результат округляется до 18 знаков после запятой. Преобразования и ограничения описаны в [справочнике типов](attribute-types.md).

```text
FROM NODE('node-1:1') AS n
UNWIND [4, 4, 6, NULL] AS h
RETURN SUM(h) AS total, SUM(DISTINCT h) AS uniqueTotal,
       AVG(h) AS mean, AVG(DISTINCT h) AS uniqueMean
```

**Ответ** — `total = 14, uniqueTotal = 10, mean = 4.666666666666667, uniqueMean = 5`.

### Неоднородные числовые группы

Разные числовые типы внутри группы вызывают ошибку. Приведите значения к одному типу до накопления, например через `SUM(decimal(x))` или `AVG(decimal(x))`.

```text
FROM NODE('node-1:1') AS n
UNWIND [1, decimal(2)] AS x
RETURN AVG(decimal(x)) AS mean
```

**Ответ** — `1.5`.

## MIN и MAX

`MIN([DISTINCT] x)` и `MAX([DISTINCT] x)` выбирают крайние скалярные значения, отличные от NULL, по [порядку сортировки](query-results.md#order-by). Аргументом может быть, например, число, строка, дата или GraphID. При смешении динамических типов учитывается порядок типов. Для числового минимума по неоднородным данным приведите их к общему типу. Удаление повторов не меняет экстремум, но требует памяти.

Агрегаты вычисляются независимо. Для получения всей строки с минимумом исключите NULL и используйте `ORDER BY поле, идентификатор LIMIT 1`.

```text
FROM EDGE AS e
RETURN MIN(e.hours) AS shortest, MAX(e.hours) AS longest,
       MIN(e._id) AS firstEdge
```

**Ответ** — `shortest = 4, longest = 6, firstEdge = edge-1:1`.

## COLLECT

`COLLECT([DISTINCT] x)` возвращает список в порядке поступления строк. Пропускает NULL и сохраняет повторы, если не указан `DISTINCT`. Только при явной сортировке входа можно полагаться на конкретный порядок. Сортировка после `RETURN` упорядочивает готовые группы, не элементы списков.

Чтобы сохранить NULL, используйте [подзапрос `COLLECT { … }`](query-subqueries.md#collect-в-фигурных-скобках). Полученный список можно развернуть через [`UNWIND`](query-pipeline.md#unwind).

```text
FROM EDGE AS e
WITH e ORDER BY e._id
RETURN COLLECT(e.hours) AS durations, COLLECT(DISTINCT e._to) AS cities
```

**Ответ** — `durations = [4, 6], cities = [node-2:1, node-3:1]`.

## COUNT в фигурных скобках

```ebnf
COUNT "{" MATCH ( фиксированный_шаблон | шаблон_фрагмента )
      [ WHERE условие ] "}"
```

`COUNT { MATCH … }` вычисляет число совпадений **на одну текущую строку**. Группировки внешних строк не происходит. Доступны внешние имена. Имя, впервые введённое внутри блока, снаружи недоступно. У графового шаблона начальный узел уже связан. Внутренний `WHERE` фильтрует совпадения до подсчёта. Если их нет, получается 0.

Для сохранения самих совпадений и строк без совпадений используйте [`OPTIONAL MATCH`](query-pipeline.md#match-и-optional-match). Для подсчёта строк запроса с `WITH` или `GROUP BY` используйте [скалярный подзапрос](query-subqueries.md#scalar-и-круглые-скобки) с `COUNT(*)`.

```text
FROM NODE AS a
RETURN a.name AS city,
       COUNT { MATCH (a)-[e]->(b) WHERE e.hours IS NOT NULL } AS measured
ORDER BY city
```

**Ответ** — `('Казань', 0)`, `('Москва', 1)`, `('Нижний Новгород', 1)`.

```text
FROM FRAGMENT AS f
RETURN f._id, COUNT { MATCH MEMBER m IN FRAGMENT f } AS participants,
       COUNT { MATCH MEMBER EDGE e IN FRAGMENT f } AS legs
```

**Ответ** — `_id = fragment-1:1, participants = 5, legs = 2`.

## Пределы

Ключи группировки, наборы уникальных значений, накопленные списки и сортировка расходуют `query.sort_max_bytes`. Общие ограничения работы и размера ответа см. в [конфигурации](configuration.md). Внешний `LIMIT` ограничивает число выдаваемых групп. Для вычисления суммы или среднего всё равно нужно обработать все строки соответствующей группы.
