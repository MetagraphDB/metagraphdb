![MetagraphDB](docs/brand/header.png)

# Описывайте мир таким, какой он есть

MetagraphDB — открытая метаграфовая СУБД общего назначения. **Узел и направленное ребро могут содержать собственный граф** — [фрагмент](docs/model.md). Фрагменты могут вкладываться друг в друга и иметь общие узлы и рёбра.

[Запустить демо](#быстрый-старт) · [MDB Query](#mdb-query) · [Документация](docs/README.md) · [Модели](docs/systems/README.md) · [English](README.en.md)

## Два пути от API до банка

<p align="center">
  <img src="docs/brand/shop.png" width="560" alt="Один путь ведёт от API через «Заказы» и «Оплату» в банк. Второй проходит через очередь и базу данных внутри «Заказов», затем по ребру «аудит» к «Проверке» внутри платежа и в тот же банк. Склад общий для магазина и заказов.">
</p>

API передаёт данные прямо в очередь внутри узла **«Заказы»**. Ребро **«аудит»** связывает базу заказов с сервисом проверки карты внутри ребра **«платёж»**. Оба пути сходятся в одном узле **«Банк»**.

## Workspace

Откройте [демобазу](#быстрый-старт) в [Workspace](docs/workspace.md) и выполните `FROM METAGRAPH AS x RETURN x`. Нажмите **Пересечения**, чтобы увидеть, как «Склад» входит и в «Магазин», и в «Заказы». В меню **Вид графа** можно переключаться между прямоугольниками и круглыми пузырями.

Откройте подключения и домены в разных вкладках. В контекстном меню подключения включите **Только чтение**. На защищённых вкладках появится замок. Чтобы построить граф по части результата, отметьте нужные строки в таблице.

![В Workspace открыт граф магазина. У заказов и платежа раскрыты фрагменты. Склад и банк показаны по одному разу.](docs/workspace.png)

## MDB Query

**Поиск путей.** Один `MATCH` находит оба пути по направленным рёбрам, в том числе через границы фрагментов.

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

**Сколько времени заняла проверка карты?**

```text
FROM EDGE AS payment
WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step
  IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation,
       step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

[В какие фрагменты входит банк?](docs/payment.md#принадлежность-банка) · [Справочник MDB Query](docs/query.md) · [Состав и вложенность](docs/fragments.md) · [11 коротких примеров](docs/examples/README.md)

## Быстрый старт

Понадобятся Git и Go 1.22.9. В первом терминале запустите сервер с [готовым графом магазина](cmd/workspace/demo/demo.mdb).

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo
```

Во втором терминале из каталога `metagraphdb` запустите Workspace.

```bash
go run ./cmd/workspace -connection localhost:8011
```

Откройте [localhost:3000](http://localhost:3000/?lang=ru). Выполняйте [запросы](#mdb-query) по одному через `Ctrl+Enter`. При перезапуске демосервера граф возвращается в исходное состояние.

[Своя база](docs/getting-started.md) · [Docker](docs/getting-started.md#docker) · [Настройка сервера](docs/configuration.md)

## Возможности

[Типы узлов и рёбер](docs/query-types.md) задают требования к свойствам. [Домены и роли](docs/domain-rbac.md) определяют, кто может видеть и изменять данные.

Блок [`WRITE`](docs/write.md) объединяет изменения в одну [транзакцию](docs/transactions.md). Сервер хранит данные в [Pebble](docs/operations.md) и поддерживает [асинхронную репликацию](docs/replication.md).

Приложения выполняют те же запросы, что и Workspace, через [gRPC API v2](docs/grpc.md). Значения можно передавать как [параметры](docs/query-parameters.md).

## Что можно построить на MetagraphDB?

Вот несколько примеров. В [каталоге моделей](docs/systems/README.md) для каждого есть схема, данные и запросы.

[Мастер-данные](docs/systems/mdm.md) · [Управление доступом](docs/systems/access.md) · [Графы знаний для ИИ](docs/systems/knowledge.md) · [Релизы](docs/systems/release.md) · [Миграции птиц](docs/systems/biology.md) · [Социальные сети](docs/systems/social.md) · [Цифровые двойники сетей связи](docs/systems/twin.md)

## Участие в проекте

[Как предложить изменение](CONTRIBUTING.md) · [Сообщить об ошибке](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Что нового в 5.6.1](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
