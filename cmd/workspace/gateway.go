package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	grpcmeta "google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/config"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
	"metagraph-db/service/metadb/queryinput"
)

var errAddress = errors.New("Укажите адрес MetagraphDB в формате host:port или grpc://host:port без пароля и пути")

// Only accept a TCP endpoint. Do not pass resolver URIs or credentials to gRPC.
func parseConnection(raw string) (string, error) {
	address := strings.TrimPrefix(strings.TrimSpace(raw), "grpc://")
	host, port, err := net.SplitHostPort(address)
	if err != nil || len(host) == 0 || len(host) > 253 {
		return "", errAddress
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", errAddress
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", errAddress
		}
		host = ip.String()
	} else {
		if strings.HasPrefix(address, "[") {
			return "", errAddress
		}
		for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return "", errAddress
			}
			for _, ch := range label {
				if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
					return "", errAddress
				}
			}
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(int(n))), nil
}

// readQuery accepts the original plain query and the protobuf JSON envelope
// used for typed parameters. Always compile the exact request being forwarded.
func readQuery(w http.ResponseWriter, r *http.Request, forceReadOnly bool) (*pb.QueryRequest, string) {
	readOnly := forceReadOnly
	switch r.Header.Get("X-MDB-Read-Only") {
	case "true":
		readOnly = true
	case "", "false":
	default:
		http.Error(w, "Некорректный режим подключения", http.StatusBadRequest)
		return nil, ""
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	limit := int64(query.MAX_TEXT_BYTES)
	if media == "application/json" {
		// A protobuf JSON batch is larger than the corresponding binary request.
		limit = 8 * config.DefaultGRPCRequestBytes
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		http.Error(w, "Превышен допустимый размер HTTP-запроса", http.StatusRequestEntityTooLarge)
		return nil, ""
	}
	req := &pb.QueryRequest{}
	if media == "application/json" {
		if err := protojson.Unmarshal(body, req); err != nil {
			http.Error(w, "Некорректные параметры JSON. "+err.Error(), http.StatusBadRequest)
			return nil, ""
		}
	} else {
		req.Text = string(body)
	}
	req.GraphIdFormat = pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT
	size := proto.Size(req)
	if err := query.CheckWriteRequestSize(req.Text, size); err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return nil, ""
	}
	inputs, err := queryinput.Decode(req, size, config.QueryLimits{}.Effective())
	if err != nil {
		http.Error(w, status.Convert(err).Message(), http.StatusBadRequest)
		return nil, ""
	}
	if tokens, ok, err := query.SecurityTokens(req.Text); ok {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return nil, ""
		}
		// Session creation/revocation does not modify the catalog or graph.
		op := strings.ToLower(tokens[0])
		mutation := op != "show" && op != "explain" && op != "login" && op != "logout"
		if readOnly && mutation {
			http.Error(w, "Только чтение", http.StatusForbidden)
			return nil, ""
		}
		if r.Header.Get("X-MDB-Authorization") == "" {
			http.Error(w, "Для управления доступом войдите в базу", http.StatusUnauthorized)
			return nil, ""
		}
		if mutation {
			return req, `{"serverPlan":true}`
		}
		return req, ""
	}
	cmd, err := query.ParseCatalog(req.Text, inputs.Limits)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, ""
	}
	if cmd != nil {
		if cmd.Writes() {
			if readOnly {
				http.Error(w, "Включён режим «Только чтение».", http.StatusForbidden)
				return nil, ""
			}
			return req, `{"serverPlan":true}`
		}
		return req, ""
	}
	plan, err := query.CompileRequest(req.Text, inputs)
	// Stored names need the server's catalog. Only a top-level WRITE can
	// mutate data in a statement that reached the expression compiler.
	if pending, write := query.PendingCatalog(req.Text, err); pending {
		if !write {
			return req, ""
		}
		if readOnly {
			http.Error(w, "Включён режим «Только чтение».", http.StatusForbidden)
			return nil, ""
		}
		return req, `{"serverPlan":true}`
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, ""
	}
	if plan.IsExplain() {
		return req, ""
	}
	if readOnly && plan.Write() != nil {
		http.Error(w, "Включён режим «Только чтение». Запрос не отправлен в базу.", http.StatusForbidden)
		return nil, ""
	}
	if plan.Write() == nil {
		return req, ""
	}
	return req, writeSummary(plan.Write())
}

// Count explicit operations in a successful plan. Cascaded effects and
// no-op updates cannot be inferred from the number of returned rows.
func writeSummary(plan *query.WritePlan) string {
	counts := make(map[string]int)
	rows := plan.RowCount()
	for _, step := range plan.Steps() {
		if step.Op == query.WRITE_BIND {
			continue
		}
		counts[step.Op.String()] += rows
		if n := len(step.MemberIDs()); n > 0 {
			counts[query.WRITE_ADD_MEMBERSHIP.String()] += rows * n
		}
	}
	data, _ := json.Marshal(struct {
		Rows       int            `json:"rows"`
		Operations map[string]int `json:"operations"`
	}{rows, counts})
	return string(data)
}

