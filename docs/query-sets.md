# Множества и поиск по составу

[Справочник MDB Query](query.md) · [Прямые участники](fragments.md#прямой-состав) · [Подзапросы](query-subqueries.md) · [Кванторы](query-lambdas.md) · [Поиск по шаблону](query-fragment-patterns.md) · [English](query-sets.en.md)

[Операторы](#фрагменты-с-заданным-составом) · [Параметры](#один-участник-и-список-параметров) · [Подзапрос](#состав-из-подзапроса) · [Иерархия](#вложенные-фрагменты) · [NULL](#пустые-множества-и-null)

Предикат множества решает, оставить ли **текущую строку**. Число совпадающих элементов на число строк не влияет. Чтобы перечислить результат объединения, пересечения или разности двух фрагментов, используйте [источники `MEMBER_…`](query-fragments.md#сравнение-прямых-составов). Для операций над целыми результатами запросов служат [`UNION`, `INTERSECT`, `EXCEPT`](query-pipeline.md).

## Фрагменты с заданным составом

```ebnf
левое [ NOT ] CONTAINS ( ALL | ANY | NONE | EXACTLY ) правое
левое [ NOT ] SUBSET OF правое
левое [ NOT ] INTERSECTS правое
```

Левое и правое выражения могут быть списками, фрагментами или выражениями `MEMBERS(f)`. В сравнении множеств `f` и `MEMBERS(f)` обозначают один и тот же набор GraphID прямых участников. Учитываются и узлы, и рёбра. Передача фрагмента справа не добавляет владельца, дочерние фрагменты или внешние концы рёбер.

Во всех примерах используются [пять фрагментов маршрута](fragments.md#данные-для-примеров). Повторяющиеся элементы и порядок на верхнем уровне множества не влияют на результат. Для ненулевых значений важен тип. Например, `[1] INTERSECTS ['1']` ложно. Вложенный список — один элемент, у которого учитывается внутренний порядок.

| Предикат | Когда истинен для определённых элементов |
|---|---|
| `A CONTAINS ALL B` | Каждый элемент B есть в A |
| `A CONTAINS ANY B` | Есть хотя бы один общий элемент |
| `A CONTAINS NONE B` | Нет общих элементов |
| `A CONTAINS EXACTLY B` | Все элементы B есть в A и наоборот |
| `A SUBSET OF B` | Каждый элемент A есть в B |
| `A INTERSECTS B` | То же, что `CONTAINS ANY` |

### CONTAINS ALL

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL ['node-3:1', 'node-4:1', 'node-3:1']
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

### CONTAINS ANY и INTERSECTS

Пересечение симметрично. Поменять левую и правую части можно без изменения результата.

```text
FROM FRAGMENT AS f
WHERE MEMBERS(f) CONTAINS ANY ['node-3:1', 'node-4:1']
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-1:1)`, `(fragment-2:1)`, `(fragment-3:1)`.

```text
FROM FRAGMENT AS f
WHERE ['node-3:1', 'node-4:1'] INTERSECTS f
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-1:1)`, `(fragment-2:1)`, `(fragment-3:1)`.

### CONTAINS NONE

Недостающие концы включённых рёбер видны в [`SUBGRAPH(f)`](query-fragments.md#subgraph), но не учитываются в составе.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS NONE ['node-3:1', 'node-4:1']
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-4:1)`, `(fragment-5:1)`.

### CONTAINS EXACTLY

Для точного сравнения только по узлам сначала соберите их через [`COLLECT { … }`](#состав-из-подзапроса).

```text
FROM FRAGMENT AS f
WHERE f CONTAINS EXACTLY ['edge-2:1', 'node-4:1', 'node-3:1']
RETURN f._id
```

**Ответ** — `_id = fragment-2:1`.

### SUBSET OF и отрицание

Равенство допускается. Пустое множество является подмножеством любого определённого множества.

```text
FROM FRAGMENT AS f
WHERE f SUBSET OF FRAGMENT('fragment-2:1')
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-5:1)`.

Отрицание применяется ко всей проверке. Для определённых элементов `A NOT CONTAINS ALL B` означает, что как минимум одного элемента не хватает. Для отсутствия любых совпадений используйте `CONTAINS NONE`.

```text
FROM FRAGMENT AS f
WHERE f NOT SUBSET OF FRAGMENT('fragment-2:1')
  AND f NOT INTERSECTS ['edge-4:1']
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-1:1)`, `(fragment-3:1)`.

## Один участник и список параметров

`id [NOT] IN MEMBERS(f)` проверяет одно прямое включение. Слева нужен GraphID, например `n._id`, справа — поток участников. При отсутствии фрагмента результат неизвестен. Для существующего пустого фрагмента `IN` ложно даже при NULL слева.

Строковый литерал слева и строки **литерального списка** при сравнении с составом разбираются как GraphID при компиляции. Строка `'Москва'` в таком списке приведёт к ошибке.

```text
FROM FRAGMENT AS f
WHERE 'node-4:1' IN MEMBERS(f)
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

У параметров сохраняется их тип. Подойдут `graphIds` или `list` с элементами `graphId`. Поле `stringValue` даёт строку, которая не совпадёт с GraphID в сравнении множеств. Для следующих двух запросов укажите в Workspace одну карту, затем очистите параметры.

```json
{"ids":{"graphIds":{"ids":["node-3:1","node-4:1"]}}}
```

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL $ids
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

Квантор `ALL` позволяет добавить собственное условие для каждого элемента.

```text
FROM FRAGMENT AS f
WHERE ALL(id IN $ids WHERE id IN MEMBERS(f))
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

## Состав из подзапроса

Подзапрос должен вернуть один столбец. При сравнении с фрагментом объекты узлов и рёбер из списка сравниваются по их GraphID. При пустом результате подзапроса `CONTAINS ALL` пройдёт для каждого фрагмента. Требование непустого результата задавайте отдельно через `EXISTS`.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL COLLECT {
  FROM NODE AS n WHERE n.name IN ('Нижний Новгород', 'Вокзал')
  RETURN n._id
}
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

Вложенный запрос видит текущий `f`. При сравнении двух списков укажите преобразование `graph_id` явно, чтобы строки сравнивались как GraphID.

```text
FROM FRAGMENT AS f
WHERE COLLECT {
  FROM NODE AS n WHERE n._id IN MEMBERS(f)
  RETURN n._id
} CONTAINS EXACTLY [graph_id('node-3:1'), graph_id('node-4:1')]
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`.

## Вложенные фрагменты

```ebnf
фрагмент [ NOT ] TRANSITIVELY [ MAX DEPTH k ] CONTAINS ( ALL | ANY | NONE | EXACTLY ) правое
```

Только **левый фрагмент** расширяется до объединения прямых составов корня и потомков. Справа по-прежнему проверяется обычное множество. Модификатор нельзя поставить после `MEMBERS(f)`, перед `SUBSET OF` или перед `INTERSECTS`. Если нужен транзитивный поиск любого совпадения, используйте `CONTAINS ANY`.

Уровень корня равен 1. Число `k` должно быть положительным целым литералом в пределах `query.match_max_depth`. При циклах очередной фрагмент раскрывается только при первом посещении на минимальной глубине. Повторные участники не изменяют результат.

```text
FROM FRAGMENT AS f
WHERE f TRANSITIVELY MAX DEPTH 2 CONTAINS ANY ['edge-4:1']
RETURN f._id ORDER BY f._id
```

**Ответ** — `(fragment-2:1)`, `(fragment-3:1)`, `(fragment-4:1)`.

## Пустые множества и NULL

Для двух определённых множеств без NULL действуют следующие правила.

| A | B | ALL | ANY и INTERSECTS | NONE | EXACTLY | SUBSET OF |
|---|---|---|---|---|---|---|
| Пусто | Пусто | Да | Нет | Да | Да | Да |
| Непусто | Пусто | Да | Нет | Да | Нет | Нет |
| Пусто | Непусто | Нет | Нет | Да | Нет | Да |

**NULL вместо множества** даёт неизвестный результат, в том числе если `FRAGMENT(id)` не нашёл объект. Отрицание сохраняет неизвестность. `WHERE` пропускает только истинные строки.

**NULL среди элементов** оставляет результат неизвестным, когда известной части недостаточно для решения. Для `ANY` и `INTERSECTS` достаточно одной совпавшей пары. Для `ALL` достаточно одного гарантированно отсутствующего элемента, чтобы ответить отрицательно. Для `EXACTLY` проверяются оба направления включения.

**Стоимость.** Сервер сначала собирает уникальные ключи правой части в пределах `query.sort_max_bytes`, затем проверяет левую. Если ответ известен, просмотр левой части может завершиться досрочно. Для одиночного GraphID в чтении используйте `IN MEMBERS(f)`, чтобы проверить конкретную пару фрагмент–участник. Чтение состава, обход и проверка элементов расходуют общий [бюджет работы](configuration.md).

```text
FROM NODE('node-1:1') AS n
RETURN CASE WHEN [1] CONTAINS ANY [1,NULL] THEN 'да' ELSE 'нет' END AS anyHit,
       CASE WHEN [1] CONTAINS ALL [2,NULL] THEN 'да' ELSE 'нет' END AS allHit,
       CASE WHEN [1] CONTAINS NONE [2,NULL] THEN 'да'
            WHEN [1] NOT CONTAINS NONE [2,NULL] THEN 'нет'
            ELSE 'неизвестно' END AS noHits
```

**Ответ** — `anyHit = да, allHit = нет, noHits = неизвестно`.

[Операторы сравнения](query-predicates.md) · [Списки и кванторы](query-lambdas.md) · [Графовые шаблоны](query-fragment-patterns.md)
