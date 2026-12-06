package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func toolResult(value any, failed bool) (*sdk.CallToolResult, error) {
	data, e := json.Marshal(value)
	if e != nil {
		return nil, e
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(data)}}, StructuredContent: value, IsError: failed}, nil
}
func (op operation) call(ctx context.Context, business http.Handler, actor platform.WorkspaceMCPActor, args map[string]any) (*sdk.CallToolResult, error) {
	path := strings.ReplaceAll(op.Path, "{workspace_id}", actor.Workspace)
	query := url.Values{}
	for name, location := range op.Locations {
		v, ok := args[name]
		if !ok {
			continue
		}
		switch location {
		case "path":
			segment, ok := v.(string)
			if !ok || segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "/\\%?#") {
				return nil, errors.New("资源标识无效")
			}
			path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(segment))
		case "query":
			query.Set(name, fmt.Sprint(v))
		}
	}
	if strings.Contains(path, "{") {
		return nil, errors.New("缺少资源标识")
	}
	var body []byte
	if v, ok := args["body"]; ok {
		var err error
		body, err = json.Marshal(v)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, op.Method, path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("无效工具参数")
	}
	req.URL.RawQuery = query.Encode()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Protection", "1")
	if v, ok := args["idempotency_key"].(string); ok {
		req.Header.Set("Idempotency-Key", v)
	}
	// The destination is a compile-time allowlist of local operations. No URL,
	// header, Cookie or workspace identifier is accepted from the caller.
	out := &operationResponse{header: make(http.Header), status: 200}
	if offset, ok := args["offset_bytes"].(float64); ok {
		out.offset = int64(offset)
	}
	business.ServeHTTP(out, req)
	if out.binary() {
		return toolResult(map[string]any{"content_base64": base64.StdEncoding.EncodeToString(out.buf.Bytes()), "media_type": out.header.Get("Content-Type"), "size_bytes": out.size, "offset_bytes": out.offset, "next_offset_bytes": min(out.size, out.offset+int64(out.buf.Len()))}, out.status >= 400)
	}
	if out.buf.Len() == 0 && out.status < 300 {
		return toolResult(map[string]bool{"ok": true}, false)
	}
	var v any
	if out.size > int64(out.buf.Len()) {
		return nil, errors.New("结果过大，请缩小分页范围")
	}
	if err := json.Unmarshal(out.buf.Bytes(), &v); err != nil {
		return nil, errors.New("服务返回无效结果")
	}
	if _, ok := v.(map[string]any); !ok {
		v = map[string]any{"data": v}
	}
	return toolResult(v, out.status >= 400)
}

type operationResponse struct {
	header       http.Header
	status       int
	buf          bytes.Buffer
	offset, size int64
}

func (o *operationResponse) Header() http.Header    { return o.header }
func (o *operationResponse) WriteHeader(status int) { o.status = status }
func (o *operationResponse) binary() bool {
	return o.status < 300 && (o.header.Get("Content-Disposition") != "" || o.header.Get("Content-Type") != "" && !strings.HasPrefix(o.header.Get("Content-Type"), "application/json"))
}
func (o *operationResponse) Write(data []byte) (int, error) {
	from := o.size
	o.size += int64(len(data))
	start, limit := int64(0), int64(16<<20)
	if o.binary() {
		start, limit = o.offset, 1<<20
	}
	lo, hi := max(from, start), min(o.size, start+limit)
	if hi > lo {
		o.buf.Write(data[lo-from : hi-from])
	}
	return len(data), nil
}
