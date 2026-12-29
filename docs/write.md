# WRITE — запись, изменение и удаление

[Справочник MDB Query](query.md) · [MATCH, MERGE, MOVE, COPY и REWIRE](query-writes.md) · [Грамматика](metagraph-query.ebnf) · [English](write.en.md)

`WRITE` выполняет изменения в одной транзакции. Команды видят результаты предыдущих команд блока. Если нужна одна операция сразу над многими объектами, выбирайте форму по источнику данных.

| Источник целей | Форма | Сколько строк даёт `RETURN` |
|---|---|---|
| Известный GraphID или создаваемый объект | [WRITE](#блок-write) | Одну на весь блок |
| Строки, переданные приложением | [WRITE FOR](#пакетная-запись) | По одной на входную строку |
| Условие или графовый шаблон внутри базы | [WRITE с MATCH](query-writes.md#как-обновить-каждую-цель-один-раз) | По одной на уникальную цель, возможно ноль |
| Один ключ свойства | [MERGE](query-writes.md#создание-по-ключу) внутри `WRITE` | Как у содержащего блока. Два совпадения вызывают ошибку |

**Команды** · [LET и ссылки](#обращение-к-существующим-объектам) · [CREATE NODE и EDGE](#создание-узлов-и-рёбер) · [SET и UPDATE](#несколько-свойств-в-одной-команде) · [REMOVE свойства](#удаление-свойства) · [CREATE FRAGMENT](#владение-и-включения) · [ADD и REMOVE участника](#изменение-состава) · [Типы](#назначение-типа) · [DELETE и CASCADE](#удаление) · [RETURN](#результат-записи) · [Лимиты](#лимиты-и-откат)

**Данные примеров.** В новой базе с `machine_id = 1` выполните [блок создания маршрута](model.md#маршрут-в-одной-транзакции) один раз. Затем запускайте примеры этой главы по порядку, каждый отдельным запросом. Карту JSON перед запросом вставляйте в [параметры Workspace](query-parameters.md), затем очищайте. В ответах объекты показаны сокращённо, по GraphID. В вашей базе номера могут отличаться.

## Запись вложенных объектов

Выполните этот независимый пример на отдельной пустой базе с MDB Query 0.13. Запросы для чтения приведены в разделе [Стрелки вложенности](fragments.md#стрелки-вложенности).

```text
WRITE {
  CREATE NODE AS shop SET name='Shop';
  CREATE NODE IN shop AS checkout SET name='Checkout';
  CREATE NODE IN shop AS bank SET name='Bank';
  CREATE EDGE FROM checkout TO bank IN shop AS payment SET name='Pay';
  ADD [payment] >> (bank);
  CREATE EDGE FROM checkout TO bank IN payment AS step SET name='Step';
  CREATE NODE IN step AS event SET name='Sign';
  RETURN payment._id AS paymentId, step._id AS stepId
}
```

После `IN` укажите имя владельца, `NODE(id)` или `EDGE(id)`. Первое включение создаёт его фрагмент в той же транзакции. Для создания требуется `ALTER STRUCTURE`. Для включения нужны `EXPAND` и `INCLUDE` на владельце и `REFERENCES` на участнике.

Внутри блока указывайте одну прямую пару связанных имён. Команда `ADD IF NOT EXISTS (bank) << [payment]` пропускает дубликат. Команда `REMOVE IF EXISTS [payment] >> (bank)` пропускает отсутствующее включение и сохраняет сам объект. Строгие формы в этих случаях возвращают ошибку. Для `MOVE [step] << [payment] TO (shop)` исходное включение должно существовать, а целевое должно отсутствовать. Для исключения нужны `EXPAND` и `EXCLUDE` на владельце и видимость участника. Ошибка откатывает блок целиком. Финальный `MATCH [payment] >>{1,2} (x) UPDATE x SET checked=TRUE` начинает обход со связанного ребра и обновляет каждый найденный узел один раз.

## Блок WRITE

```ebnf
WriteQuery = "WRITE" [ "FOR" Identifier "IN" parameter ]
             "{" { LetCommand ";" }
             ( Mutation ";" { WriteCommand ";" } [ MatchMutation ";" ]
             | MatchMutation ";" )
             [ "RETURN" WriteProjection { "," WriteProjection } [ ";" ] ] "}" [ ";" ] .
WriteCommand = LetCommand | Mutation .
Mutation = CreateCommand | UpdateCommand | AddCommand | RemoveCommand
         | DeleteCommand | MergeCommand | MoveCommand | CopyCommand | RewireCommand .
CreateCommand = CreateNode | CreateEdge | CreateFragment .
AddCommand = AddMember | AddType .
RemoveCommand = RemoveMember | RemoveType | RemoveAttribute .
MergeCommand = MergeNode | MergeEdge .
```

- После каждой команды изменения или `LET`, включая последнюю перед `}` или `RETURN`, обязательна `;`. После самой проекции `RETURN` и после всего блока она необязательна.
- Требуется хотя бы одна команда изменения. Один `LET` с `RETURN` не образует допустимую запись. Для чтения служит [FROM](read.md).
- `LET` допустим и после создания объекта. Команда `MATCH` с изменением может быть только одна и завершает список команд. Вложенная выборка `WITH MEMBERS { MATCH … }` под это ограничение не попадает.
- Вложить другой `WRITE` или объявление каталога нельзя. Отправляйте `CREATE TYPE`, `CREATE CONSTRAINT`, `CREATE VIEW`, `CREATE FUNCTION` отдельными вызовами.

```text
WRITE {
  CREATE NODE AS n SET code = 'S1', seats = 20;
  UPDATE n SET seats = int(n.seats) - 2;
  RETURN n._id AS stationId, n.seats AS free
}
```

**Ответ** — `stationId = node-4:1, free = 18`.

## Обращение к существующим объектам

```ebnf
LetCommand = "LET" Identifier "=" WriteLookup .
WriteLookup = ( "NODE" | "EDGE" | "FRAGMENT" | "FRAGMENT_BY_ID" ) "(" WriteID ")" .
WriteID = parameter | string | RowField | "GRAPH_ID" "(" FilterValue ")" .
RowField = Identifier "." word .
```

`LET` проверяет существование объекта и связывает его с именем до конца текущей итерации. Неизвестный объект даёт `NotFound`. Слева требуется новое имя. Справа требуется поиск по ID, присвоить существующий псевдоним или произвольное выражение нельзя.

| Позиция в синтаксисе | Допустимая ссылка |
|---|---|
| `NodeReference`, концы ребра | Имя связанного узла или `NODE(id)` |
| `EdgeReference`, перемещаемое ребро | Имя связанного ребра или `EDGE(id)` |
| `MetaReference`, владелец, участник или цель присваивания | Любая из двух предыдущих форм |
| `FragmentReference`, фрагмент | Имя фрагмента, `FRAGMENT(id)` или `FRAGMENT_BY_ID(id)` |
| `EntityReference`, цель удаления объекта | Любая из перечисленных форм |

Компилятор проверяет соответствие вида GraphID функции. Например, `NODE` не примет ID ребра. Для прямой ссылки используйте каноническую строку, типизированный GraphID, константу `graph_id('node-1:1')` или столбец GraphID в `WRITE FOR`. Динамическое поле наподобие `NODE(e._from)` не подходит как цель записи. Если узел уже связан, укажите его имя. В имени параметра и имени привязки регистр значим.

```json
{"id":{"graphId":"node-1:1"}}
```

```text
WRITE {
  LET city = NODE($id);
  LET route = EDGE('edge-1:1');
  LET detail = FRAGMENT_BY_ID('fragment-1:1');
  UPDATE route SET origin = city.name;
  RETURN route.origin, detail._id AS detailId
}
```

**Ответ** — `origin = 'Москва', detailId = fragment-1:1`.

## Создание узлов и рёбер

```ebnf
CreateNode = "CREATE" "NODE" [ OfType ] "AS" Identifier [ SetClause ] .
CreateEdge = "CREATE" "EDGE" [ OfType ] "FROM" NodeReference "TO" NodeReference
             "AS" Identifier [ SetClause ] .
OfType = "OF" "TYPE" TypeName { "," TypeName } .
```

`CREATE` выделяет новый GraphID при каждом выполнении. Одинаковые свойства у двух узлов и совпадающие концы двух рёбер допустимы, если это разрешают правила каталога. Для поиска по ключу перед созданием используйте [MERGE](query-writes.md#создание-по-ключу).

Обязательное `AS` задаёт уникальное в блоке имя создаваемого объекта. Его можно использовать уже в собственном `SET`. Для ребра обе вершины должны существовать к моменту выполнения. Направление идёт от `FROM` к `TO`. Допустима петля с одинаковыми концами. Если `SET` пропущен, объект создаётся без пользовательских свойств. Чтобы изменить концы с сохранением ID ребра, используйте [REWIRE](query-writes.md#rewire).

```text
WRITE {
  CREATE NODE AS station SET name = 'Вокзал';
  CREATE EDGE FROM NODE('node-1:1') TO station AS way SET minutes = 15;
  CREATE EDGE FROM station TO station AS loop;
  RETURN station, way, loop
}
```

**Ответ** — `station = node-5:1, way = edge-4:1, loop = edge-5:1`.

## Несколько свойств в одной команде

```ebnf
UpdateCommand = "UPDATE" [ "IF" "EXISTS" ] MetaReference SetClause .
SetClause = "SET" ( Assignment { "," Assignment } | WriteMap | parameter ) .
Assignment = [ Identifier "." ] AttributeName "=" AttributeValue .
WriteMap = "{" AttributeName ":" AttributeValue { "," AttributeName ":" AttributeValue } "}" .
AttributeName = word | string .
```

`SET` ставится после `CREATE NODE`, `CREATE EDGE`, `MERGE`, `COPY` узла или ребра, либо после цели `UPDATE`. У фрагментов свойств нет. Присваивание добавляет отсутствующий ключ или заменяет его значение. Ключи, которых нет в списке, сохраняются.

### Присваивания через запятую

Присваивания выполняются слева направо. Каждое выражение видит результат предыдущих присваиваний. Префикс перед точкой должен совпадать с именем цели. В `UPDATE NODE($id) SET qty = 10` префикс недопустим. В одном `SET` нельзя указать один ключ дважды, даже в формах `qty` и `n.qty`. Следующая команда может изменить тот же ключ.

Значением служит скаляр или `NULL`. Допустимы литералы, параметры, столбцы пакета, свойства уже связанных объектов, их `_id`, преобразования и вычисления со скалярным результатом. Сам объект, список или словарь хранить в одном свойстве нельзя. Имя `_id` защищено. Имена со знаками или пробелами заключайте в одинарные кавычки. Не используйте для пользовательских свойств имена [системных полей](model.md).

**Тип существующего значения.** Нельзя заменить целое число строкой одним присваиванием. Явный `NULL` совместим с любым типом. Чтобы поменять тип, сначала запишите `NULL` или удалите свойство и задайте его заново. Итоговое значение должно удовлетворять [правилам каталога](query-catalog.md#ограничения-для-свойств).
```text
WRITE {
  CREATE NODE AS n SET qty = 10, foo = 'bar';
  UPDATE n SET n.qty = 20, label = string(n.qty), 'код места' = 'A1';
  RETURN n.qty, n.foo, n.label, n.'код места' AS seat
}
```

**Ответ** — `qty = 20, foo = 'bar', label = '20', seat = 'A1'`.

### Словарь и параметр

Словарь в тексте вычисляется в порядке записи полей. Словарь `mapValue` из параметра применяется в порядке имён ключей. Оба варианта должны содержать хотя бы одно поле. Ключи словаря указывайте без префикса цели.

```json
{"attrs":{"mapValue":{"values":{"rank":{"integerValue":"2"},"active":{"boolValue":true}}}}}
```

```text
WRITE {
  CREATE NODE AS n SET {name: 'Станция', rank: 1};
  UPDATE n SET $attrs;
  RETURN n.name, n.rank, n.active
}
```

**Ответ** — `name = 'Станция', rank = 2, active = TRUE`.

### Условное обновление

`UPDATE IF EXISTS` пропускает отсутствующий узел или ребро. Обычный `UPDATE` в таком случае прерывает блок с `NotFound`. Неверный GraphID и ошибка преобразования при обновлении существующей цели прерывают обе формы. Без `RETURN` сервер не возвращает строк.
```text
WRITE {
  UPDATE IF EXISTS NODE('node-900000:1') SET status = 'новый';
  UPDATE NODE(graph_id('node-2:1')) SET visited = TRUE;
}
```

**Ответ** — 0 строк. У узла `node-2:1` установлено `visited = TRUE`.

## Удаление свойства

```ebnf
RemoveAttribute = "REMOVE" [ "IF" "EXISTS" ] Identifier "." AttributeName .
```

Для этой формы требуется привязка узла или ребра. Сначала свяжите существующий объект через `LET`. При отсутствии ключа на существующем объекте команда завершается успешно. `IF EXISTS` также допускает, что ранее связанный объект к этому шагу уже удалён. Эта оговорка не отменяет проверку в предшествующем `LET`.

`REMOVE` удаляет ключ, а `SET … = NULL` сохраняет его со значением `NULL`. Условие `IS MISSING` истинно только для отсутствующего ключа, `IS NULL` — в обоих случаях. См. [проверки наличия](query-predicates.md).
```text
WRITE {
  CREATE NODE AS n SET old = 7, spare = 8;
  REMOVE n.old;
  REMOVE IF EXISTS n.old;
  UPDATE n SET spare = NULL;
  RETURN n
}
```

**Ответ** — `node-8:1` с единственным свойством `spare = NULL`.

## Владение и включения

```ebnf
CreateFragment = "CREATE" "FRAGMENT" [ "IF" "NOT" "EXISTS" ] "FOR" MetaReference
                 [ "WITH" "MEMBERS" ( parameter | MemberSelection ) ] "AS" Identifier .
MemberSelection = "{" WriteSelection "RETURN" Identifier "}" .
```

`FOR` указывает владельца, узел или ребро. Каждый владелец может иметь только один фрагмент. Владелец не включается в него автоматически. Без `WITH MEMBERS` новый фрагмент пуст. Секция `AS` связывает сам фрагмент. Для изменения состава служат `ADD`, `REMOVE` и `MOVE`. Секция `SET` недоступна.

Если владелец уже имеет фрагмент, обычное создание завершится ошибкой. Вариант `IF NOT EXISTS` связывает имеющийся фрагмент и сохраняет его состав. Секция `WITH MEMBERS` применяется только при фактическом создании. В любом случае синтаксис и типы параметров проверяются до исполнения.

```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner AS f;
  CREATE FRAGMENT IF NOT EXISTS FOR owner AS same;
  RETURN f._id AS created, same._id AS reused
}
```

**Ответ** — `created = fragment-2:1, reused = fragment-2:1`.

### Список GraphID

Параметр `graphIds` перечисляет существующие узлы и рёбра. Включение ребра не добавляет его концы. Повтор ID вызывает ошибку включения и откат блока. Пустой список создаёт пустой фрагмент.
```json
{"ids":{"graphIds":{"ids":["node-1:1","edge-1:1"]}}}
```

```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS $ids AS f;
  RETURN f._id AS groupId
}
```

**Ответ** — `fragment-3:1`.

### Выборка участников

Внутренний `MATCH` видит уже выполненные изменения блока. Его `RETURN` выбирает ровно одно связанное имя узла или ребра. Повторные совпадения с одним GraphID дают одно включение. Правила выборки приведены в [разделе MATCH](query-writes.md#как-обновить-каждую-цель-один-раз).
```text
WRITE {
  CREATE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS {
    MATCH EDGE AS e WHERE e.hours IS NOT NULL RETURN e
  } AS f;
  RETURN owner, f
}
```

**Ответ** — `owner = edge-6:1, f = fragment-4:1`.

## Изменение состава

```ebnf
AddMember = "ADD" [ "IF" "NOT" "EXISTS" ] MetaReference "TO" FragmentReference .
RemoveMember = "REMOVE" [ "IF" "EXISTS" ] MetaReference "FROM" FragmentReference .
```

`ADD` создаёт прямое включение, `REMOVE` снимает его. Включения в другие фрагменты сохраняются. Чтобы представить вложенный фрагмент, включите узел или ребро, которым он принадлежит.

Повторное добавление и снятие отсутствующего включения вызывают `FailedPrecondition`. `ADD IF NOT EXISTS` пропускает повторное добавление, но требует существования обоих объектов. `REMOVE IF EXISTS` допускает отсутствие включения, участника или фрагмента. Для переноса используйте [MOVE](query-writes.md#move).
```text
WRITE {
  CREATE NODE AS owner;
  CREATE NODE AS child;
  CREATE FRAGMENT FOR owner AS f;
  ADD child TO f;
  ADD IF NOT EXISTS child TO f;
  ADD EDGE('edge-1:1') TO f;
  REMOVE child FROM f;
  REMOVE IF EXISTS child FROM f;
  RETURN owner, f, child
}
```

**Ответ** — `owner = node-11:1, f = fragment-5:1, child = node-12:1`.

## Назначение типа

```ebnf
AddType = "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" MetaReference .
RemoveType = "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" MetaReference .
```

`OF TYPE` принимает одно или несколько имён через запятую. Узел принимает типы узлов, ребро — типы рёбер. Снятие типа сохраняет объект и его свойства.

- Для `EXPLICIT` назначение хранится отдельно от свойств. Повторное назначение или снятие отсутствующего типа без оговорки даёт ошибку. `IF NOT EXISTS` разрешает повторное назначение существующему объекту. `REMOVE IF EXISTS` допускает также отсутствие цели.
- Для вычисляемого типа в `OF TYPE` условие проверяется сразу после встроенного `SET`. Значения полей из него не выводятся. Команды `ADD TYPE` и `REMOVE TYPE` к вычисляемым типам неприменимы.
- Обязательность и тип полей проверяются при фиксации. После назначения можно заполнить недостающие поля следующей командой того же блока. Для изменения множества объектов используйте [назначение по выборке](query-writes.md#назначение-и-снятие-типа-по-выборке).

Создайте два [явных типа](query-types.md) отдельными запросами.

```text
CREATE TYPE Stop ON NODE EXPLICIT (name string NOT NULL)
```

**Ответ** — `action = CREATE, kind = TYPE, name = STOP`.

```text
CREATE TYPE Service ON EDGE EXPLICIT (minutes int NOT NULL)
```

**Ответ** — `action = CREATE, kind = TYPE, name = SERVICE`.

```text
WRITE {
  CREATE NODE OF TYPE Stop AS a SET name = 'А';
  CREATE NODE AS b SET name = 'Б';
  ADD TYPE Stop TO b;
  ADD IF NOT EXISTS TYPE Stop TO b;
  CREATE EDGE OF TYPE Service FROM a TO b AS e SET minutes = 15;
  REMOVE TYPE Stop FROM b;
  REMOVE IF EXISTS TYPE Stop FROM b;
  RETURN TYPES(a) AS firstTypes, TYPES(b) AS lastTypes, TYPES(e) AS edgeTypes
}
```

**Ответ** — `firstTypes = ['STOP'], lastTypes = [], edgeTypes = ['SERVICE']`.

## Удаление

```ebnf
DeleteCommand = "DELETE" [ "IF" "EXISTS" ] EntityReference [ "CASCADE" ] .
```

Удаление по ID допускает повтор даже без `IF EXISTS`. Предшествующее обращение `LET n = NODE($id)` по-прежнему требует существующего узла. Для повторяемой операции удаляйте по прямой ссылке. В `RETURN` имя удалённого объекта даёт `NULL`, а обращение к `_id` сохраняет его прежний GraphID.

| Цель | Что удаляется без `CASCADE` | Что сохраняется |
|---|---|---|
| Фрагмент | Сам фрагмент, связь с владельцем, все прямые включения | Владелец и объекты-участники |
| Ребро | Ребро, его свойства, назначения типов, включения в другие фрагменты, собственный фрагмент | Концы ребра и прочие объекты из состава собственного фрагмента |
| Узел | Узел, его свойства, назначения типов, включения, собственный фрагмент и все инцидентные рёбра со связанными данными | Соседние узлы |

```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE EDGE FROM a TO b AS e;
  CREATE FRAGMENT FOR e AS f;
  ADD b TO f;
  DELETE a;
  DELETE IF EXISTS e;
  RETURN a._id AS oldId, a, b, e, f
}
```

**Ответ** — `oldId = node-15:1, a = NULL, b = node-16:1, e = NULL, f = NULL`.

### Каскад

`CASCADE` дополнительно удаляет участников удаляемых фрагментов и продолжает обход через их собственные фрагменты. Общий участник исчезнет из **всех** других фрагментов, а удаление узла захватит его связи. Повторно достигнутые объекты обрабатываются один раз. При прямом удалении фрагмента с каскадом его владелец защищён. Если каскад добирается до этого владельца, весь блок завершается с `FailedPrecondition`.

```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE FRAGMENT FOR a AS f;
  ADD b TO f;
  DELETE f CASCADE;
  RETURN a, b, f
}
```

**Ответ** — `a = node-17:1, b = NULL, f = NULL`.

Перед каскадным удалением проверьте [прямой состав и обратные включения](fragments.md). [EXPLAIN](query-profile.md) строит план без исполнения, проверки наличия объектов и перечисления последствий каскада.

```text
EXPLAIN WRITE {
  DELETE FRAGMENT('fragment-1:1') CASCADE;
}
```

**Ответ** — `logical = Write(DeleteEntity), physical = BeginIndexedBatch -> Write(DeleteEntity) -> ValidateResult -> Commit(sync)`.

## Результат записи

```ebnf
WriteProjection = Expression [ "AS" Identifier ] .
```

`RETURN` формирует строку после выполнения команд текущей итерации. Доступны связанные объекты, их `_id`, пользовательские свойства, значения строки пакета и выражения, в том числе `TYPES(n)`. Для вычислений задавайте `AS`. Имена столбцов должны быть уникальны, например `a._id AS sourceId, b._id AS targetId`. Чтобы получить концы ребра или владельца фрагмента, верните целый объект. Прямая проекция `RETURN e._from` в блоке записи недоступна.

Агрегаты по строкам блока, `GROUP BY`, `ORDER BY`, `OFFSET` и `LIMIT` в такой проекции недоступны. После записи запускайте отдельное чтение, если нужна группировка или сортировка сохранённых данных.

```text
WRITE {
  CREATE NODE AS n SET pieces = 3, price = decimal('19.95');
  RETURN n._id, n.pieces, decimal(n.pieces) * decimal(n.price) AS amount
}
```

**Ответ** — `_id = node-19:1, pieces = 3, amount = 59.85`.

## Пакетная запись

```ebnf
BatchHead = "WRITE" "FOR" Identifier "IN" parameter .
```

Параметр должен быть таблицей `rowBatch`. После заголовка идёт обычный блок в фигурных скобках. В каждой итерации `r` обозначает текущую строку. Её поля доступны как `r.name`, `r.age`. Каждая итерация заново связывает имена объектов, и они не могут совпадать с именем строки. Изменения предыдущих строк уже видны, но остаются частью одной [транзакции](transactions.md).

Пустая таблица с корректной схемой даёт ноль строк. Ошибка преобразования в любой строке отменяет весь пакет. Функция `nullable(…)` заменяет ошибку преобразования на `NULL`.
```json
{
  "rows": {
    "rowBatch": {
      "columns": [
        {"name":"name","type":"QUERY_INPUT_TYPE_STRING"},
        {"name":"age","type":"QUERY_INPUT_TYPE_STRING"}
      ],
      "rows": [
        {"values":[{"stringValue":"Ирина"},{"stringValue":"31"}]},
        {"values":[{"stringValue":"Антон"},{"stringValue":"?"}]}
      ]
    }
  }
}
```

```text
WRITE FOR r IN $rows {
  CREATE NODE AS n SET name = r.name, age = nullable(int(r.age));
  RETURN n.name, n.age
}
```

**Ответ** — `(name = 'Ирина', age = 31)`, `(name = 'Антон', age = NULL)`.

### Схема rowBatch

В Workspace передавайте JSON-карту, в gRPC — поле `typedParameters` с именем без `$`. Имена столбцов уникальны и имеют форму простых идентификаторов. В каждой строке задайте ровно по одной ячейке на столбец, в порядке схемы. Списки, карты и объекты в качестве ячеек не принимаются. Для строковых представлений чисел, времени и байтов действуют [правила скалярных параметров](query-parameters.md).

| Суффикс после `QUERY_INPUT_TYPE_` | Поле ячейки в JSON | Значение |
|---|---|---|
| `GRAPH_ID` | `graphId` | `"node-1:1"` |
| `STRING` | `stringValue` | `"Москва"` |
| `INT64` | `integerValue` | `"42"` |
| `FLOAT` | `floatValue` | `1.5` |
| `DECIMAL` | `decimalValue` | `"19.95"` |
| `BOOL` | `boolValue` | `true` |
| `DATE` | `dateValue` | `"2026-01-01"` |
| `DATETIME` | `datetimeValue` | `"2026-01-01T12:00:00Z"` |
| `DURATION` | `durationValue` | `"2h30m"` |
| `BYTES` | `bytesValue` | `"AQI="` в Base64 |
| `NULL` | `null` | `true` |

Ячейку `{"null":true}` можно передать в столбце любого типа. Для адресации цели во всех строках нужен непустой GraphID одного ожидаемого вида. Столбец для `NODE(r.id)` нельзя одновременно использовать в `EDGE(r.id)`. Список `graphIds` не заменяет таблицу.

### Несколько изменений одного объекта

Повторяющиеся GraphID в пакете обрабатываются в порядке входных строк. `RETURN` сохраняет значения на конец каждой итерации. В базе после фиксации остаётся результат последней итерации для объекта.
```json
{
  "rows": {"rowBatch": {
    "columns": [
      {"name":"id","type":"QUERY_INPUT_TYPE_GRAPH_ID"},
      {"name":"delta","type":"QUERY_INPUT_TYPE_INT64"}
    ],
    "rows": [
      {"values":[{"graphId":"node-1:1"},{"integerValue":"3"}]},
      {"values":[{"graphId":"node-1:1"},{"integerValue":"2"}]}
    ]
  }}
}
```

```text
WRITE FOR r IN $rows {
  LET city = NODE(r.id);
  UPDATE city SET visits = COALESCE(int(city.visits), 0) + r.delta;
  RETURN city.name, city.visits
}
```

**Ответ** — `(name = 'Москва', visits = 3)`, `(name = 'Москва', visits = 5)`.

## Лимиты и откат

| Параметр | Что проверяется |
|---|---|
| `query.write_max_rows` | Количество строк входного пакета и отдельно суммарное число целей выборок во всех итерациях. Штатный предел — 4096 для каждой проверки |
| `query.write_max_steps` | Общее число шагов всех итераций. Штатный предел — 65 536 |
| `query.write_request_max_bytes` | Всё сообщение записи, включая параметры, по умолчанию 3 МиБ |
| `query.attribute_record_max_bytes` | Отдельная запись свойства вместе с заголовком и именем, по умолчанию 64 КиБ |
| `system.query_result_max_bytes` | Весь ответ, по умолчанию 64 МиБ |

`LET` шаг записи не расходует. Создание объекта, каждое свойство в `SET`, каждое имя в `OF TYPE`, добавление или снятие включения, назначение или снятие типа, удаление и перепривязка ребра расходуют по шагу. `MOVE` расходует два. Условный пропуск также учитывается. При компиляции учитываются известные операции для каждой строки, в том числе список `WITH MEMBERS $ids`. Во время исполнения дополнительно учитываются фактические изменения по выборке, включения, скопированные свойства и запись нового ключа `MERGE`. Каскад затрагивает множество записей хранилища и расходует отдельный бюджет работы. См. [полную таблицу лимитов](configuration.md).

| Код gRPC | Пример и действие |
|---|---|
| `InvalidArgument` | Неизвестная привязка, несовместимая схема пакета, неверный вид GraphID. Исправьте текст или данные |
| `NotFound` | Нет обязательной цели `LET`, `UPDATE`, конца ребра. Проверьте ID |
| `FailedPrecondition` | Нарушено правило типа, повторное включение, неоднозначный ключ `MERGE`. Проверьте состояние графа |
| `ResourceExhausted` | Слишком большой пакет, ответ или объём работы. Уменьшите число строк или сократите проекцию |
| `Aborted` | Конфликт транзакций или смена каталога. Повторите весь запрос на свежем состоянии |

Сервер проверяет [ограничения](query-catalog.md#ограничения-для-свойств) и размер ответа до фиксации. Ошибка последней команды или превышение предела ответа откатывает и предыдущие изменения. Если клиент потерял связь или не дождался подтверждения, сначала проверьте состояние базы. Слепой повтор `CREATE` может создать дубликат. При разбиении пакета каждая часть фиксируется отдельно.

[Запись по выборке и работа со связями](query-writes.md) · [Транзакции и повторы](transactions.md) · [Справочник MDB Query](query.md)

## Время записи

Чтобы получить детализацию успешной фиксации через gRPC, задайте в метаданных запроса `metagraph-write-timing` значение `1`. В конце вызова сервер возвращает trailers с префиксом `metagraph-write-`. Поля с суффиксом `-ns` содержат целое число наносекунд.

| Поле после префикса | Интервал |
| --- | --- |
| `attempts` | Число попыток записи в хранилище |
| `storage-ns` | Суммарное время в хранилище, включая повторные попытки и очистку |
| `execute-ns` | Выполнение тела транзакции, включая захват блокировок |
| `finalize-ns` | Финальные проверки и сборка отложенных изменений |
| `publication-ns` | Публикация с ожиданием очереди и результата синхронизации |
| `admission-wait-ns` | Часть публикации до допуска к группе |
| `release-ns` | Освобождение блокировок |
| `release-wait-ns` | Часть освобождения в ожидании общего мьютекса |

Исторические поля `commit-ns` и `commit-wait-ns` сохранены. В автономном режиме это полная длительность Commit в Pebble и входящее в неё ожидание. На Master первое поле отражает весь вызов координатора, второе равно нулю. При суммировании стадий используйте только execute, finalize, publication и release. Время RPC дополнительно включает разбор запроса и передачу ответа.

### Публикация снимков

Обычное чтение закрепляет последнюю опубликованную версию. Пока идёт синхронизация WAL, новый читатель может сразу получить предыдущую версию. После успешного ответа на запись следующий запрос на этом узле видит её результат или более позднее состояние. Долгое чтение удерживает старые версии до освобождения последней ссылки.

В автономном режиме в группу входит до 32 готовых пакетов общим размером до 8 МиБ. Одиночный пакет большего размера проходит отдельно. Если очередь уже содержит несколько пакетов и вся выбранная группа занимает до 4 КиБ, сервер объединяет её в один пакет Pebble. В остальных случаях каждый пакет фиксируется отдельно. Успешный ответ выдаётся после публикации всей группы. Дополнительного таймера ожидания нет. Для объединённых пакетов `commit-ns` и `commit-wait-ns` отражают общую фиксацию. [Репликация](replication.md) сохраняет позицию каждой транзакции.

Для простых выборок полей по буквальному ID без параметров, привязки к каталогу и сеанса RBAC сервер переиспользует до 256 планов с текстом до 1 024 байт. При изменении лимитов план компилируется заново. Каждый вызов читает данные из своего снимка. Пока сервис обрабатывает запросы на запись, число одновременно исполняемых таких выборок ограничено половиной GOMAXPROCS с округлением вниз, минимум один. Ожидание учитывает отмену и срок запроса.
