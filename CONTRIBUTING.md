# Участие в MetagraphDB

[Задачи на GitHub](https://github.com/MetagraphDB/metagraphdb/issues) · [Сборка и тесты](docs/development.md) · [English](CONTRIBUTING.en.md)

## Сообщить об ошибке или предложить функцию

В [новой задаче](https://github.com/MetagraphDB/metagraphdb/issues/new) укажите версию MetagraphDB, способ запуска и шаги для воспроизведения. Приложите минимальный набор вымышленных данных, запрос, ожидаемый и фактический результат. Удалите пароли, токены и персональные данные из примеров и журналов.

Для новой функции опишите задачу. Какой запрос вы хотели бы написать? Какой ответ ожидаете?

## Предложить изменение

Создайте ветку от актуальной `main` в своей копии репозитория. Если меняете поведение сервера, добавьте тест и обновите пример в документации. Проверьте изменения [локально](#проверка).

Откройте [pull request](https://github.com/MetagraphDB/metagraphdb/compare) в `MetagraphDB/metagraphdb`, выберите целевую ветку `main`. Опишите, что изменилось и как это проверить. Если есть связанная задача, добавьте ссылку.

## Проверка

Из корня репозитория с Go 1.22.9 и Node.js 22

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
go vet ./...
go test ./...
node --test cmd/workspace/*.test.js
```
