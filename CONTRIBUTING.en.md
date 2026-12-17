# Contributing to MetagraphDB

[GitHub issues](https://github.com/MetagraphDB/metagraphdb/issues) · [Build and test](docs/development.en.md) · [Русский](CONTRIBUTING.md)

## Report a bug or request a feature

[Report an issue](https://github.com/MetagraphDB/metagraphdb/issues/new) with your MetagraphDB version, how you started it, steps to reproduce the problem, minimal sample data, the query, and the expected and actual results. Remove credentials and private data from logs and examples.

For a feature request, describe the task. What query would you like to write? What should it return?

## Propose a change

Create a branch from the latest `main` in your fork. If you change server behavior, add a test and update the documentation example. Run the [local checks](#local-checks). Open a [pull request](https://github.com/MetagraphDB/metagraphdb/compare) against `MetagraphDB/metagraphdb:main`. Explain what changed, how to verify it and which issue it addresses.

## Local checks

Run these commands from the project root with Go 1.22.9 and Node.js 22.

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
go vet ./...
go test ./...
node --test cmd/workspace/*.test.js
```
