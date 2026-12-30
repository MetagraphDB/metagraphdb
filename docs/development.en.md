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

Branch pushes use the Coolify runner with the `self-hosted` and `coolify` labels. Pull requests, manual runs and publication use GitHub’s `ubuntu-latest`.

### Publishing to Docker Hub

1. Create public repositories `daniknik/metagraph_db` and `daniknik/metagraph_workspace`. Add a Docker Hub token with read and write permissions as the GitHub Actions repository secret `DOCKER_HUB_TOKEN`.
2. Keep the default branch protected. Update [VERSION](../VERSION) to `X.Y.Z` or `X.Y.Z-devN` and the defaults in `compose.yaml`. Pin the installation instructions to the reviewed Compose revision.
3. After successful tests on the protected default branch, a change to VERSION or the CI workflow triggers publication. Both Linux amd64 images build before the first push. CI skips existing tags and checks anonymous access to both manifests.

To retry after a partial upload, choose **Actions → CI → Run workflow** on the default branch. For local builds from a checkout, use the separate development tags with the command below.

```sh
docker compose -f compose.yaml -f compose.build.yaml build
```
