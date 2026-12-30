# Разработка и проверка

[Содержание](README.md) · [English](development.en.md)

Для сервера и Workspace используйте Go из [go.mod](../go.mod). Для тестов модели визуализации нужен Node.js с поддержкой `node:test`.

Для развёртывания используйте [Docker Compose](getting-started.md). Команды ниже предназначены для разработки и тестирования.

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
go vet ./...
go test ./...
node --test cmd/workspace/*.test.js
```

Для проверки конкурентной записи выполните `go test -race ./...`. Тесты транзакций охватывают обе раскладки Pebble, откат, каскады и пересекающиеся записи. В режиме `-race` обычная матрица ограничена 1024 строками. Для теста на 4096 строк добавьте `-tags=stress`.

После изменения [схемы gRPC](../service/metadb/pb/metadb.proto) выполните `bash genschema.sh`. Для генерации кода нужны `protoc`, `protoc-gen-go` и `protoc-gen-go-grpc`.

## GitHub Actions

При отправке изменений в ветку и при проверке pull request [CI](../.github/workflows/ci.yml) проверяет форматирование, запускает `go vet`, собирает сервер и Workspace, выполняет тесты Go с детектором гонок и тесты JavaScript. Файл покрытия `coverage.out` доступен в результатах запуска семь дней.

Для отправок в ветки используется раннер Coolify с метками `self-hosted` и `coolify`. Для pull request, ручного запуска и публикации используется `ubuntu-latest` в GitHub.

### Публикация в Docker Hub

1. Создайте публичные репозитории `daniknik/metagraph_db` и `daniknik/metagraph_workspace`. Сохраните токен Docker Hub с правами чтения и записи в секрете репозитория GitHub Actions `DOCKER_HUB_TOKEN`.
2. Включите защиту основной ветки. Укажите версию `X.Y.Z` или `X.Y.Z-devN` в [VERSION](../VERSION) и значениях по умолчанию в `compose.yaml`. В инструкции по установке закрепите проверенную ревизию Compose.
3. При изменении VERSION или файла CI в защищённой основной ветке после тестов запускается публикация. CI собирает оба образа Linux amd64 до первой отправки, пропускает существующие теги и проверяет анонимный доступ к обоим манифестам.

Для повторной попытки после частичной публикации выберите **Actions → CI → Run workflow** и основную ветку. Для локальной сборки из репозитория используйте отдельные теги разработки.

```sh
docker compose -f compose.yaml -f compose.build.yaml build
```
