# Фрагменты, участники и иерархия

[Справочник MDB Query](query.md) · [Модель](model.md) · [Создание и изменение состава](write.md) · [Подграфы и границы](query-fragments.md) · [Множества](query-sets.md) · [Поиск по шаблону](query-fragment-patterns.md) · [English](fragments.en.md)

Владелец фрагмента — один узел или одно ребро. Прямой состав — множество узлов и рёбер, явно включённых во фрагмент. **Вложенность** возникает, когда прямой участник владеет другим фрагментом. Соседство по рёбрам графа на вложенность не влияет.

Для обычного обхода начните с владельца или участника. [Найти и перенести узел внутри ребра](nesting.md).

| Что требуется | Конструкция | Одна строка соответствует |
|---|---|---|
| Получить фрагмент | [`FROM FRAGMENT`, `FRAGMENT(id)`, `FRAGMENT_BY_ID(id)`](#владелец-и-фрагмент) | Одному фрагменту |
| Перечислить участников | [`MEMBERS`, `MATCH MEMBER`](#прямой-состав) | Одному прямому включению |
| Проверить наличие или посчитать | [`EXISTS`, `COUNT { MATCH … }`, `SIZE`](#проверка-и-подсчёт) | Исходному объекту с результатом проверки или числом |
| Найти связи в составе | [`IN FRAGMENT`](#поиск-внутри-фрагмента) | Одному совпадению графового шаблона |
| Получить каждый дочерний фрагмент один раз | [`NESTED IN`](#потомки-и-вхождения) | Уникальному потомку |
| Учесть разные пути к одному фрагменту | [`OCCURRENCE`, `FRAGMENT_OCCURRENCES`](#потомки-и-вхождения) | Одному пути от корня, включая сам корень |
| Найти контейнеры участника | [`CONTAINING`](#обратный-поиск) | Уникальному содержащему фрагменту |

## Стрелки вложенности

В MDB Query 0.13 переход `>>` ведёт от владельца к прямому участнику, а `<<` — от участника к каждому владельцу. С обеих сторон можно указать узел `(n)` или ребро `[e]`. Для примера один раз выполните [запись вложенных объектов](write.md#запись-вложенных-объектов) на пустой базе.

```text
FROM EDGE AS payment WHERE payment.name = 'Pay'
MATCH [payment] >> [step] >> (event)
MATCH (a)-[step]->(b)
RETURN a.name AS source, b.name AS target, event.name AS detail
```

Результат — `Checkout`, `Bank`, `Sign`. Концы ребра описывают связь. Внутри `step` находится только `event`. Повтор имени проверяет членство, например `MATCH [payment] >> (b)`.

```text
FROM NODE AS x WHERE x.name = 'Sign'
MATCH (x) <<{1,3} [owner] WITH DEPTH AS d
RETURN owner.name AS operation, d AS depth ORDER BY depth
```

Получим `Step` на глубине 1 и `Pay` на глубине 2. Внутри диапазона обход проходит и через узлы, и через рёбра. Скобки и фильтры цели применяются к результату. Для каждой входной строки каждый ID выдаётся один раз на минимальной глубине **в пределах диапазона**. Запись `{2}` требует ровно два перехода, даже если есть более короткий маршрут. Ноль обозначает стартовый объект. Цикл может вернуть к нему. Сумма обычных шагов и верхних границ в ветви ограничена `query.match_max_depth`.

Укажите `WITH DEPTH` после последнего шага вложенности одной ветви. Глубина измеряет только этот шаг. При отсутствии совпадений `OPTIONAL MATCH` подставляет `NULL`. В `EXISTS`, `COUNT { MATCH … }` и выборке записи допустимы диапазоны без привязки глубины. В области `IN FRAGMENT` доступны только обычные переходы по графу. Каждый переход требует видимости объектов и права `EXPAND` на владельце.

## Данные для примеров

На пустой базе с `machine_id: 1` выполните **только первый блок WRITE** из [маршрута Москва → Казань](model.md#маршрут-в-одной-транзакции), затем следующий запрос. Этот набор используется во всех четырёх главах о фрагментах. Не повторяйте подготовку перед каждой главой. На существующей базе подставляйте фактические GraphID.

Далее **N1** означает `node-1:1`, **E2** — `edge-2:1`, **F3** — `fragment-3:1`. В запросах нужны полные идентификаторы. Имена из `WRITE` действуют только внутри блока.

```text
WRITE {
  LET a = NODE('node-1:1');
  LET b = NODE('node-2:1');
  LET c = NODE('node-3:1');
  CREATE NODE AS d SET name = 'Вокзал';
  CREATE NODE AS z SET name = 'Депо';
  CREATE EDGE FROM d TO c AS access SET name = 'Подъезд';
  CREATE EDGE FROM b TO z AS exitLink SET name = 'Выезд';
  CREATE FRAGMENT FOR a AS west;
  CREATE FRAGMENT FOR b AS east;
  CREATE FRAGMENT FOR d AS shared;
  CREATE FRAGMENT FOR z AS vacant;
  ADD c TO west; ADD d TO west; ADD EDGE('edge-2:1') TO west;
  ADD c TO east; ADD d TO east; ADD EDGE('edge-3:1') TO east;
  ADD access TO shared;
  RETURN d, z, access, exitLink, west, east, shared, vacant
}
```

**Ответ** — `d = N4, z = N5, access = E4, exitLink = E5, west = F2, east = F3, shared = F4, vacant = F5`.

| Ребро | Направление | Свойство |
|---|---|---|
| E1 | N1 Москва → N2 Казань | `name = 'Экспресс'` |
| E2 | N1 Москва → N3 Нижний Новгород | `hours = 4` |
| E3 | N3 Нижний Новгород → N2 Казань | `hours = 6` |
| E4 | N4 Вокзал → N3 Нижний Новгород | `name = 'Подъезд'` |
| E5 | N2 Казань → N5 Депо | `name = 'Выезд'` |

| Фрагмент | Владелец | Прямые участники | Дочерние фрагменты |
|---|---|---|---|
| F1 | E1 | N1, N2, N3, E2, E3 | F2 через N1, F3 через N2 |
| F2 | N1 | N3, N4, E2 | F4 через N4 |
| F3 | N2 | N3, N4, E3 | F4 через N4 |
| F4 | N4 | E4 | Нет |
| F5 | N5 | Пусто | Нет |

Для получения объектов вместе с внешними концами рёбер используйте [подграф](query-fragments.md#граница-и-подграф).

## Владелец и фрагмент

```ebnf
FROM FRAGMENT AS f
FROM FRAGMENT(id) AS f
FROM FRAGMENT_BY_ID(id) AS f
```

Первая форма читает все фрагменты, включая пустые. Остальные две равнозначны и дают до одной строки. Аргумент — GraphID фрагмента в виде канонического строкового литерала, параметра или выражения. Системное поле `f._id` содержит GraphID фрагмента, `f._owner` — GraphID его владельца. Пользовательских свойств у фрагмента нет.

Поле `_fragment` узла или ребра содержит GraphID собственного фрагмента или NULL. Участие в чужой структуре это поле не меняет. Доступ к свойствам владельца требует конструктора его вида, например `EDGE(f._owner).name`.

Поиск отсутствующего фрагмента в выражении даёт NULL, в позиции источника — ноль строк. В обоих случаях размер потока участников равен нулю.

```text
FROM FRAGMENT AS f
RETURN f._id, f._owner, SIZE(MEMBERS(f)) AS directSize
ORDER BY f._id
```

**Ответ** — `(F1, E1, 5)`, `(F2, N1, 3)`, `(F3, N2, 3)`, `(F4, N4, 1)`, `(F5, N5, 0)`.

```text
FROM EDGE AS r WHERE r.name = 'Экспресс'
RETURN r._fragment AS fragmentId, FRAGMENT(r._fragment)._owner AS ownerId
```

**Ответ** — `fragmentId = F1, ownerId = E1`.

```text
FROM FRAGMENT_BY_ID('fragment-5:1') AS f
RETURN f._id, SIZE(MEMBERS(f)) AS emptySize,
       SIZE(MEMBERS(FRAGMENT('fragment-99:1'))) AS absentSize
```

**Ответ** — `_id = F5, emptySize = 0, absentSize = 0`.

## Прямой состав

```ebnf
FROM MEMBERS(фрагмент) AS m
MATCH MEMBER [ NODE | EDGE ] m IN FRAGMENT фрагмент [ WHERE условие ]
```

`фрагмент` — выражение типа фрагмент, например `f` или `FRAGMENT(r._fragment)`. Передавать один GraphID после `IN FRAGMENT` в этом шаблоне нельзя. `FROM MEMBERS` начинает запрос с участников. `MATCH MEMBER` добавляет участника к каждой строке предыдущего этапа, так что одновременно доступны и фрагмент, и участник.

В одном составе каждый GraphID встречается один раз. В разных составах один объект может повторяться. В смешанной привязке доступны `_id`, `_properties` и пользовательские свойства. Фильтр по `TYPEOF(m)` не меняет статический тип привязки.

В следующем примере передайте [параметр](query.md#значения-из-приложения) `root` через Workspace. После запроса очистите параметры.

```json
{"root":{"graphId":"fragment-1:1"}}
```

```text
FROM FRAGMENT($root) AS f
MATCH MEMBER m IN FRAGMENT f
RETURN f._owner AS ownerId, m._id AS memberId, m.name, m.hours
ORDER BY m._id
```

**Ответ** — `(E1, N1, Москва, NULL)`, `(E1, N2, Казань, NULL)`, `(E1, N3, Нижний Новгород, NULL)`, `(E1, E2, NULL, 4)`, `(E1, E3, NULL, 6)`.

```text
FROM MEMBERS(FRAGMENT('fragment-1:1')) AS m
RETURN m._id, TYPEOF(m) AS kind
ORDER BY m._id
```

**Ответ** — `(N1, NODE)`, `(N2, NODE)`, `(N3, NODE)`, `(E2, EDGE)`, `(E3, EDGE)`.

`MATCH MEMBER EDGE` открывает системные поля ребра. `MATCH MEMBER NODE` позволяет [начать новый обход от узла](query-fragments.md#от-участников-к-связям). Обычный `MATCH` убирает строку без совпадений, а `OPTIONAL MATCH` сохраняет её с NULL в новых столбцах.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH MEMBER EDGE e IN FRAGMENT f
RETURN e._id, e._from, e._to, e.hours
ORDER BY e._id
```

**Ответ** — `(E2, N1, N3, 4)`, `(E3, N3, N2, 6)`.

```text
FROM FRAGMENT('fragment-5:1') AS f
OPTIONAL MATCH MEMBER NODE n IN FRAGMENT f
RETURN f._id AS fragmentId, n._id AS memberId
```

**Ответ** — `fragmentId = F5, memberId = NULL`.

## Проверка и подсчёт

```ebnf
SIZE(MEMBERS(фрагмент))
SIZE(FRAGMENT_OCCURRENCES(фрагмент))
COUNT "{" MATCH шаблон [ WHERE условие ] "}"
EXISTS "{" MATCH шаблон [ WHERE условие ] "}"
```

`SIZE` возвращает целое число элементов потока. Для длины обычного списка служит [`LENGTH`](query-lambdas.md). `COUNT { … }` вычисляет число совпадений отдельно для текущей внешней строки, включая ноль. `COUNT(*)` [агрегирует](query-aggregation.md) уже полученные строки. Проверка `EXISTS` останавливается на первом подходящем совпадении.

Внутренние имена локальны. В фигурных скобках допустимы также шаблоны вложенности, вхождений и обратного поиска. Глубина вхождения доступна как `v.depth`. Суффикс `WITH DEPTH AS` предназначен для внешнего шаблона.

```text
FROM FRAGMENT AS f
WHERE EXISTS { MATCH MEMBER EDGE e IN FRAGMENT f WHERE e.hours >= 4 }
RETURN f._id, SIZE(MEMBERS(f)) AS total,
       COUNT { MATCH MEMBER NODE n IN FRAGMENT f } AS cities,
       COUNT { MATCH MEMBER EDGE e IN FRAGMENT f WHERE e.hours >= 4 } AS legs
ORDER BY f._id
```

**Ответ** — `(F1, 5, 3, 2)`, `(F2, 3, 2, 1)`, `(F3, 3, 2, 1)`.

## Поиск внутри фрагмента

```ebnf
IN FRAGMENT "(" id ")" [ TRANSITIVELY [ MAX DEPTH k ] ] "{" MATCH шаблон [ WHERE условие ] "}"
IN FRAGMENT фрагмент [ TRANSITIVELY [ MAX DEPTH k ] ] "{" MATCH шаблон [ WHERE условие ] "}"
```

Эта конструкция идёт после привязки начального узла через `FROM` и её необязательного `WHERE`. Вариант в круглых скобках принимает ID. Вариант без скобок принимает выражение типа фрагмент, например `IN FRAGMENT FRAGMENT_BY_ID($root)`. Пустая область и отсутствующий фрагмент дают ноль совпадений.

Стартовый узел, каждое ребро и каждый достигнутый узел должны входить в область. Это правило действует и во вложенном `EXISTS { MATCH … }` в условии области. Запрос возвращает все совпадения. Для проверки одного факта на фрагмент используйте [`CONTAINS PATTERN`](query-fragment-patterns.md).

```text
FROM NODE('node-1:1') AS a
IN FRAGMENT('fragment-1:1') {
  MATCH p = ACYCLIC (a)-->{1,2}(b)
  WHERE b.name = 'Казань'
}
RETURN p
```

**Ответ** — `p = N1 → E2 → N3 → E3 → N2`.

`TRANSITIVELY` объединяет состав корня с составами потомков. Ограничение уровней вложенности не задаёт число переходов по рёбрам. Для него в [шаблоне пути](query-paths.md) служат отдельные границы.

```text
FROM NODE('node-4:1') AS a
IN FRAGMENT('fragment-1:1') TRANSITIVELY MAX DEPTH 3 {
  MATCH (a)-[e]->(b)
}
RETURN e._id, b.name
```

**Ответ** — `_id = E4, name = Нижний Новгород`.

## Потомки и вхождения

```ebnf
MATCH FRAGMENT g NESTED IN фрагмент [ MAX DEPTH k ]
MATCH OCCURRENCE v IN HIERARCHY OF фрагмент [ MAX DEPTH k ] [ WITH DEPTH AS d ]
FROM FRAGMENT_OCCURRENCES(фрагмент) AS v
```

Уровень корня равен **1**. Переход на уровень ниже идёт через прямого участника, владеющего фрагментом. Участником может быть и ребро. Предел `k` включителен. Это целое десятичное число от 1 до `query.match_max_depth` (обычно 64) без ведущих нулей. Без `MAX DEPTH` обход не обрезается на уровне 64, но ограничен ресурсами запроса.

`NESTED IN` пропускает корень и возвращает каждого потомка один раз. Если к потомку ведут пути разной длины, достаточно одного пути в пределах ограничения.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH FRAGMENT g NESTED IN f MAX DEPTH 3
RETURN g._id
ORDER BY g._id
```

**Ответ** — `(F2)`, `(F3)`, `(F4)`.

`OCCURRENCE` создаёт строку на каждый путь, включая сам корень. Повтор фрагмента на текущем пути обрывает ветвь. Независимые пути к нему сохраняются. У вхождения доступны `v.fragment` (фрагмент) и `v.depth` (целое). Имя из `WITH DEPTH AS d` даёт ту же глубину.

```text
FROM FRAGMENT('fragment-1:1') AS f
MATCH OCCURRENCE v IN HIERARCHY OF f MAX DEPTH 3 WITH DEPTH AS d
RETURN v.fragment._id AS fragmentId, d, FRAGMENT_CHAIN(v) AS chain
ORDER BY d, fragmentId
```

**Ответ** — `(F1, 1, [F1])`, `(F2, 2, [F1,F2])`, `(F3, 2, [F1,F3])`, `(F4, 3, [F1,F2,F4])`, `(F4, 3, [F1,F3,F4])`.

`FRAGMENT_OCCURRENCES` возвращает поток вхождений без параметра глубины. Число путей может существенно превышать число фрагментов. Для остановки на заданном уровне используйте `MATCH OCCURRENCE … MAX DEPTH`. Условие `WHERE v.depth = 3` лишь отбирает строки обхода.

```text
FROM FRAGMENT_OCCURRENCES(FRAGMENT('fragment-1:1')) AS v
RETURN SUM(SIZE(MEMBERS(v.fragment))) AS memberships, MAX(v.depth) AS deepest
```

**Ответ** — `memberships = 13, deepest = 3`.

```text
FROM FRAGMENT('fragment-1:1') AS f
RETURN SIZE(FRAGMENT_OCCURRENCES(f)) AS visits,
       COUNT { MATCH FRAGMENT g NESTED IN f MAX DEPTH 2 } AS children,
       COUNT { MATCH OCCURRENCE v IN HIERARCHY OF f WHERE v.depth = 3 } AS leaves
```

**Ответ** — `visits = 5, children = 2, leaves = 2`.

## Обратный поиск

```ebnf
MATCH FRAGMENT f CONTAINING объект DIRECTLY [ WITH DEPTH AS d ]
MATCH FRAGMENT f CONTAINING объект TRANSITIVELY [ MAX DEPTH k ] [ WITH DEPTH AS d ]
```

`объект` — уже связанный узел или ребро, в том числе из внешнего запроса. Для смешанных участников сначала используйте `MATCH MEMBER NODE` или `MATCH MEMBER EDGE`. При известном GraphID поставьте `NODE($id)` или `EDGE($id)` во `FROM`.

`DIRECTLY` возвращает только непосредственные включения на глубине 1. Владение не считается включением.

```text
FROM NODE('node-4:1') AS n
MATCH FRAGMENT f CONTAINING n DIRECTLY WITH DEPTH AS d
RETURN f._id, d
ORDER BY f._id
```

**Ответ** — `(F2, 1)`, `(F3, 1)`.

`TRANSITIVELY` поднимается от каждого контейнера к его владельцу и проверяет включения самого владельца. Каждый контейнер возвращается один раз с минимальной глубиной. При `MAX DEPTH 1` результат совпадает с `DIRECTLY`.

```text
FROM NODE('node-4:1') AS n
MATCH FRAGMENT f CONTAINING n TRANSITIVELY WITH DEPTH AS d
RETURN f._id AS fragmentId, d
ORDER BY d, fragmentId
```

**Ответ** — `(F2, 1)`, `(F3, 1)`, `(F1, 2)`.

```text
FROM EDGE('edge-4:1') AS e
MATCH FRAGMENT f CONTAINING e TRANSITIVELY MAX DEPTH 2 WITH DEPTH AS d
RETURN f._id, d
ORDER BY d, f._id
```

**Ответ** — `(F4, 1)`, `(F2, 2)`, `(F3, 2)`.

Для поиска общих предков двух фрагментов используйте [`COMMON_ANCESTORS`](query-fragments.md#глубина-и-цепочки).

[Модель данных](model.md) · [Подграфы и операции над составом](query-fragments.md) · [Пределы запросов](configuration.md)