func gateway(defaultTarget string, metadata, forceReadOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MDB-Browser") != "1" {
			http.Error(w, "Откройте Workspace", http.StatusForbidden)
			return
		}
		target := defaultTarget
		if raw := r.Header.Get("X-MDB-Connection"); raw != "" {
			var err error
			target, err = parseConnection(raw)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		timeout := 5 * time.Second
		var request *pb.QueryRequest
		var write string
		if !metadata {
			request, write = readQuery(w, r, forceReadOnly)
			if request == nil {
				return
			}
			timeout = 35 * time.Second
		}
		// Each request supplies its own target. Switching tabs cannot redirect
		// another user's queries, and arbitrary endpoints are never cached.
		auth, domain := r.Header.Get("X-MDB-Authorization"), r.Header.Get("X-MDB-Domain")
		// Authentication still defaults to TLS. Never retry a failed TLS
		// connection with a cleartext credential.
		useTLS := auth != "" || domain != ""
		switch r.Header.Get("X-MDB-TLS") {
		case "true":
			useTLS = true
		case "false":
			useTLS = false
		case "":
		default:
			http.Error(w, "Некорректный режим TLS", http.StatusBadRequest)
			return
		}
		var transport credentials.TransportCredentials = insecure.NewCredentials()
		if useTLS {
			host, _, _ := net.SplitHostPort(target)
			transport = credentials.NewTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		}
		conn, err := grpc.NewClient("passthrough:///"+target,
			grpc.WithDisableRetry(),
			grpc.WithTransportCredentials(transport),
			grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(config.DEFAULT_QUERY_RESULT_BYTES)),
		)
		if err != nil {
			http.Error(w, errAddress.Error(), http.StatusBadRequest)
			return
		}
		defer conn.Close()
		client := pb.NewMetagraphDBClient(conn)
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if auth != "" {
			ctx = grpcmeta.AppendToOutgoingContext(ctx, "authorization", auth)
		}
		if domain != "" {
			ctx = grpcmeta.AppendToOutgoingContext(ctx, "metagraph-domain", domain)
		}
		var result proto.Message
		if metadata {
			var trailers grpcmeta.MD
			result, err = client.Metadata(ctx, &pb.NoOp{}, grpc.Trailer(&trailers))
			if err == nil {
				for _, key := range []string{"role", "position", "ready", "epoch"} {
					if v := trailers.Get("metagraph-" + key); len(v) == 1 {
						w.Header().Set("X-MDB-"+key, v[0])
					}
				}
			}
		} else {
			result, err = client.Query(ctx, request)
		}
		if err != nil {
			if write != "" {
				switch status.Code(err) {
				case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.Unknown, codes.Internal, codes.DataLoss:
					http.Error(w, "Не удалось подтвердить результат записи. Проверьте данные перед повтором. "+status.Convert(err).Message(), http.StatusBadGateway)
					return
				}
			}
			switch status.Code(err) {
			case codes.Unauthenticated:
				http.Error(w, "Проверьте пользователя и пароль", http.StatusUnauthorized)
			case codes.PermissionDenied:
				if metadata {
					http.Error(w, "Нет доступа к домену. Проверьте домен и право USAGE.", http.StatusForbidden)
				} else {
					http.Error(w, "Нет доступа к операции в текущем домене.", http.StatusForbidden)
				}
			case codes.ResourceExhausted:
				message := "Превышен лимит сервера. Уменьшите выборку или добавьте LIMIT."
				for _, d := range status.Convert(err).Details() {
					if info, ok := d.(*errdetails.ErrorInfo); ok && info.Domain == "metagraph-db" {
						if info.Reason == "WORK_BUDGET" {
							message = "Исчерпан бюджет выполнения запроса."
						}
						message += " " + info.Reason + " " + info.Metadata["limit"]
					}
				}
				http.Error(w, message, http.StatusRequestEntityTooLarge)
			case codes.Unavailable, codes.Unimplemented:
				message := "MetagraphDB недоступна по адресу " + target + ". Проверьте адрес, порт и запуск сервера."
				cause := strings.ToLower(status.Convert(err).Message())
				switch {
				case strings.Contains(cause, "x509:"):
					message = "Сертификат TLS не прошёл проверку. Проверьте имя сервера, срок действия и доверенный центр сертификации."
				case strings.Contains(cause, "tls:") || strings.Contains(cause, "handshake"):
					message = "Не удалось установить TLS. Проверьте настройки сервера и порт."
				case strings.Contains(cause, "no such host") || strings.Contains(cause, "lookup "):
					message = "Не удалось определить адрес сервера. Проверьте имя хоста и DNS на стороне Workspace."
				}
				http.Error(w, message, http.StatusBadGateway)
			case codes.DeadlineExceeded:
				http.Error(w, "Истекло время ожидания ответа от "+target, http.StatusGatewayTimeout)
			default:
				http.Error(w, status.Convert(err).Message(), http.StatusBadRequest)
			}
			return
		}
		data, err := protojson.Marshal(result)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if write != "" {
			w.Header().Set("X-MDB-Write", write)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	}
}
