package workitems

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const cardBusinessBudget = 4 * time.Second

type cardRequestKey struct{}

func readOnlyCardTool(name string) bool {
	return name == "file_materialize" || name == "get_card" || name == "list_task_cards" || name == "task_card_get" || name == "task_card_list"
}
func cardTimeoutReply(readOnly, notCommitted bool) (*sdk.CallToolResult, map[string]any) {
	code, message := "task_card_outcome_unknown", "未收到任务卡写入回执，先核对现有结果；同一轮重试须沿用原请求键，不要重建或重复提交。"
	if readOnly {
		code, message = "task_card_timeout", "查询任务卡超时，可以重试。"
	} else if notCommitted {
		code, message = "task_card_timeout", "任务卡操作超时，未完成写入。"
	}
	payload := map[string]any{"error": map[string]string{"code": code, "message": message}}
	raw, _ := json.Marshal(payload)
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}}, StructuredContent: payload}, payload
}

func addCardTool(server *sdk.Server, spec *sdk.Tool, store service.WorkToolStore, op string, log *slog.Logger, budget time.Duration) {
	sdk.AddTool(server, spec, func(ctx context.Context, _ *sdk.CallToolRequest, args service.WorkArguments) (*sdk.CallToolResult, any, error) {
		scope, ok := ctx.Value(scopeKey{}).(service.WorkScope)
		if !ok {
			return nil, nil, errors.New("unauthenticated")
		}
		body, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		timing := new(service.TaskCardTiming)
		start := time.Now()
		out, err := store.WorkTool(service.WithTaskCardTiming(body, timing), scope, op, args)
		code := "ok"
		if err != nil {
			code = "dependency_unavailable"
			var public *service.Error
			if errors.As(err, &public) {
				code = public.Code
			}
			if errors.Is(body.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
				code = "task_card_timeout"
				if !readOnlyCardTool(op) && (!timing.TransactionObserved || timing.CommitStarted) {
					code = "task_card_outcome_unknown"
				}
			}
		}
		elapsed := time.Since(start)
		if log != nil && (elapsed >= 250*time.Millisecond || code != "ok" || op == "create_task") {
			id, _ := ctx.Value(cardRequestKey{}).(string)
			log.Info("Task card MCP business timing", "event", "mcp.task_card.business", "request_id", id, "operation", op, "outcome", code,
				"duration_ms", elapsed.Milliseconds(), "connection_ms", timing.Connection.Milliseconds(), "begin_ms", timing.Begin.Milliseconds(),
				"scope_lock_ms", timing.Scope.Milliseconds(), "card_lock_ms", timing.CardLock.Milliseconds(), "card_insert_ms", timing.CardInsert.Milliseconds(),
				"card_operation_ms", timing.CardOperation.Milliseconds(), "commit_ms", timing.Commit.Milliseconds())
		}
		if err == nil {
			return nil, withFileReference(op, out), nil
		}
		if code == "task_card_timeout" || code == "task_card_outcome_unknown" {
			reply, payload := cardTimeoutReply(readOnlyCardTool(op), code == "task_card_timeout")
			return reply, payload, nil
		}
		message := "任务卡服务暂不可用"
		var public *service.Error
		if errors.As(err, &public) {
			message = public.Message
		}
		return &sdk.CallToolResult{IsError: true}, map[string]any{"error": map[string]string{"code": code, "message": message}}, nil
	})
}

type cardJSONCall struct {
	Version string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	ID      json.RawMessage `json:"id"`
	Params  struct {
		Name string `json:"name"`
	} `json:"params"`
}
type cardHTTPReply struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (v *cardHTTPReply) Header() http.Header { return v.header }
func (v *cardHTTPReply) WriteHeader(status int) {
	if v.status == 0 {
		v.status = status
	}
}
func (v *cardHTTPReply) Write(p []byte) (int, error) {
	v.WriteHeader(http.StatusOK)
	return v.body.Write(p)
}

// Buffer only valid JSON-RPC tool calls: a stateless SDK may close a
// timed-out response without writing JSON. Initialization and notifications
// retain the transport's native status, headers and streaming behavior.
func cardHandler(server *sdk.Server, secret string, log *slog.Logger, budget time.Duration) http.Handler {
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := service.NewID()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Request-ID", id)
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		input := r.Header.Get(service.WorkInputHeader)
		caller, err := service.VerifyWorkTool(secret, "mcp-task-cards", input, token)
		if !bearer || err != nil || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", 401)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		ctx = context.WithValue(context.WithValue(ctx, scopeKey{}, service.WorkScope{Identity: caller, InputID: input}), cardRequestKey{}, id)
		r = r.WithContext(ctx)
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if r.Method != http.MethodPost {
			transport.ServeHTTP(w, r)
			return
		}
		content, err := io.ReadAll(r.Body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, "request too large", 413)
			} else {
				http.Error(w, "invalid request", 400)
			}
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(content))
		var call cardJSONCall
		if json.Unmarshal(content, &call) != nil || call.Version != "2.0" || call.Method != "tools/call" || len(call.ID) == 0 || string(call.ID) == "null" {
			// Leave SDK notifications, initialization and malformed requests unchanged.
			transport.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		reply := &cardHTTPReply{header: make(http.Header)}
		done := make(chan struct{})
		go func() {
			defer close(done)
			// net/http recovers panics in the serving goroutine, not in ours.
			defer func() {
				if recover() != nil {
					reply.status = 0
					reply.body.Reset()
				}
			}()
			transport.ServeHTTP(reply, r)
		}()
		outcome := "response"
		select {
		case <-done:
			if reply.status != 0 && (reply.status >= 300 || json.Valid(reply.body.Bytes())) {
				writeStart := time.Now()
				for k, values := range reply.header {
					for _, v := range values {
						w.Header().Add(k, v)
					}
				}
				w.WriteHeader(reply.status)
				_, writeErr := w.Write(reply.body.Bytes())
				if log != nil && (time.Since(start) >= 250*time.Millisecond || writeErr != nil || call.Params.Name == "task_card_create") {
					log.Info("Task card MCP transport timing", "event", "mcp.task_card.transport", "request_id", id, "duration_ms", time.Since(start).Milliseconds(), "write_ms", time.Since(writeStart).Milliseconds(), "status", reply.status, "write_failed", writeErr != nil)
				}
				return
			}
			outcome = "missing_json"
		case <-ctx.Done():
			if r.Context().Err() == context.Canceled {
				return
			}
			outcome = "transport_deadline"
		}
		w.Header().Set("Content-Type", "application/json")
		response, _ := cardTimeoutReply(readOnlyCardTool(call.Params.Name), false)
		if err = json.NewEncoder(w).Encode(struct {
			Version string              `json:"jsonrpc"`
			ID      json.RawMessage     `json:"id"`
			Result  *sdk.CallToolResult `json:"result"`
		}{"2.0", call.ID, response}); err != nil {
			outcome = "write_failed"
		}
		if log != nil {
			log.Warn("Task card MCP fallback receipt", "event", "mcp.task_card.transport", "request_id", id, "outcome", outcome, "duration_ms", time.Since(start).Milliseconds())
		}
	})
}
