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

Visit [localhost:3000](http://localhost:3000). The shop graph is preloaded. Paste one query at a time into the editor and press Ctrl+Enter. Both payment queries are read-only. To reset the data, stop the demo server with Ctrl+C and start it again. Reloading the browser keeps your changes.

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

[Выберите модель](../README.md#что-можно-построить-на-metagraphdb) или [короткий пример](examples/README.md). Их можно выполнять в той же демобазе. Для каждого примера выполните блок `WRITE` один раз. При повторной записи появятся новые объекты и число строк в ответе может измениться.

[Pick a model](../README.en.md#what-can-you-build-with-metagraphdb) or [try a short example](examples/README.md#english) in the same demo database. Run each example’s `WRITE` block only once. Repeating it creates more objects and can change the number of rows returned.
