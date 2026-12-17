FROM golang:1.22.7-alpine

ENV MDB_SYSTEM_PEBBLE_DIRPATH=/var/lib/metagraphdb
ENV MDB_SYSTEM_MACHINE_ID=1
ENV MDB_SYSTEM_PORT=8000


WORKDIR /app

COPY go.sum .
COPY go.mod .
RUN go mod download

COPY . .
RUN go build -o run/main cmd/main.go

ENTRYPOINT ["run/main"]
CMD ["run/main"]
