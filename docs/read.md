# Источники и поля объектов

[Справочник MDB Query](query.md) · [Указатель](query-index.md) · [Данные для примеров](model.md#маршрут-в-одной-транзакции) · [English](read.en.md)

[FROM и AS](#источники) · [Поиск по ID](#поиск-по-graphid) · [ENTITIES](#entities) · [Системные поля](#системные-поля) · [WHERE](#фильтры-и-результат)

## Источники

```ebnf
FROM источник AS переменная [ WHERE условие ] … RETURN столбцы
```

Источник определяет **сколько строк** войдёт в первый этап и **какие операции** доступны над значением в каждой строке. Имя после `AS` обязательно, даже когда результатом будет только `COUNT(*)`. Все части одного запроса чтения работают с одним снимком. Порядок обхода физических записей не задаёт порядок выдачи.

| Вместо `источник` | Тип привязки | Одна строка на… |
|---|---|---|
| `NODE`, `EDGE`, `FRAGMENT` | Узел, ребро или фрагмент | Каждый объект выбранного вида |
| `METAGRAPH` | Сущность смешанного вида | Каждый узел, ребро и фрагмент |
| `NODE(id)`, `EDGE(id)`, `FRAGMENT(id)`, `FRAGMENT_BY_ID(id)` | Один известный вид | Найденный объект, максимум одна строка |
| `ENTITIES($ids)` | Сущность смешанного вида | Каждую найденную позицию входного списка |
| [`TYPE(T)`](query-types.md#from-type) | Узел или ребро, согласно объявлению | Каждый объект, имеющий тип `T` |
| [`VIEW(v)`](query-catalog.md#create-view) | Словарь столбцов | Каждую строку представления |
| [`MEMBERS(f)`](fragments.md#прямой-состав) | Участник, узел либо ребро | Каждое прямое включение |
| [`FRAGMENT_OCCURRENCES(f)`](fragments.md#потомки-и-вхождения) | Вхождение | Каждый путь к фрагменту, включая сам корень |
| [`INCOMING_EDGES(f)`, `OUTGOING_EDGES(f)`, `BOUNDARY_EDGES(f)`](query-fragments.md#граница-и-подграф) | Ребро | Каждое подходящее граничное ребро |
| [`MEMBER_UNION(a,b)`, `MEMBER_INTERSECTION(a,b)`, `MEMBER_DIFFERENCE(a,b)`, `MEMBER_SYMMETRIC_DIFFERENCE(a,b)`](query-fragments.md) | Участник | Каждый элемент результата операции над составами |
| [`COMMON_ANCESTORS(a,b)`](query-fragments.md) | Фрагмент | Каждого общего предка |

Здесь `f`, `a` и `b` в операциях над составом — **значения фрагментов**. Для GraphID сначала вызовите `FRAGMENT($id)`. Источник может быть выражением подходящего типа. Список значений разворачивает [UNWIND](query-pipeline.md#unwind). Форма `FROM [1,2] AS x` недопустима.

### NODE, EDGE и FRAGMENT

```text
FROM NODE AS n RETURN n._id, n.name ORDER BY n._id
```

**Ответ** — 3 строки.

| _id | name |
|---|---|
| node-1:1 | Москва |
| node-2:1 | Казань |
| node-3:1 | Нижний Новгород |

```text
FROM EDGE AS e
RETURN e._id, e._from, e._to, e.hours
ORDER BY e._id
```

**Ответ** — 3 строки.

| _id | _from | _to | hours |
|---|---|---|---:|
| edge-1:1 | node-1:1 | node-2:1 | NULL |
| edge-2:1 | node-1:1 | node-3:1 | 4 |
| edge-3:1 | node-3:1 | node-2:1 | 6 |

[Владелец](fragments.md#владелец-и-фрагмент) не входит в состав фрагмента автоматически. `SIZE(MEMBERS(f))` считает только прямые включения.

```text
FROM FRAGMENT AS f RETURN f._id, f._owner, SIZE(MEMBERS(f)) AS memberCount
```

**Ответ** — `_id = fragment-1:1`, `_owner = edge-1:1`, `memberCount = 5`.

### METAGRAPH

`TYPEOF(x)` возвращает вид сущности. При проекции целого объекта `x` сервер включает в каждый фрагмент ID прямых участников. У источника `FROM FRAGMENT` состав автоматически не загружается. Для большого графа учитывайте [ограничение на размер ответа](query-profile.md#лимиты).

```text
FROM METAGRAPH AS x
RETURN x._id, TYPEOF(x) AS kind, x._properties.name AS label
ORDER BY x._id
```

**Ответ** — 7 строк.

| _id | kind | label |
|---|---|---|
| node-1:1 | NODE | Москва |
| node-2:1 | NODE | Казань |
| node-3:1 | NODE | Нижний Новгород |
| edge-1:1 | EDGE | Экспресс |
| edge-2:1 | EDGE | NULL |
| edge-3:1 | EDGE | NULL |
| fragment-1:1 | FRAGMENT | NULL |

```text
FROM METAGRAPH AS x RETURN x
```

**Ответ** — 3 узла, 3 ребра и 1 фрагмент с пятью участниками в столбце `x`.

## Поиск по GraphID

```ebnf
объект = ( NODE | EDGE | FRAGMENT | FRAGMENT_BY_ID ) "(" id ")"
```

Каноническая запись GraphID состоит из названия вида в нижнем регистре, дефиса, номера объекта, двоеточия и номера машины. У номеров нет знака и ведущих нулей. Диапазон номера объекта — 1…4 294 967 294, машины — 1…254. Вид входит в идентичность. `node-1:1` и `edge-1:1` обозначают разные объекты. Номера могут иметь пропуски.

Вместо `id` используют строковый литерал GraphID, [параметр graphId](query-parameters.md#graphid-и-graphids) или выражение типа GraphID. Для строкового свойства примените `graph_id(n.ref)`. Функции `FRAGMENT` и `FRAGMENT_BY_ID` равнозначны.

Системные ссылки содержат GraphID. Для чтения свойства по ссылке сначала получите объект нужного вида. Допустимо `NODE(e._from).name`, а `e._from.name` вызовет ошибку.

```text
FROM EDGE('edge-1:1') AS e
RETURN NODE(e._from).name AS origin, NODE(e._to).name AS destination,
       FRAGMENT(e._fragment)._id AS details
```

**Ответ** — `origin = Москва`, `destination = Казань`, `details = fragment-1:1`.

### Пустой источник и NULL

Если объект не найден, поиск в `FROM` даёт ноль строк, а в выражении — `NULL` в текущей строке. Неверный формат ID (`node-01:1`) или литерал чужого вида (`NODE('edge-1:1')`) вызывают ошибку проверки запроса.

```text
FROM NODE('node-999:1') AS n RETURN n._id
```

**Ответ** — 0 строк, столбец `_id`.

```text
FROM NODE('node-1:1') AS n
RETURN n._id, NODE('node-999:1') AS missing
```

**Ответ** — `_id = node-1:1`, `missing = NULL`.

### Владелец неизвестного вида

Владельцем фрагмента бывает узел **или** ребро. При динамическом вызове `NODE(f._owner)` для ID ребра версия 0.12 может ответить кодом `DataLoss`. В этом случае сначала проверьте вид ссылки. Для вывода всех владельцев сразу без предположения о виде используйте смешанный источник и проверку принадлежности.

```text
FROM METAGRAPH AS x
WHERE x._id IN (FROM FRAGMENT AS f RETURN f._owner)
RETURN x._id, TYPEOF(x) AS kind, x._properties.name AS label
```

**Ответ** — `_id = edge-1:1`, `kind = EDGE`, `label = Экспресс`.

## ENTITIES

```ebnf
FROM ENTITIES($ids) AS x
```

Аргумент — параметр `graphIds` с идентификаторами узлов, рёбер или фрагментов. Атрибуты не разрешены. Обычный список `list` и строка с запятыми не подходят. Лимит `query.read_max_ids` относится к числу позиций на входе, включая повторы и промахи.

`ENTITIES` сохраняет порядок входных ID и повторы, пропускает ненайденные объекты. Пустой список даёт ноль строк. Для исключения повторов используйте [RETURN DISTINCT](query-results.md#distinct).

```json
{"ids":{"graphIds":{"ids":["node-1:1","node-999:1","edge-1:1","node-1:1"]}}}
```

```text
FROM ENTITIES($ids) AS x RETURN x._id, TYPEOF(x) AS kind
```

**Ответ** — `(node-1:1, NODE)`, `(edge-1:1, EDGE)`, `(node-1:1, NODE)`.

## Системные поля

| Поле | На каких привязках определено | Результат |
|---|---|---|
| `_id` | Узел, ребро, фрагмент, участник, смешанная сущность | GraphID объекта |
| `_from`, `_to` | Ребро, смешанная сущность | GraphID исходного и конечного узлов |
| `_fragment` | Узел, ребро, смешанная сущность | GraphID **собственного** фрагмента или `NULL` |
| `_owner` | Фрагмент, смешанная сущность | GraphID владельца |
| `_properties` | Узел, ребро, участник, смешанная сущность | Словарь пользовательских свойств |
| `fragment`, `depth` | Вхождение из `FRAGMENT_OCCURRENCES` | Сам объект фрагмента и глубина, начиная с 1 |

У смешанной привязки из `METAGRAPH` или `ENTITIES` системная ссылка, неприменимая к текущему виду, даёт `NULL`. Для доступа к пользовательскому свойству используйте `x._properties.name`. Прямое `x.name` допускается у узла, ребра и участника. Для участника `MEMBERS` нет статической гарантии, что это ребро. Если нужны его концы, привяжите его через `MATCH MEMBER EDGE e IN FRAGMENT f`.

Отсутствующее свойство даёт `NULL`. Для проверки наличия ключа служат [IS MISSING и HAS_PROPERTY](query-predicates.md#наличие-свойства).

```text
FROM MEMBERS(FRAGMENT('fragment-1:1')) AS m
RETURN m._id, TYPEOF(m) AS kind, m.name, m.hours
ORDER BY m._id
```

**Ответ** — 5 строк.

| _id | kind | name | hours |
|---|---|---|---:|
| node-1:1 | NODE | Москва | NULL |
| node-2:1 | NODE | Казань | NULL |
| node-3:1 | NODE | Нижний Новгород | NULL |
| edge-2:1 | EDGE | NULL | 4 |
| edge-3:1 | EDGE | NULL | 6 |

Каждый путь к фрагменту образует отдельное [вхождение](fragments.md#потомки-и-вхождения).

```text
FROM FRAGMENT_OCCURRENCES(FRAGMENT_BY_ID('fragment-1:1')) AS v
RETURN v.fragment._id AS id, v.depth
```

**Ответ** — `id = fragment-1:1`, `depth = 1`.

### Имена свойств

Имена чувствительны к регистру. `n.id` — обычный атрибут. Имя `_id` всегда обозначает идентификатор, даже в `n.'_id'`. У других полей кавычки позволяют явно обратиться к свойству, например `n.'_fragment'` отличает пользовательское значение от системной ссылки `n._fragment`. У словаря после точки всегда выбирается ключ.

Ссылка `_fragment` показывает владение. Для поиска всех фрагментов, в которые входит объект, служит [CONTAINING](fragments.md#обратный-поиск).

```text
FROM NODE('node-1:1') AS n
RETURN n.name AS cityName, n._properties.name AS viaMap,
       n.'название города' AS custom, n._fragment AS owned
```

**Ответ** — `cityName = Москва`, `viaMap = Москва`, `custom = NULL`, `owned = NULL`.

## Фильтры и результат

[WHERE](query-predicates.md#where) видит только имена, связанные к моменту проверки. Условие по ребру можно задавать после `MATCH`, который ввёл его имя. Для [OPTIONAL MATCH](query-pipeline.md#match-и-optional-match) положение фильтра влияет на сохранение исходной строки.

```text
FROM NODE AS a WHERE a.name = 'Москва'
MATCH (a)-[e]->(b)
WHERE e.hours IS NOT NULL
RETURN b.name AS destination, e.hours AS hours
```

**Ответ** — `destination = Нижний Новгород`, `hours = 4`.

## Сортировка и страницы

Для устойчивой выдачи задавайте порядок с уникальным последним ключом. [RETURN, DISTINCT, ORDER BY, LIMIT и OFFSET](query-results.md) описывают выбор столбцов, сортировку по нескольким полям и переход по курсору.

## Агрегаты

Для одной строки на группу переходите к [GROUP BY и HAVING](query-aggregation.md). Для подсчёта совпадений отдельно в каждой исходной строке используйте [COUNT с шаблоном](paths.md#подсчёт-совпадений).
