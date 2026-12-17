# Платёж и вызов банка

[MetagraphDB](../README.md) · [English](#english) · [Примеры / Examples](examples/README.md)

## Запуск

Понадобятся Git и Go 1.22.9. Склонируйте репозиторий и запустите демосервер. Если у вас уже есть исходники, выполните только последнюю команду из корня проекта.

```bash
git clone https://github.com/MetagraphDB/metagraphdb.git
cd metagraphdb
go run ./cmd/workspace/demo
```

Во втором терминале перейдите в каталог `metagraphdb` и запустите Workspace.

```bash
go run ./cmd/workspace -connection localhost:8011
```

Откройте [localhost:3000](http://localhost:3000). Граф магазина уже загружен. Вставляйте запросы в редактор по одному и нажимайте Ctrl+Enter. Для этого примера запись не нужна.

Демосервер хранит данные во временном каталоге. Чтобы начать заново, остановите его в первом терминале с помощью Ctrl+C и запустите снова. Обновление страницы в браузере данные сохраняет.

## English

Install Git and Go 1.22.9. Run the [first command block](#запуск) in one terminal. If you already have the source, run only the last command from the repository root. In another terminal, open the same directory and run the second block.

Visit [localhost:3000](http://localhost:3000). The shop graph is preloaded. Paste one query at a time into the editor and press Ctrl+Enter. All queries on this page are read-only. To reset the data, stop the demo server with Ctrl+C and start it again. Reloading the browser keeps your changes.

## От API до банка / From the API to the bank

В демобазе есть два пути от API до банка. Запрос ищет [пути без повторения узлов](query-paths.md#acyclic) длиной до четырёх рёбер. `NODES(p)` возвращает идентификаторы узлов в порядке обхода, а `MAP` заменяет их именами.

The demo has two paths from the API to the bank. This query finds paths of up to four directed edges without revisiting a node. `NODES(p)` returns node IDs in traversal order. `MAP` looks up their names.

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

**Как путь пересекает границы фрагментов.** Ребро «передача» ведёт от API магазина к очереди внутри узла «Заказы». Из очереди ребро «запись» ведёт в базу заказов. Ребро «аудит» связывает эту базу с сервисом «Проверка» внутри ребра «платёж». Сервис обращается к тому же банку, что и «Оплата».

В [демоданных](../cmd/workspace/demo/demo.mdb) ребро «аудит» создано между узлами разных фрагментов. Само ребро не входит ни в один из них. Обычный обход находит оба пути. Если ограничить поиск прямыми участниками фрагмента «Магазин» с помощью [`IN FRAGMENT`](fragments.md#поиск-внутри-фрагмента), останется только путь через «Заказы» и «Оплату».

**How the path crosses fragments.** The API sends data directly to the queue inside Orders. The queue writes to the orders database. The audit edge links that database to the verification service inside the payment edge. Verification and Billing call the same bank.

In the [demo data](../cmd/workspace/demo/demo.mdb), the audit edge connects nodes in different fragments and belongs to neither. A regular traversal finds both paths. Restrict the search to the direct members of the shop fragment with [`IN FRAGMENT`](fragments.md#поиск-внутри-фрагмента) and only the path through Orders and Billing remains.

## Внутри ребра / Inside the edge

В Workspace выполните запрос «Вся структура». Раскройте узел «Магазин» и ребро «платёж» между «Оплатой» и «Банком». Внутри появится связь от сервиса «Проверка» к банку.

Run «Вся структура» in Workspace. Expand the shop node («Магазин») and the payment edge («платёж»). The verification service («Проверка») calls the bank («Банк»).

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

`payment._fragment` содержит идентификатор графа платежа. `MATCH MEMBER EDGE` выбирает входящие в него рёбра. Задержки взяты из [демоданных](../cmd/workspace/demo/demo.mdb).

`payment._fragment` identifies the payment graph. `MATCH MEMBER EDGE` selects its edges. The latency values come from the [sample data](../cmd/workspace/demo/demo.mdb).

## Reverse

В какие графы входит банк? / Which graphs contain the bank?

```text
FROM NODE AS bank WHERE bank.name = 'Банк'
MATCH FRAGMENT f CONTAINING bank DIRECTLY
RETURN f._owner AS owner, bank._id AS bank_id
```

В двух строках совпадает `bank_id`, а `owner` различается. В одном случае граф принадлежит узлу магазина, в другом — ребру платежа.

Both rows have the same `bank_id`. The two owners are the shop node and the payment edge.

## Что попробовать дальше / Next steps

[Выберите модель](systems/README.md) или [короткий пример](examples/README.md). Их можно выполнять в той же демобазе. Для каждого примера выполните блок `WRITE` один раз. При повторной записи появятся новые объекты и число строк в ответе может измениться.

[Pick a model](systems/README.en.md) or [try a short example](examples/README.md#english) in the same demo database. Run each example’s `WRITE` block only once. Repeating it creates more objects and can change the number of rows returned.
