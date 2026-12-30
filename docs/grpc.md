# gRPC API

[Содержание](README.md) · [English](grpc.en.md)

Публичный контракт определён в [metadb.proto](../service/metadb/pb/metadb.proto). Сервис `MetagraphDB` версии 2 предоставляет два метода.

| Метод | Назначение |
| --- | --- |
| `Metadata` | Проверить версию API и языка, дедлайн, пределы текста и ответа, число строк записи и GraphID чтения |
| `Query` | Передать текст и параметры, получить строки с типизированными значениями или план `EXPLAIN` |

В 6.0.0 ответ `Metadata` содержит `api_version = 2` и `query_language_version = 0.13`. Проверяйте версию языка перед отправкой [`>>` и `<<`](nesting.md). Клиентам со старым методом `Dump` нужен [переход на Query](release-5.6.0.md#совместимость-клиентов).

В [Docker Compose](getting-started.md#docker) gRPC доступен только внутри сети `database` по адресу `metagraphdb:8000` с TLS. Команды для `localhost:8001` ниже относятся к отдельному серверу с таким адресом и конфигурацией.

## Защищённые вызовы

При [включённом RBAC](domain-rules.md) оба метода требуют ровно одно значение `authorization`. По умолчанию подключайтесь по TLS. Для локального сервера с `MDB_SECURITY_TLS_ENABLED=false` укажите `-plaintext` в grpcurl. Пароль и токены при этом передаются открыто. Для пользователя передавайте `Basic <base64(имя:пароль)>`, для сервиса — `Bearer имя:токен`. Метаданные `metagraph-domain` выбирают один домен на вызов. При отсутствии заголовка используется домен пользователя, по умолчанию `public`. Требуется право USAGE.

```bash
grpcurl -cacert ca.crt -proto service/metadb/pb/metadb.proto \
  -H "authorization: Bearer crm_sync:$CRM_TOKEN" \
  -H "metagraph-domain: crm" -d '{"text":"SHOW CURRENT ROLES"}' \
  localhost:8001 MetagraphDB/Query
```

Для повторных вызовов отправьте Query с текстом `LOGIN` и исходными учётными данными. Первое значение первой строки — случайный ключ сессии. Передавайте его как `Bearer <ключ>` без имени. Сессия живёт один час в памяти сервера. `LOGOUT` с этим ключом завершает сессию. Роли и права перепроверяются на каждый вызов. Одновременно поддерживается до 4096 сессий. `SHOW CURRENT USER`, `SHOW CURRENT DOMAIN` и `SHOW CURRENT ROLES` показывают контекст.

Ошибочные учётные данные дают `Unauthenticated`, недоступный домен или запрещённое изменение — `PermissionDenied`, сбой загрузки правил — `Unavailable`. Чтение скрытой сущности возвращает тот же результат, что и при её отсутствии.

## Примеры для конфигурации без RBAC

Для проверки сервера без браузера понадобится [grpcurl](https://github.com/fullstorydev/grpcurl). Запустите команды из корня репозитория при работающем сервере с `config.yaml`.

```bash
grpcurl -plaintext -proto service/metadb/pb/metadb.proto \
  -d '{}' localhost:8001 MetagraphDB/Metadata

grpcurl -plaintext -proto service/metadb/pb/metadb.proto \
  -d '{"text":"FROM NODE AS n RETURN n LIMIT $size","typedParameters":{"size":{"integerValue":"5"}}}' \
  localhost:8001 MetagraphDB/Query
```

В JSON для `Query` параметры находятся внутри `typedParameters`. В панели Workspace вводится только содержимое этой карты. Для получения отдельных GraphID в текстовом формате `node-1:1` передайте `"graphIdFormat":"QUERY_GRAPH_ID_FORMAT_TEXT"` в запросе. По умолчанию отдельные GraphID передаются числами.

## Параметры запроса

В ProtoJSON у каждого `QueryParameter` заполнен один вариант `oneof`. Числа Int64 и UInt64 безопаснее передавать десятичными строками. Текстовый GraphID и упакованное число обозначают один и тот же ID в разных форматах. Не преобразуйте упакованное значение через JavaScript `Number` из-за риска потери точности.

| Значение | Пример одного параметра | Тип столбца пакета после `QUERY_INPUT_TYPE_` |
| --- | --- | --- |
| GraphID | `{"graphId":"node-1:1"}` | `GRAPH_ID` |
| Строка | `{"stringValue":"Москва"}` | `STRING` |
| Целое | `{"integerValue":"42"}` | `INT64` |
| Логическое | `{"boolValue":false}` | `BOOL` |
| С плавающей точкой | `{"floatValue":0.25}` | `FLOAT` |
| Десятичное | `{"decimalValue":"12.50"}` | `DECIMAL` |
| Дата | `{"dateValue":"2026-01-01"}` | `DATE` |
| Момент времени | `{"datetimeValue":"2026-01-01T00:00:00Z"}` | `DATETIME` |
| Длительность | `{"durationValue":"4h"}` | `DURATION` |
| Байты в Base64 | `{"bytesValue":"YWJj"}` | `BYTES` |
| NULL | `{"null":true}` | `NULL` или пропуск в типизированном столбце |
| Список значений | `{"list":{"values":[{"integerValue":"1"}]}}` | Только как параметр |
| Словарь | `{"mapValue":{"values":{"active":{"boolValue":true}}}}` | Только как параметр |
| Список ID | `{"graphIds":{"ids":["node-1:1","edge-1:1"]}}` | Только как параметр |
| Таблица | [Пример rowBatch](write.md#пакетная-запись) | Только как параметр |

Карта `parameters` старого формата принимает упакованные ID через `entityId`. Имена между ней и `typedParameters` не должны повторяться. Для новых клиентов проще использовать одну `typedParameters`. Синтаксис и значения типизированных параметров проверяются до вычисления выражений. Для преобразования непроверенного ввода внутри `nullable` передавайте строку.

## Пример обмена

Запрос для первого узла из [маршрута](model.md#маршрут-в-одной-транзакции) на свежей базе с номером машины 1.

```json
{
  "text": "FROM NODE($id) AS n RETURN n._id AS cityId, n.name",
  "typedParameters": {"id": {"graphId": "node-1:1"}},
  "graphIdFormat": "QUERY_GRAPH_ID_FORMAT_TEXT"
}
```

Ожидаемый ответ в ProtoJSON.

```json
{
  "rows": {
    "columns": ["cityId", "name"],
    "rows": [
      {"values": [{"graphIdText":"node-1:1"}, {"stringValue":"Москва"}]}
    ]
  }
}
```

## Как разобрать ответ

Сначала определите вариант `QueryResponse.result`. Для `EXPLAIN` приходит `explanation` с полями `logical` и `physical`. Для исполненного запроса сопоставьте каждому имени в `rows.columns` значение с той же позицией в `rows.rows[i].values`. Пустой список строк в ProtoJSON может быть опущен.

- Список лежит в `QueryValue.list.values`. Каждый элемент — снова `QueryValue`. Для чтения списков обновите клиентские типы из [схемы v2](../service/metadb/pb/metadb.proto).
- В `QueryValue` целое лежит в `integer`. У параметра на входе поле называется `integerValue`. `{"null":true}` означает пустую ячейку. Проверяйте вариант `oneof`, чтобы отличать пустоту от `0` и `false`.
- Для скалярного GraphID ответ содержит `graphId` или `graphIdText`. В объектах и путях ID всегда текстовые. Путь `path` хранит `nodeIds` и `edgeIds` в порядке обхода. Для каждого ребра массив `directions` указывает направление шага относительно ребра. `FORWARD` означает движение от источника к цели, `REVERSE` — от цели к источнику. При `UNKNOWN` или отсутствии массива у старого сервера направление неизвестно.
- У `node` и `edge` свойства лежат в `properties.values`. `fragmentId` указывает на собственный фрагмент. `memberOfId` сообщает конкретное прямое включение из текущего сопоставления. У ребра есть также `fromId` и `toId`.
- У `fragment` есть `ownerId`. В зависимости от шаблона доступны `depth`, `parentId` и `matchedMemberId`. Полный запрос `FROM METAGRAPH AS x RETURN x` возвращает прямой состав в `memberIds` и признак `rows.completeMetagraph`. Для обычного чтения состава используйте [MATCH MEMBER](fragments.md#прямой-состав).

Установите на клиенте достаточный предел приёма и дедлайн. При потере соединения после `WRITE` проверьте факт фиксации до повтора. Для чтения с реплики после своей записи используйте [позицию журнала](replication.md#гарантии-и-контроль-отставания).

[Коды ошибок](operations.md#диагностика) · [Совместимость типов](attribute-types.md)
