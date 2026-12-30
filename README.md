![MetagraphDB](docs/brand/header.png)

# MetagraphDB 6.0.0

MetagraphDB хранит графы внутри узлов и направленных рёбер. Например, на схеме магазина платёж соединяет сервис оплаты с банком. Внутри этого ребра можно хранить проверку карты и измерять её длительность. Банк остаётся одним узлом на обоих уровнях.

[Развернуть в Docker](#docker-compose) · [MDB Query 0.13](#mdb-query) · [Документация](docs/README.md) · [Что нового в 6.0.0](docs/release-6.0.0.md) · [English](README.en.md)

> **Обновляетесь с 5.x?** Сначала [проверьте восстановление из резервной копии](docs/upgrade-6.md). После первого построения индекса `UNIQUE` сервер 5.x не откроет каталог данных.

## Docker Compose

Docker Compose скачает `daniknik/metagraph_db:6.0.0` и `daniknik/metagraph_workspace:6.0.0` из Docker Hub. На хосте Linux x86-64 понадобятся Docker Engine с Compose v2, curl, sh и OpenSSL 1.1.1 или новее. Для первой установки скачайте два файла из одной закреплённой ревизии. База начнёт работу с пустым графом в постоянном томе.

```sh
mkdir -m 700 metagraphdb && cd metagraphdb &&
mkdir deploy &&
base=https://raw.githubusercontent.com/MetagraphDB/metagraphdb/0786a8281d94b58f6abd8144b13ef1ea8acdb3c6 &&
curl -fsSL "$base/compose.yaml" -o compose.yaml &&
curl -fsSL "$base/deploy/init.sh" -o deploy/init.sh &&
docker compose pull &&
sh deploy/init.sh &&
docker compose up -d --wait &&
docker compose ps
```

1. Откройте [Workspace](http://localhost:3000/?lang=ru) на хосте сервера или через SSH-туннель. Выберите **Войти…** для `metagraphdb:8000`. Оставьте TLS включённым.
2. Войдите как `admin` в домен `public` с паролем из `.metagraphdb/admin-password`. Сохраните его в менеджере паролей. Для приложения заведите [отдельную учётную запись](docs/domain-rules.md).
3. В редакторе выполните `SHOW CURRENT USER`. Ожидается `admin`. Затем выполните следующий запрос через **Ctrl+Enter**.

```text
FROM NODE AS n RETURN COUNT(*) AS nodes
```

На новом томе вы получите `nodes = 0`. Для повторного запуска используйте `docker compose up -d`. Повторно создавать ключи не нужно. Команда `docker compose down -v` удалит данные.

Сервер принимает gRPC внутри сети Docker. Workspace доступен по HTTP только на `127.0.0.1:3000`. Перед внешним доступом настройте HTTPS и контроль доступа. См. [подключение и обслуживание](docs/getting-started.md) и [резервное копирование](docs/operations.md#резервная-копия-и-восстановление).

## MDB Query

Круглые скобки обозначают узел, квадратные обозначают ребро. Оператор `>>` выбирает содержимое, а `<<` находит владельцев. Например, запрос возвращает вложенные операции для каждого платежа.

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

Если платежей нет, результат пуст. В [модели платежа](docs/payment.md) проверка карты занимает 41 мс из 84 мс. Примеры с записью выполняйте в [отдельной базе](docs/getting-started.md#новая-база).

| Задача | Шаблон |
| --- | --- |
| Найти рёбра, в которые входит банк | `MATCH (bank) << [payment]` |
| Найти узлы на глубинах от 1 до 3 | `MATCH [payment] >>{1,3} (n) WITH DEPTH AS d` |
| Получить концы ребра | `MATCH (a)-[payment]->(b)` |

[Запись и перенос между уровнями](docs/nesting.md) · [Модель данных](docs/model.md) · [Workspace](docs/workspace.md)

## Запись, доступ и репликация

| Задача | Что проверить |
| --- | --- |
| [Загрузить данные по ключу](docs/property-keys.md) | `MERGE` ищет запись по ключу. `UNIQUE` защищает от дубликатов при конкурентной записи. Индекс может ускорить поиск по равенству в `WHERE`. |
| [Прочитать согласованные данные](docs/transactions.md) | Один запрос использует один снимок. Во время синхронизации журнала читатели видят предыдущий снимок. Сервер подтверждает запись после публикации всей группы. |
| [Выбрать реплику для чтения](docs/replication.md) | Репликация асинхронная. Чтобы дождаться записи, передайте `metagraph-min-position`. При включённом RBAC обращайтесь к ведущему серверу. |
| [Настроить права](docs/domain-rules.md) | Проверьте видимость объектов и право `EXPAND` на каждом владельце по пути. |
| [Подключить приложение](docs/grpc.md) | Вызовите `Metadata` и проверьте gRPC API v2 и MDB Query 0.13. Передавайте значения через [параметры](docs/query-parameters.md). |

[Справочник языка](docs/query.md) · [Типы узлов и рёбер](docs/query-types.md) · [11 примеров](docs/examples/README.md) · [Модели прикладных систем](docs/systems/README.md)

## Участие в проекте

[Как предложить изменение](CONTRIBUTING.md) · [Сообщить об ошибке](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Что нового в 6.0.0](docs/release-6.0.0.md) · [Apache 2.0](LICENSE)
