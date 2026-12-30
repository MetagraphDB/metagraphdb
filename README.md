![MetagraphDB](docs/brand/header.png)

# MetagraphDB 6.0.0

MetagraphDB хранит графы внутри узлов и направленных рёбер. Например, на схеме магазина платёж соединяет сервис оплаты с банком. Внутри этого ребра можно хранить проверку карты и измерять её длительность. Банк остаётся одним узлом на обоих уровнях.

[Быстрый старт](#быстрый-старт) · [MDB Query 0.13](#mdb-query) · [Документация](docs/README.md) · [Что нового в 6.0.0](docs/release-6.0.0.md) · [English](README.en.md)

> **Обновляетесь с 5.x?** Сначала [проверьте восстановление из резервной копии](docs/upgrade-6.md). После первого построения индекса `UNIQUE` сервер 5.x не откроет каталог данных.

## Быстрый старт

Понадобятся Git и Go 1.22.9. В первом терминале запустите сервер с [готовым графом магазина](cmd/workspace/demo/demo.mdb).

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo
```

Во втором терминале из каталога `metagraphdb` запустите Workspace.

```bash
go run ./cmd/workspace -connection 127.0.0.1:8011
```

Откройте [localhost:3000](http://localhost:3000/?lang=ru). Выполняйте [запросы](#mdb-query) по одному через `Ctrl+Enter`. При перезапуске демосервера граф возвращается в исходное состояние.

[Своя база](docs/getting-started.md) · [Docker](docs/getting-started.md#docker) · [Настройка сервера](docs/configuration.md)

## MDB Query

Выполните запросы в базе магазина. Круглые скобки обозначают узел, квадратные обозначают ребро.

| Что найти | Шаблон | Как читать |
| --- | --- | --- |
| Содержимое | `[payment] >> [step]` | Ребро внутри платежа |
| Владельцев | `(bank) << [payment]` | Рёбра, в которые входит банк |
| Соседей | `(a)-[e]->(b)` | Связь между двумя узлами |

### Что внутри платежа

**Сколько времени заняла проверка карты?**

```text
FROM EDGE AS payment
WHERE payment.name = 'платёж'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

### Какому ребру принадлежит банк

```text
FROM NODE AS bank WHERE bank.name = 'Банк'
MATCH (bank) << [payment]
RETURN payment.name AS operation
```

В результате одна строка, `operation = платёж`. Замените `[payment]` на `(payment)`, чтобы увидеть владельца-узел «Магазин». Банк также служит концом ребра. Связь с банком и включение банка в состав платежа задаются независимо.

### Два пути от API до банка

<p align="center">
  <img src="docs/brand/shop.png" width="560" alt="Один путь ведёт от API через «Заказы» и «Оплату» в банк. Второй проходит через очередь и базу данных внутри «Заказов», затем по ребру «аудит» к «Проверке» внутри платежа и в тот же банк. Склад общий для магазина и заказов.">
</p>

Поиск по направленным рёбрам находит оба пути, включая переход по ребру «аудит» из базы заказов к проверке внутри платежа.

```text
FROM NODE AS api WHERE api.name = 'API'
MATCH p = ACYCLIC (api)-->{1,4}(bank)
WHERE bank.name = 'Банк'
RETURN LENGTH(p) AS hops,
       MAP(id IN NODES(p) | NODE(id).name) AS route
ORDER BY hops
```

| hops | route |
| ---: | --- |
| 3 | API → Заказы → Оплата → Банк |
| 4 | API → Очередь → Заказы БД → Проверка → Банк |

## Как создать вложенное ребро

Выполните этот блок один раз в учебной базе. У доставки будет собственный этап упаковки. Внутри этапа создайте событие `Packed`.

```text
WRITE {
  CREATE NODE AS store SET name = 'Warehouse';
  CREATE NODE AS buyer SET name = 'Buyer';
  CREATE EDGE FROM store TO buyer AS delivery SET name = 'Delivery';
  CREATE EDGE FROM store TO buyer IN delivery AS pack SET name = 'Pack';
  CREATE NODE IN pack AS event SET name = 'Packed';
  RETURN event._id AS eventId
}
```

Сохраните `eventId`. Следующий запрос поднимается от события к владельцам на один или два уровня.

```text
FROM NODE AS event WHERE event.name = 'Packed'
MATCH (event) <<{1,2} [owner] WITH DEPTH AS d
RETURN owner.name AS operation, d AS depth
ORDER BY depth
```

| operation | depth |
| --- | ---: |
| Pack | 1 |
| Delivery | 2 |

Пройдите [урок по переносу между уровнями](docs/nesting.md) в отдельной пустой базе. Для сравнения составов и подсчёта разных путей к одному внутреннему графу используйте [фрагменты](docs/fragments.md).

## Workspace

Откройте [демобазу](#быстрый-старт) в [Workspace](docs/workspace.md) и выполните `FROM METAGRAPH AS x RETURN x`. Нажмите **Пересечения**, чтобы увидеть, как «Склад» входит и в «Магазин», и в «Заказы». В меню **Вид графа** можно переключаться между прямоугольниками и круглыми пузырями.

Откройте подключения и домены в разных вкладках. В контекстном меню подключения включите **Только чтение**. На защищённых вкладках появится замок. Чтобы построить граф по части результата, отметьте нужные строки в таблице.

![В Workspace открыт граф магазина. У заказов и платежа раскрыты фрагменты. Склад и банк показаны по одному разу.](docs/workspace.png)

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
