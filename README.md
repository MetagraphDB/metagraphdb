![MetagraphDB](docs/brand/header.png)

# Описывайте мир таким, какой он есть

MetagraphDB — открытая метаграфовая СУБД общего назначения. **Узел и направленное ребро могут содержать собственный граф** — [фрагмент](docs/model.md). Фрагменты могут вкладываться друг в друга и иметь общие узлы и рёбра.

[Запустить демо](#быстрый-старт) · [MDB Query](#mdb-query) · [Документация](docs/README.md) · [Модели](docs/systems/README.md) · [English](README.en.md)

## Что происходит внутри платежа?

<p align="center">
  <img src="docs/brand/shop.png" width="620" alt="Фрагмент магазина. Узел «Заказы» содержит очередь и базу заказов, которая обращается к общему складу. Ребро «платёж» длительностью 84 мс содержит вызов «проверка» длительностью 41 мс. Оба вызова ведут в один банк.">
</p>

В граф магазина вложены два фрагмента. В узле **«Заказы»** база заказов сверяет данные с тем же складом, к которому обращается каталог. Внутри ребра **«платёж»** сервис проверки карты вызывает тот же банк, что и сервис оплаты.

## Workspace

Откройте [демобазу](#быстрый-старт) в [Workspace](docs/workspace.md) и выполните `FROM METAGRAPH AS x RETURN x`. Раскройте «Магазин», затем «Заказы» и «платёж». Сплошной контур показывает фрагмент узла, пунктирный — фрагмент ребра.

![В Workspace открыт граф магазина. У заказов и платежа раскрыты фрагменты. Склад и банк показаны по одному разу.](docs/workspace.png)

## MDB Query

**Сколько времени заняла проверка карты?** Найдём платёж и выберем рёбра из его фрагмента.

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

**В какие фрагменты входит банк?** Начнём с общего узла и найдём владельцев обоих фрагментов.

```text
FROM NODE AS bank
WHERE bank.name = 'Банк'
MATCH FRAGMENT f CONTAINING bank DIRECTLY
RETURN f._owner AS owner,
       bank._id AS bank_id
```

В двух строках совпадает `bank_id`. В столбце `owner` указаны разные объекты — узел «Магазин» и ребро «платёж».

[Справочник MDB Query](docs/query.md) · [Состав и вложенность](docs/fragments.md) · [11 коротких примеров](docs/examples/README.md)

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

Откройте [localhost:3000](http://localhost:3000). Выполняйте [запросы](#mdb-query) по одному через `Ctrl+Enter`. При перезапуске демосервера граф возвращается в исходное состояние.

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
