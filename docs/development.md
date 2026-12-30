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

При отправке изменений в любую ветку репозитория и при ручном запуске сборка и тесты выполняются на раннере Coolify с метками `self-hosted` и `coolify`. Проверки по событию `pull_request` и публикация в Docker Hub выполняются на `ubuntu-latest` в GitHub. Для ветки этого же репозитория с открытым pull request могут запуститься обе проверки.

### Публикация в Docker Hub

Защитите основную ветку и добавьте в GitHub Actions секрет `DOCKER_HUB_TOKEN` с правом записи в `daniknik/metagraph_db`. Для выпуска измените [VERSION](../VERSION) в формате `X.Y.Z` или `X.Y.Z-devN`. После успешных проверок в защищённой основной ветке CI публикует образ с тегом из файла. Первое создание ветки пропускает публикацию.

Для повторного запуска выберите **Actions → CI → Run workflow** и основную ветку. Если тег уже существует, CI оставляет его без изменений.
