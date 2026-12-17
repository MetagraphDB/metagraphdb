# Параметры запроса

[Справочник MDB Query](query.md) · [gRPC API](grpc.md) · [Данные для примеров](model.md#маршрут-в-одной-транзакции) · [English](query-parameters.en.md)

[Скаляры](#скалярные-значения) · [ID](#graphid-и-graphids) · [Коллекции](#list-и-mapvalue) · [Строки записи](#rowbatch) · [Ошибки](#ошибки-параметров)

## Имя и передача значения

```ebnf
параметр = "$" ( латинская_буква | "_" ) { латинская_буква | "_" | цифра }
```

В тексте пишите `$city`, в карте параметров — `city`. Регистр важен. У всех вхождений одного параметра общее типизированное значение. Вызов с новым набором значений не меняет текст запроса.

Параметр заменяет только значение. Имена полей, источников и типов задаются в тексте запроса. В одинарных кавычках `'$city'` — обычная строка.

**В Workspace** вставьте следующий объект в поле «Параметры». В последующих примерах заменяйте его целиком. В [запросе gRPC](grpc.md#пример-обмена) этот же объект помещается в поле `typedParameters`, а запрос в поле `text`.

```json
{
  "city": {"stringValue":"Москва"},
  "hours": {"integerValue":"4"}
}
```

```text
FROM NODE AS a WHERE a.name = $city
MATCH (a)-[e]->(b) WHERE e.hours >= $hours
RETURN b.name AS destination, e.hours AS travel
```

**Ответ** — `destination = Нижний Новгород`, `travel = 4`.

## Скалярные значения

У каждого параметра выбирается ровно один вариант. В таблице приведено **значение одного ключа** карты в формате ProtoJSON.

| Тип | Запись | Где применять |
|---|---|---|
| GraphID | `{"graphId":"node-1:1"}` | `NODE($id)`, сравнение с `_id` |
| String | `{"stringValue":"Москва"}` | Строковое значение, включая неконтролируемый пользовательский текст |
| Int64 | `{"integerValue":"4"}` | Целочисленная арифметика, `LIMIT`, `OFFSET` |
| Float64 | `{"floatValue":1.25}` | Число с плавающей точкой |
| Decimal | `{"decimalValue":"19.95"}` | Точное десятичное значение |
| Bool | `{"boolValue":false}` | Логическое условие |
| Date | `{"dateValue":"2026-03-19"}` | Календарная дата |
| Datetime | `{"datetimeValue":"2026-03-19T12:15:00Z"}` | Момент времени с часовым поясом |
| Duration | `{"durationValue":"1h30m"}` | Длительность |
| Bytes | `{"bytesValue":"YWJj"}` | Байты `abc` в Base64 |
| NULL | `{"null":true}` | Явное пустое значение |

Кавычки у `"4"` в поле `integerValue` сохраняют точность 64-битного целого в JSON. Тип задаёт имя варианта. `{"stringValue":"4"}` передаёт строку. Условие `e.hours >= $hours` для неё уже не будет числовым. Диапазоны и [преобразования скаляров](attribute-types.md#таблица-преобразований) применяются и к значениям приложения.

### Отсутствие параметра и NULL

Отсутствие обязательного ключа вызывает ошибку компиляции. Явное значение `{"null":true}` передаёт `NULL`. Сервер проверяет формат типизированного значения до вычисления выражений. Чтобы [nullable](attribute-types.md#null-и-nullable) мог обработать ошибку преобразования, передавайте исходный текст как `stringValue`.

```json
{"discount":{"null":true},"input":{"stringValue":"нет цены"}}
```

```text
FROM NODE('node-1:1') AS n
RETURN COALESCE($discount, 0) AS discount,
       nullable(decimal($input)) AS price
```

**Ответ** — `discount = 0`, `price = NULL`.

## GraphID и graphIds

Для `graphId` используйте [каноническую форму](read.md#поиск-по-graphid). Для параметра типа String приведите значение явно, например `EDGE(graph_id($text))`.

```json
{"id":{"graphId":"edge-1:1"}}
```

```text
FROM EDGE($id) AS e RETURN e.name, e._from, e._to
```

**Ответ** — `name = Экспресс`, `_from = node-1:1`, `_to = node-2:1`.

В `graphIds` передаётся список строковых ID. [ENTITIES](read.md#entities) принимает `graphIds` и сохраняет порядок и повторы. Параметр подходит также для `IN`, проверок множеств и начального заполнения фрагмента. В операциях над множествами повторы не учитываются.

```json
{"ids":{"graphIds":{"ids":["node-1:1","edge-1:1","node-1:1"]}}}
```

```text
FROM ENTITIES($ids) AS x RETURN x._id
```

**Ответ** — `node-1:1`, `edge-1:1`, `node-1:1`.

Устаревшая карта gRPC `parameters` принимает упакованные ID в `entityId`. Передавать одно имя и в `parameters`, и в `typedParameters` запрещено. Упакованный ID включает вид и номер машины. Номер узла сам по себе не является GraphID.

## list и mapValue

Список сохраняет порядок и повторы. Поле словаря выбирается по ключу, отсутствие ключа даёт `NULL`. Словарь можно использовать как набор присваиваний в [SET](write.md#несколько-свойств-в-одной-команде).

```json
{
  "cities": {"list":{"values":[
    {"stringValue":"Москва"}, {"stringValue":"Казань"}
  ]}},
  "options": {"mapValue":{"values":{
    "suffix":{"stringValue":"Россия"}, "active":{"boolValue":true}
  }}}
}
```

```text
FROM NODE AS n WHERE n.name IN $cities
RETURN n.name AS city, $options.suffix AS country
ORDER BY city
```

**Ответ** — `(Казань, Россия)`, `(Москва, Россия)`.

Каждый элемент `values` в обоих вариантах — скалярный `QueryInputValue`, включая GraphID и NULL. Вложить в него новый параметр `list`, `mapValue` или `rowBatch` нельзя. [Литералы коллекций](query-lambdas.md) в самом языке имеют собственные правила вложенности.

## rowBatch

Таблица предназначена для [WRITE FOR](write.md#пакетная-запись). Порядок и число ячеек в каждой строке должны совпадать со [схемой столбцов](grpc.md#параметры-запроса). Поле `r.city` обращается к столбцу с именем `city`. Для `NULL` передайте ячейку `{"null":true}`. Пакет выполняется в одной транзакции.

Следующий пример **записывает данные**. Выполните его в отдельной временной базе.

```json
{
  "rows":{"rowBatch":{
    "columns":[
      {"name":"city","type":"QUERY_INPUT_TYPE_STRING"},
      {"name":"hours","type":"QUERY_INPUT_TYPE_INT64"}
    ],
    "rows":[
      {"values":[{"stringValue":"Тула"},{"integerValue":"2"}]},
      {"values":[{"stringValue":"Орёл"},{"null":true}]}
    ]
  }}
}
```

```text
WRITE FOR r IN $rows {
  CREATE NODE AS n SET name = r.city, hours = r.hours;
  RETURN n.name, n.hours
}
```

**Ответ** — `(Тула, 2)`, `(Орёл, NULL)`.

## Ошибки параметров

| Симптом | Что проверить |
|---|---|
| Не задан параметр | Имя с учётом регистра, без `$` в JSON. Панель Workspace не должна содержать обёртку `typedParameters` |
| Не задан тип | В одном объекте нужен один вариант значения. Используйте `{"null":true}` вместо JSON `null` |
| Ожидается список GraphID | Укажите `graphIds.ids`. Проверьте вид каждого ID и отсутствие ведущих нулей |
| Ошибка строки пакета | Сверьте число ячеек, позицию и тип каждого столбца. Нумерация строк и столбцов ошибки начинается с 1 |
| Превышен размер входа | У `list` и `mapValue` действует `query.read_max_ids`. У `graphIds` вход ограничен `query.write_max_steps`, для чтения также действует `query.read_max_ids`. У пакета есть `query.write_max_rows` и общий предел байтов |

[Декодирование QueryRequest](../service/metadb/queryinput/parameters.go) · [Схема protobuf](../service/metadb/pb/metadb.proto) · [Лимиты и диагностика](query-profile.md#лимиты)
