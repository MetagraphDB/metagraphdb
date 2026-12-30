# Development and testing

[Contents](README.en.md) · [Русский](development.md)

Use the Go version in [go.mod](../go.mod) to build the server and Workspace. The visualization tests require Node.js with `node:test`.

For deployment use [Docker Compose](getting-started.en.md). The following commands are for development and testing.

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
go vet ./...
go test ./...
node --test cmd/workspace/*.test.js
```

Run `go test -race ./...` to check concurrent writes. Transaction tests cover both Pebble layouts, rollback, cascades and overlapping writes. With `-race`, the regular matrix stops at 1,024 rows. Add `-tags=stress` for 4,096 rows.

After changing the [gRPC schema](../service/metadb/pb/metadb.proto), run `bash genschema.sh`. Install `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc` first.

## GitHub Actions

On branch pushes and pull requests, [CI](../.github/workflows/ci.yml) checks formatting, runs `go vet`, builds both binaries and runs JavaScript tests and Go tests with race detection. Download `coverage.out` from the run for seven days.

Pushes and manual runs use the Coolify runner with the `self-hosted` and `coolify` labels. Pull requests and Docker Hub publishing use GitHub’s `ubuntu-latest`. Both checks can run for a branch in the repository with an open pull request.

### Publishing to Docker Hub

Protect the default branch and configure a GitHub Actions secret `DOCKER_HUB_TOKEN` with write access to `daniknik/metagraph_db`. For a release, change [VERSION](../VERSION) to `X.Y.Z` or `X.Y.Z-devN`. After successful checks on the protected default branch, CI publishes the image with that tag. Branch creation skips publication.

To retry, choose **Actions → CI → Run workflow** and the default branch. CI leaves existing tags untouched.
