# Функции фрагментов, границы и подграфы

[Справочник MDB Query](query.md) · [Прямой состав и иерархия](fragments.md) · [Условия над множествами](query-sets.md) · [Поиск по шаблону](query-fragment-patterns.md) · [English](query-fragments.en.md)

Выполните [подготовку маршрута и пяти фрагментов](fragments.md#данные-для-примеров) один раз. В ответах ниже F2 означает `fragment-2:1`, N3 — `node-3:1`, E4 — `edge-4:1`.

**Как читать сигнатуры.** Аргументы `f`, `a`, `b` — объекты фрагментов из привязки или выражения `FRAGMENT(id)`. Вызов с голой строкой ID вместо фрагмента не скомпилируется. Источники используются после `FROM` и возвращают поток строк. Скалярные функции и функции списков применяются к текущей строке, например в `RETURN`. Функции этой главы доступны при чтении.

| Результат | Функции |
|---|---|
| Вид объекта | [`TYPEOF`](#от-участников-к-связям) |
| Цепочка GraphID, проверка цикла или общие предки | [`FRAGMENT_CHAIN`, `HAS_FRAGMENT_CYCLE`, `FRAGMENT_CYCLE`, `COMMON_ANCESTORS`](#глубина-и-цепочки) |
| Поток участников двух фрагментов | [`MEMBER_UNION`, `MEMBER_INTERSECTION`, `MEMBER_DIFFERENCE`, `MEMBER_SYMMETRIC_DIFFERENCE`](#сравнение-прямых-составов) |
| Логическое значение для двух составов | [`IS_SUBSET`, `SAME_MEMBERS`, `OVERLAPS`](#проверка-отношений) |
| Поток пересекающих границу рёбер | [`BOUNDARY_EDGES`, `INCOMING_EDGES`, `OUTGOING_EDGES`](#граница-и-подграф) |
| Список объектов с концами включённых рёбер | [`SUBGRAPH`](#subgraph) |

Если аргумент-фрагмент отсутствует, источник возвращает **ноль строк**, а функция в выражении — **NULL**. Пустой, но существующий фрагмент обрабатывается по правилам каждой операции.

## От участников к связям

`TYPEOF(x) → string` определяет вид объекта. Принимает узел, ребро, участника, фрагмент, вхождение или сущность из смешанного потока. Для отсутствующего объекта возвращает NULL. Для [имён объявленных типов](query-types.md) служит отдельная функция `TYPES(x)`.

Для вхождения `TYPEOF(v)` даёт `OCCURRENCE`, а `TYPEOF(v.fragment)` — `FRAGMENT`.

```text
FROM FRAGMENT('fragment-4:1') AS f
MATCH MEMBER m IN FRAGMENT f
RETURN TYPEOF(f) AS ownerGraph, TYPEOF(m) AS kind, TYPES(m) AS labels
```

**Ответ** — `ownerGraph = FRAGMENT, kind = EDGE, labels = []`.

`MATCH MEMBER NODE` ограничивает выбор стартовых узлов. Следующий обычный `MATCH` ищет их связи во всём графе.

| Задача | Конструкция |
|---|---|
| Получить включённые рёбра | `MATCH MEMBER EDGE e IN FRAGMENT f` |
| Найти выходы наружу | `OUTGOING_EDGES(f)` |
| Требовать включения обоих концов и ребра | [`IN FRAGMENT`](fragments.md#поиск-внутри-фрагмента) |

```text
FROM FRAGMENT('fragment-2:1') AS f
MATCH MEMBER NODE n IN FRAGMENT f
MATCH (n)-[e]->(m)
RETURN n._id AS source, e._id AS link, m._id AS target
ORDER BY link
```

**Ответ** — `(N3, E3, N2)`, `(N4, E4, N3)`.

## Глубина и цепочки

`FRAGMENT_CHAIN(v) → list<GraphID>` принимает **вхождение** из `MATCH OCCURRENCE` или `FRAGMENT_OCCURRENCES`. Возвращает цепочку от корня до текущего фрагмента включительно. Длина равна `v.depth`. Одного GraphID текущего фрагмента недостаточно, чтобы восстановить цепочку.

У корневого вхождения цепочка содержит только корень. Для получения фрагментов без повторений см. [`NESTED IN`](fragments.md#потомки-и-вхождения).

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH OCCURRENCE v IN HIERARCHY OF f WITH DEPTH AS d
WHERE v.fragment._id = 'fragment-4:1'
RETURN d, FRAGMENT_CHAIN(v) AS chain
```

**Ответ** — `(3, [F1,F2,F4])`, `(3, [F1,F3,F4])`.

`FROM COMMON_ANCESTORS(a, b) AS g` выдаёт по строке на общий фрагмент-предок. Входные фрагменты исключаются, в том числе при совпадении аргументов. Обход идёт вверх через включения владельцев, без явной границы глубины. Несколько путей к одному предку дают одну строку.

```text
FROM COMMON_ANCESTORS(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS g
RETURN g._id
```

**Ответ** — `_id = F1`.

### Проверка циклов

`HAS_FRAGMENT_CYCLE(f) → bool` проверяет, достижим ли из фрагмента цикл вложенности. `FRAGMENT_CYCLE(f) → list<GraphID>` возвращает один найденный цикл. Первый элемент повторяется в конце. Если до начала цикла есть участок пути, он в результат не включается. Выбор кратчайшего цикла не гарантирован.

Два независимых пути к общему потомку не образуют цикла.

```text
FROM FRAGMENT('fragment-1:1') AS f
RETURN HAS_FRAGMENT_CYCLE(f) AS cyclic, FRAGMENT_CYCLE(f) AS cycle
```

**Ответ** — `cyclic = false, cycle = []`.

В отдельной базе с данными маршрута создайте цикл, затем удалите добавленное включение.

```text
WRITE { ADD NODE('node-1:1') TO FRAGMENT('fragment-4:1'); }
```

**Ответ** — `0 строк, N1 включён в F4`.

```text
FROM FRAGMENT('fragment-2:1') AS f
RETURN HAS_FRAGMENT_CYCLE(f) AS cyclic, FRAGMENT_CYCLE(f) AS cycle
```

**Ответ** — `cyclic = true, cycle = [F2,F4,F2]`.

```text
WRITE { REMOVE NODE('node-1:1') FROM FRAGMENT('fragment-4:1'); }
```

**Ответ** — `0 строк, N1 исключён из F4`.

## Сравнение прямых составов

Каждый источник принимает два фрагмента и возвращает по строке на уникального участника. Сравнение идёт по GraphID, без раскрытия иерархии. Для заданного порядка используйте `ORDER BY`.

| Источник | Условие включения |
|---|---|
| `MEMBER_UNION(a, b)` | Есть хотя бы в одном |
| `MEMBER_INTERSECTION(a, b)` | Есть в обоих |
| `MEMBER_DIFFERENCE(a, b)` | Есть в первом, отсутствует во втором |
| `MEMBER_SYMMETRIC_DIFFERENCE(a, b)` | Есть ровно в одном |

При одинаковых аргументах объединение и пересечение дают весь состав, а обе разности пусты. Пустой фрагмент при объединении сохраняет состав второго. Отсутствующий фрагмент в любом аргументе даёт ноль строк.

```text
FROM MEMBER_UNION(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m._id, TYPEOF(m) AS kind
ORDER BY m._id
```

**Ответ** — `(N3, NODE)`, `(N4, NODE)`, `(E2, EDGE)`, `(E3, EDGE)`.

```text
FROM MEMBER_INTERSECTION(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m.name ORDER BY m._id
```

**Ответ** — `(Нижний Новгород)`, `(Вокзал)`.

```text
FROM MEMBER_DIFFERENCE(FRAGMENT('fragment-3:1'), FRAGMENT('fragment-2:1')) AS m
RETURN m._id, m.hours
```

**Ответ** — `_id = E3, hours = 6`.

```text
FROM MEMBER_SYMMETRIC_DIFFERENCE(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS m
RETURN m._id, m.hours ORDER BY m._id
```

**Ответ** — `(E2, 4)`, `(E3, 6)`.

## Проверка отношений

| Функция → bool | Условие истинности | Эквивалент для определённых фрагментов |
|---|---|---|
| `IS_SUBSET(a, b)` | Все участники a входят в b, равенство допускается | `a SUBSET OF b` |
| `SAME_MEMBERS(a, b)` | Оба состава равны, владельцы могут отличаться | `a CONTAINS EXACTLY b` |
| `OVERLAPS(a, b)` | Есть хотя бы один общий GraphID | `a INTERSECTS b` |

Для двух пустых составов первые две функции истинны, третья ложна. Если требуется сравнение со списком, параметром или результатом подзапроса, используйте [предикаты множеств](query-sets.md).

```text
FROM FRAGMENT AS f
RETURN f._id,
       IS_SUBSET(f, FRAGMENT('fragment-2:1')) AS subsetFlag,
       SAME_MEMBERS(f, FRAGMENT('fragment-2:1')) AS equalFlag,
       OVERLAPS(f, FRAGMENT('fragment-2:1')) AS commonFlag
ORDER BY f._id
```

**Ответ** — `(F1, false, false, true)`, `(F2, true, true, true)`, `(F3, false, false, true)`, `(F4, false, false, false)`, `(F5, true, false, false)`.

## Граница и подграф

Граничное ребро соединяет один прямой узел фрагмента с одним внешним узлом. Само ребро может как входить в состав, так и находиться снаружи. Вложенные фрагменты не раскрываются. Петля не пересекает границу. Каждое подходящее параллельное ребро имеет свой GraphID и даёт отдельную строку.

| Источник → рёбра | Начало | Конец |
|---|---|---|
| `INCOMING_EDGES(f)` | Снаружи | Внутри |
| `OUTGOING_EDGES(f)` | Внутри | Снаружи |
| `BOUNDARY_EDGES(f)` | С любой стороны | С противоположной стороны |

Если прямой состав не содержит узлов, все три источника пусты.

```text
FROM BOUNDARY_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, e._from, e._to ORDER BY e._id
```

**Ответ** — `(E2, N1, N3)`, `(E3, N3, N2)`.

```text
FROM INCOMING_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, NODE(e._from).name AS origin
```

**Ответ** — `_id = E2, origin = Москва`.

```text
FROM OUTGOING_EDGES(FRAGMENT('fragment-2:1')) AS e
RETURN e._id, NODE(e._to).name AS destination
```

**Ответ** — `_id = E3, destination = Казань`.

## SUBGRAPH

`SUBGRAPH(f) → list<участник>` формирует список объектов. Включаются все прямые участники и недостающие концы каждого включённого ребра. Рёбра между участниками, не входящие в состав, не добавляются. Владелец и потомки не добавляются по факту владения. Изменений в базе нет.

Список упорядочен по упакованному GraphID, каждый объект встречается один раз. Для пустого фрагмента возвращается `[]`. Для отсутствующего — NULL. Раскрытие списка через `UNWIND` происходит после его формирования. Внешний `LIMIT` не снимает ограничение [размера ответа](configuration.md) на построение списка.

```text
FROM FRAGMENT('fragment-4:1') AS f
RETURN SIZE(MEMBERS(f)) AS directSize, SUBGRAPH(f) AS part
```

**Ответ** — `directSize = 1, part = [N3, N4, E4]`.

```text
FROM FRAGMENT('fragment-4:1') AS f
UNWIND SUBGRAPH(f) AS m
WHERE TYPEOF(m) = 'NODE'
RETURN m._id, m.name ORDER BY m._id
```

**Ответ** — `(N3, Нижний Новгород)`, `(N4, Вокзал)`.

[Сравнение множеств](query-sets.md) · [Поиск связей внутри состава](query-fragment-patterns.md) · [Источники и обходы](fragments.md)
