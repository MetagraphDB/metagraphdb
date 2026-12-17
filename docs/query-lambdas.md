# Списки, словари и кванторы

[Справочник MDB Query](query.md) · [UNWIND](query-pipeline.md#unwind) · [Подзапросы](query-subqueries.md) · [Множества](query-sets.md) · [English](query-lambdas.en.md)

[Литералы](#списки-и-словари) · [Параметры](#параметры-коллекций) · [Кванторы](#any-all-none-и-single) · [FILTER и MAP](#filter-и-map) · [REDUCE](#reduce) · [FLATTEN](#flatten) · [DISTINCT](#distinct-и-list_distinct)

Коллекция занимает одну ячейку строки. Например, `MAP` возвращает список в этой ячейке. Чтобы получить строку на каждый элемент, примените `UNWIND`. Обратная операция `COLLECT(x)` собирает значения из строк группы, пропуская NULL, а `COLLECT { … }` сохраняет и строки с NULL.

Примеры используют [маршрут Москва → Казань](model.md#маршрут-в-одной-транзакции), созданный один раз в пустой базе с `machine_id = 1`. Узел `node-1:1` даёт одну исходную строку для вычисления выражений. В своей базе подставьте ID существующего узла.

## Списки и словари

```ebnf
список  = "[" [ значение { "," значение } ] "]"
словарь = "{" [ пара { "," пара } ] "}"
пара    = ( имя | строка ) ":" значение
поле    = словарь "." ( имя | строка )
```

- **Список** сохраняет порядок, повторы и NULL. Элементы могут иметь разные типы. Обращение по позиции через `xs[0]` в 0.12 не предусмотрено.
- **Словарь** сопоставляет уникальным строковым ключам значения. `city` и `'city'` обозначают один ключ, `City` — другой. Порядок полей при сравнении словарей не учитывается. Для пробелов и знаков препинания заключайте ключ в одинарные кавычки.
- **Значение** может быть скаляром, объектом, путём или коллекцией. Источники строк `MEMBERS`, `ENTITIES` и `FRAGMENT_OCCURRENCES` нельзя непосредственно поместить внутрь литерала. Для получения списка объектов из источника используйте [подзапрос COLLECT](query-subqueries.md#collect-в-фигурных-скобках).

Отсутствующий ключ и ключ со значением NULL при чтении поля словаря дают NULL. Проверка `IS MISSING` предназначена для пользовательских свойств сущностей.

```text
FROM NODE('node-1:1') AS n
WITH {city: n.name, 'рейсы в день': 2, times: [4, 6]} AS info
RETURN info.city AS city, info.'рейсы в день' AS daily,
       info.times AS times, info.unknown AS absent
```

**Ответ** — `city = 'Москва', daily = 2, times = [4, 6], absent = NULL`.

`LENGTH(xs)` считает элементы верхнего уровня, включая NULL. Для `[]` результат равен нулю. `SIZE` предназначена для потоков участников и вхождений. `LENGTH(MEMBERS(f))` и `SIZE(MEMBERS(f))` считают прямых участников.

```text
FROM NODE('node-1:1') AS n
RETURN LENGTH([n, NULL, [4, 6]]) AS items, [] AS emptyList, {} AS emptyMap
```

**Ответ** — `items = 3, emptyList = [], emptyMap = {}`.

## Параметры коллекций

| Вход | Что можно передать | Использование |
|---|---|---|
| `list.values` | Последовательность скалярных `QueryInputValue` | `UNWIND $hours AS h`, `x IN $hours`, `MAP(h IN $hours …)` |
| `mapValue.values` | Скалярные `QueryInputValue` по ключу | `$policy.maxHours`, [`UPDATE n SET $fields`](query-writes.md) |
| `graphIds.ids` | Список GraphID | `ENTITIES($ids)` и проверки по идентификаторам |

Входные `list` и `mapValue` не кодируют вложенные коллекции. В ответе у `QueryValue.list.values` и `QueryValue.properties.values` вложенность допустима. JSON-представление `int64` использует строку. Например, `{"integerValue":"4"}` передаёт целое число 4.

В [Workspace](workspace.md) передайте в панели параметров следующую карту. В gRPC она соответствует [карте `typedParameters`](query-parameters.md#list-и-mapvalue). После выполнения запроса очистите параметры.

```json
{
  "hours": {"list":{"values":[{"integerValue":"4"},{"integerValue":"6"}]}},
  "policy": {"mapValue":{"values":{"maxHours":{"integerValue":"5"}}}}
}
```

```text
FROM NODE('node-1:1') AS n
RETURN FILTER(h IN $hours WHERE h <= $policy.maxHours) AS shortLegs
```

**Ответ** — `[4]`.

## Переменные и тип элемента

В записях ниже `xs` — выражение списка, `x` — локальное имя элемента. Список вычисляется в области внешней строки. Локальное имя доступно только внутри условия после `WHERE` либо выражения после `|`. Начальное значение `REDUCE` также использует внешнюю область. Имена элемента и аккумулятора должны быть свободны и отличаться друг от друга.

Во вложенных выражениях доступны переменные внешних уровней. Их имена нельзя занять повторно.

```text
FROM NODE('node-1:1') AS n
RETURN MAP(x IN [1, 2] | MAP(y IN [10, 20] | x + y)) AS sums
```

**Ответ** — `[[11, 21], [12, 22]]`.

Для списка узлов с NULL доступ к свойствам сохраняется. В смешанном списке вроде `[n, 1]` компилятор не разрешит обращение к свойству элемента. Для динамического поля словаря функция проверяет тип списка при выполнении.

В позиции списка `MEMBERS(f)` даёт GraphID прямых участников. В `FROM MEMBERS(f) AS m` переменная `m` обозначает сам объект.

Для поиска фрагментов по набору участников см. также [`CONTAINS ALL`](query-sets.md).

```text
FROM FRAGMENT AS f
RETURN ALL(id IN [graph_id('node-1:1'), graph_id('edge-2:1')]
           WHERE id IN MEMBERS(f)) AS containsBoth,
       LENGTH(MEMBERS(f)) AS directCount
```

**Ответ** — `containsBoth = TRUE, directCount = 5`.

## ANY, ALL, NONE и SINGLE

```ebnf
( ANY | ALL | NONE | SINGLE ) "(" x IN xs WHERE условие ")"
```

Результат — Bool или NULL. Для каждого элемента проверяется [предикат](query-predicates.md). Условие может ссылаться на внешние переменные. Одинаковые элементы проверяются отдельно.

| Квантор | Когда результат TRUE | Когда можно прекратить проверку |
|---|---|---|
| `ANY` | Есть хотя бы одно TRUE | Первое TRUE |
| `ALL` | Все результаты TRUE | Первое FALSE |
| `NONE` | Нет TRUE и нет неизвестных | Первое TRUE |
| `SINGLE` | Ровно одно TRUE, остальные FALSE | Второе TRUE |

Ранний выход относится к проверке элементов. Ошибка при построении самого входного списка по-прежнему прерывает запрос. Если неизвестное значение способно изменить ответ, квантор возвращает NULL. В `WHERE` проходят только строки со значением TRUE.

Для условия `x > 0` действуют следующие результаты.

| `xs` | `ANY` | `ALL` | `NONE` | `SINGLE` |
|---|---|---|---|---|
| `[]` | FALSE | TRUE | TRUE | FALSE |
| `[0, 0]` | FALSE | FALSE | TRUE | FALSE |
| `[1, 0]` | TRUE | FALSE | FALSE | TRUE |
| `[1, NULL]` | TRUE | NULL | FALSE | NULL |
| `[0, NULL]` | NULL | FALSE | NULL | NULL |
| `[1, 1, NULL]` | TRUE | NULL | FALSE | FALSE |
| `NULL` | NULL | NULL | NULL | NULL |

```text
FROM NODE('node-1:1') AS n
WITH [1, NULL] AS xs
RETURN ANY(x IN xs WHERE x > 0) AS somePositive,
       ALL(x IN xs WHERE x > 0) AS allPositive,
       NONE(x IN xs WHERE x > 0) AS noPositive,
       SINGLE(x IN xs WHERE x > 0) AS onePositive
```

**Ответ** — `somePositive = TRUE, allPositive = NULL, noPositive = FALSE, onePositive = NULL`.

Если пропуск свойства должен считаться несовпадением, задайте подстановку через `COALESCE`. Без неё `SINGLE` может вернуть NULL даже при одном TRUE.

```text
FROM FRAGMENT AS f
WHERE SINGLE(v IN COLLECT {
    FROM MEMBERS(f) AS m RETURN m
} WHERE v.name = 'Казань')
RETURN f._id
```

**Ответ** — 0 строк.

## FILTER и MAP

```ebnf
FILTER "(" x IN xs WHERE условие ")"
MAP    "(" x IN xs "|" значение ")"
```

`FILTER` сохраняет исходные элементы с результатом TRUE. FALSE и NULL отбрасываются. `MAP` вычисляет одно значение на каждый элемент, включая NULL. Порядок элементов сохраняется. Обе функции на пустом списке возвращают `[]`, на NULL — NULL.

```text
FROM NODE('node-1:1') AS n
WITH [4, NULL, 6, 4] AS hours
RETURN FILTER(h IN hours WHERE h < 6) AS shortLegs,
       MAP(h IN hours | h * 60) AS minutes
```

**Ответ** — `shortLegs = [4, 4], minutes = [240, NULL, 360, 240]`.

## REDUCE

```ebnf
REDUCE "(" acc "=" начало "," x IN xs "|" шаг ")"
```

`acc` — аккумулятор. Первый шаг использует `начало`, каждый следующий получает предыдущий результат. Итогом служит последнее значение выражения `шаг`. Для пустого списка возвращается `начало`, для NULL — NULL. Пропущенные элементы автоматически не отбрасываются.

У аккумулятора один скалярный тип, NULL допустим. Для дробных результатов начните, например, с `decimal(0)` и приводите аргумент к `decimal`. Смена типа, список или словарь в качестве результата шага вызывают ошибку.

```text
FROM NODE('node-1:1') AS n
RETURN REDUCE(total = 0, h IN [4, NULL, 6] | total + COALESCE(h, 0)) AS hours,
       REDUCE(leftOver = 20, h IN [4, 6] | leftOver - h) AS remaining
```

**Ответ** — `hours = 10, remaining = 10`.

## FLATTEN

`FLATTEN(xs)` рекурсивно раскрывает вложенные списки слева направо, пока каждый элемент не перестанет быть списком. Словари и NULL сохраняются, пустые списки не добавляют элементов. `FLATTEN([])` даёт `[]`, `FLATTEN(NULL)` даёт NULL.

```text
FROM NODE('node-1:1') AS n
RETURN FLATTEN([[3], [], [NULL, [2, 3]], {k: [4]}]) AS flat
```

**Ответ** — `[3, NULL, 2, 3, {k: [4]}]`.

## DISTINCT и LIST_DISTINCT

`DISTINCT(xs)` и `LIST_DISTINCT(xs)` возвращают список первых вхождений в исходном порядке. Равенство учитывает тип, значения и структуру по [правилам DISTINCT](query-aggregation.md#distinct). Все NULL дают один элемент. Для пустого списка результат `[]`, для NULL — NULL.

```text
FROM NODE('node-1:1') AS n
RETURN DISTINCT([3, NULL, 3, 1, NULL]) AS uniqueValues,
       LIST_DISTINCT([1, '1', 1]) AS typedValues
```

**Ответ** — `uniqueValues = [3, NULL, 1], typedValues = [1, '1']`.

### Две разные области удаления повторов

В начале проекции после `RETURN` или `WITH` учитывайте пробел и известный компилятору тип.

| Форма | Область действия |
|---|---|
| `RETURN DISTINCT(xs) AS ys`, если `xs` заведомо список | Убирает повторы элементов внутри каждой строки |
| `RETURN DISTINCT (xs) AS ys` | Убирает повторы строк, сохраняет повторы внутри списка |
| `RETURN DISTINCT(n._id)` | Для скаляра действует как удаление повторов строк |
| `RETURN LIST_DISTINCT(info.times) AS ys` | Явно выбирает функцию списка для динамического поля |

Чтобы убрать повторы и внутри списков, и среди строк, используйте `RETURN DISTINCT LIST_DISTINCT(xs) AS ys`.

```text
FROM NODE AS n
WITH [1, 1, 3] AS xs
RETURN DISTINCT(xs) AS ys
```

**Ответ** — `([1, 3])`, `([1, 3])`, `([1, 3])`.

```text
FROM NODE AS n
WITH [1, 1, 3] AS xs
RETURN DISTINCT (xs) AS ys
```

**Ответ** — `[1, 1, 3]`.

## Запись и пределы

Для отдельного свойства в `SET` нужен скаляр или NULL. Целый словарь в `SET $fields` задаёт несколько присваиваний. При ошибке изменения [откатываются вместе](write.md).

Литерал и параметр коллекции ограничены `query.read_max_ids`, вложенность выражений — `query.expression_max_depth`. Проверка элементов расходует `query.work_budget`. Для построения и устранения повторов списков учитывайте `query.sort_max_bytes` и `system.query_result_max_bytes`. См. [настройки](configuration.md).

```text
WRITE {
  CREATE NODE AS n SET total = REDUCE(acc = 0, x IN [3, 5, 7] | acc + x),
                       positive = ALL(x IN [3, 5, 7] WHERE x > 0);
  RETURN n.total, n.positive
}
```

**Ответ** — `total = 15, positive = TRUE`.
