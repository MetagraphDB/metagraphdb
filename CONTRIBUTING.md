# Участие в MetagraphDB

[English](#english) · [Задачи на GitHub](https://github.com/MetagraphDB/metagraphdb/issues) · [Сборка и тесты](docs/development.md)

## Сообщить об ошибке или предложить функцию

В [новой задаче](https://github.com/MetagraphDB/metagraphdb/issues/new) укажите версию MetagraphDB, способ запуска и шаги для воспроизведения. Приложите минимальный набор вымышленных данных, запрос, ожидаемый и фактический результат. Удалите пароли, токены и персональные данные из примеров и журналов.

Для новой функции опишите задачу. Какой запрос вы хотели бы написать? Какой ответ ожидаете?

## Предложить изменение

Создайте ветку от актуальной `main` в своей копии репозитория. Если меняете поведение сервера, добавьте тест и обновите пример в документации. Проверьте изменения [локально](#проверка--local-checks).

Откройте [pull request](https://github.com/MetagraphDB/metagraphdb/compare) в `MetagraphDB/metagraphdb`, выберите целевую ветку `main`. Опишите, что изменилось и как это проверить. Если есть связанная задача, добавьте ссылку.

## English

[Report an issue](https://github.com/MetagraphDB/metagraphdb/issues/new) with your MetagraphDB version, how you started it, steps to reproduce the problem, minimal sample data, the query, and the expected and actual results. Remove credentials and private data from logs and examples.

For a feature request, describe the task. What query would you like to write? What should it return?

Create a branch from the latest `main` in your fork. If you change server behavior, add a test and update the documentation example. Run the checks below. Open a [pull request](https://github.com/MetagraphDB/metagraphdb/compare) against `MetagraphDB/metagraphdb:main`. Explain what changed, how to verify it and which issue it addresses.

## Проверка / Local checks

Из корня репозитория с Go 1.22.9 и Node.js 22 / From the repository root with Go 1.22.9 and Node.js 22

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
go vet ./...
go test ./...
node --test cmd/workspace/*.test.js
```
