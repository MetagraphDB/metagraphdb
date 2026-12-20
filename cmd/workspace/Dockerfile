FROM golang:1.22.9-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
COPY lib/config ./lib/config
COPY lib/db/graphid ./lib/db/graphid
COPY lib/query ./lib/query
COPY lib/scalar ./lib/scalar
COPY service/metadb/pb ./service/metadb/pb
COPY service/metadb/queryinput ./service/metadb/queryinput
COPY cmd/workspace ./cmd/workspace
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=secret,id=ca_bundle,target=/etc/ssl/certs/ca-certificates.crt \
    CGO_ENABLED=0 go build -trimpath -o /workspace ./cmd/workspace

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /workspace /workspace
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/workspace", "-host", "0.0.0.0"]
