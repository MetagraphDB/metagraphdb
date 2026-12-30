FROM golang:1.22.9-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/main.go ./cmd/
COPY lib ./lib
COPY utils ./utils
COPY service ./service
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=secret,id=ca_bundle,target=/etc/ssl/certs/ca-certificates.crt \
    CGO_ENABLED=0 go build -trimpath -o /metagraphdb ./cmd

FROM alpine:3.22
WORKDIR /app
COPY --from=builder /metagraphdb /app/run/main
RUN mkdir -p /var/lib/metagraphdb && chown 65532:65532 /var/lib/metagraphdb
ENV MDB_SYSTEM_PEBBLE_DIRPATH=/var/lib/metagraphdb \
    MDB_SYSTEM_MACHINE_ID=1 \
    MDB_SYSTEM_PORT=8000
USER 65532:65532
EXPOSE 8000
ENTRYPOINT ["/app/run/main"]
