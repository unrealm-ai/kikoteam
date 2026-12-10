package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
)

// LocalCodexProbe talks only to an operator-managed, same-host Codex App Server.
// Browser and model configuration cannot select the endpoint, supply credentials,
// select arbitrary JSON-RPC methods, or see upstream error bodies.
type LocalCodexProbe struct {
	address string
	token   string
}

// NewLocalCodexProbe treats an entirely absent connection as disabled. Only a
// loopback endpoint and Docker Desktop's host gateway are supported initially.
func NewLocalCodexProbe(address, token string) (*LocalCodexProbe, error) {
	if address == "" && token == "" {
		return nil, nil
	}
	if _, err := localcodex.Parse(localcodex.Connection{Address: address, Token: token}); err != nil {
		return nil, err
	}
	return &LocalCodexProbe{address: address, token: token}, nil
}

// ManagedLocalCodexProbe resolves the deployment-owned source at test time.
type ManagedLocalCodexProbe struct{ Directory, ActivationDirectory string }

func (p ManagedLocalCodexProbe) Verify(ctx context.Context, modelID string) (*platform.CodexReasoning, error) {
	probe, connection, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	result, err := probe.Verify(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if err = localcodex.Activate(p.Directory, connection); err != nil {
		return nil, errors.New("本机 Codex 连接已变更或无法保存，请检查部署配置后重新测试")
	}
	return result, nil
}

// DefaultModel only reads the authenticated account's published catalog.
func (p ManagedLocalCodexProbe) DefaultModel(ctx context.Context) (string, error) {
	if p.ActivationDirectory == "" {
		return "", nil // Only the standard local launcher may auto-discover.
	}
	models, err := p.Models(ctx)
	if err != nil || len(models) == 0 {
		return "", err
	}
	for _, m := range models {
		if m.IsDefault {
			return m.ID, nil
		}
	}
	return models[0].ID, nil
}

func (p ManagedLocalCodexProbe) Models(ctx context.Context) ([]platform.LocalCodexModel, error) {
	probe, _, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	return probe.Models(ctx)
}

func (p ManagedLocalCodexProbe) VerifyCatalog(ctx context.Context, model string) (*platform.CodexReasoning, error) {
	probe, connection, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	reasoning, err := probe.VerifyCatalog(ctx, model)
	if err != nil {
		return nil, err
	}
	if err := localcodex.Activate(p.Directory, connection); err != nil {
		return nil, errors.New("本机 Codex 连接已变更或无法保存，请重新打开模型目录")
	}
	return reasoning, nil
}

func (p *LocalCodexProbe) Models(ctx context.Context) ([]platform.LocalCodexModel, error) {
	models := []platform.LocalCodexModel{}
	seen := map[string]bool{}
	err := p.withRPC(ctx, 8*time.Second, func(rpc *codexRPC) error {
		return visitCodexModels(rpc, func(item codexCatalogModel) bool {
			if item.Hidden || item.Model == "" || seen[item.Model] {
				return false
			}
			if reasoning := catalogReasoning(item); reasoning != nil {
				seen[item.Model] = true
				models = append(models, platform.LocalCodexModel{ID: item.Model, IsDefault: item.IsDefault, Reasoning: reasoning})
			}
			return false
		})
	})
	return models, err
}

func (p *LocalCodexProbe) VerifyCatalog(ctx context.Context, model string) (*platform.CodexReasoning, error) {
	var reasoning *platform.CodexReasoning
	err := p.withRPC(ctx, 8*time.Second, func(rpc *codexRPC) error {
		var err error
		reasoning, err = codexModelReasoning(rpc, model)
		return err
	})
	return reasoning, err
}

func (p ManagedLocalCodexProbe) connect(ctx context.Context) (*LocalCodexProbe, localcodex.Connection, error) {
	var connection localcodex.Connection
	var err error
	if p.ActivationDirectory == "" {
		connection, err = localcodex.Offered(p.Directory)
	} else {
		connection, err = localcodex.AwaitConnection(ctx, p.Directory, p.ActivationDirectory, false)
	}
	switch {
	case errors.Is(err, localcodex.ErrLoginRequired):
		return nil, connection, errors.New("宿主机的 Codex 尚未登录。请在宿主机终端运行 codex login，然后重新测试 / Run codex login in the host terminal, then retry")
	case errors.Is(err, localcodex.ErrAuthNotShareable):
		return nil, connection, errors.New("宿主机 Codex 已登录，但当前登录存储不能安全复用，无需再次登录。请检查宿主机启动日志 / Host Codex is signed in, but its credential store cannot be reused safely. Check the host launcher log")
	case errors.Is(err, localcodex.ErrCLIMissing):
		return nil, connection, errors.New("请先在宿主机安装 Codex CLI，然后重新测试 / Install the Codex CLI on the host, then retry")
	case errors.Is(err, localcodex.ErrStartFailed):
		return nil, connection, errors.New("宿主机 Codex 启动失败，请检查本地启动日志 / Codex could not start; check the host launcher log")
	case err != nil:
		return nil, connection, errors.New("本机 Codex 启动器尚未提供可用连接，请检查本机服务后重新测试")
	}
	probe, err := NewLocalCodexProbe(connection.Address, connection.Token)
	if err != nil {
		return nil, connection, errors.New("本机 Codex 连接配置无效")
	}
	return probe, connection, nil
}

type codexReply struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
	Params json.RawMessage `json:"params"`
}

type codexRPC struct {
	c             *websocket.Conn
	id            int
	pending       []codexReply
	captureEvents bool
}

func (r *codexRPC) send(method string, params any, id int) error {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != 0 {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	return r.c.WriteJSON(msg)
}

func (r *codexRPC) call(method string, params, dst any) error {
	r.id++
	if err := r.send(method, params, r.id); err != nil {
		return err
	}
	for {
		var event codexReply
		if err := r.c.ReadJSON(&event); err != nil {
			return err
		}
		if event.ID != r.id {
			if r.captureEvents && event.Method != "" && len(r.pending) < 64 {
				r.pending = append(r.pending, event)
			}
			continue
		}
		if len(event.Error) != 0 && string(event.Error) != "null" {
			return errors.New("codex request failed")
		}
		return json.Unmarshal(event.Result, dst)
	}
}

// Verify proves the authenticated desktop app server advertises the exact
// model, then waits for a real, disposable fixed-text turn to complete. No
// application tools or user content are passed to the probe.
var reasoningValue = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (p *LocalCodexProbe) Verify(parent context.Context, modelID string) (*platform.CodexReasoning, error) {
	var reasoning *platform.CodexReasoning
	err := p.withRPC(parent, 25*time.Second, func(rpc *codexRPC) error {
		var err error
		reasoning, err = codexModelReasoning(rpc, modelID)
		if err != nil {
			return err
		}
		return verifyCodexModel(rpc, modelID, reasoning.Default)
	})
	return reasoning, err
}

func (p *LocalCodexProbe) withRPC(parent context.Context, timeout time.Duration, run func(*codexRPC) error) error {
	if p == nil {
		return errors.New("部署尚未配置本地 Codex 连接")
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, p.address, http.Header{"Authorization": []string{"Bearer " + p.token}})
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close() //nolint:errcheck // A failed handshake already supplies the outcome.
		}
		return errors.New("无法连接本机 Codex，请检查 App Server 和服务端凭据")
	}
	closeConn := func() {
		_ = conn.Close() //nolint:errcheck // Best effort on deadline or probe completion.
	}
	defer closeConn()
	stop := context.AfterFunc(ctx, closeConn)
	defer stop()
	conn.SetReadLimit(2 << 20)
	deadline, _ := ctx.Deadline()
	if conn.SetReadDeadline(deadline) != nil || conn.SetWriteDeadline(deadline) != nil {
		return errors.New("无法设置 Codex 响应时限")
	}
	rpc := codexRPC{c: conn}
	var init map[string]any
	if rpc.call("initialize", map[string]any{"clientInfo": map[string]string{"name": "kiko-model-probe", "version": "1"}}, &init) != nil ||
		rpc.send("initialized", nil, 0) != nil {
		return errors.New("本机 Codex 握手失败")
	}
	var account struct{ Account struct{ Type string } }
	if rpc.call("account/read", map[string]bool{"refreshToken": false}, &account) != nil ||
		account.Account.Type != "chatgpt" {
		return errors.New("请先在本机 Codex 登录 ChatGPT")
	}
	return run(&rpc)
}

type codexCatalogModel struct {
	ID, Model, DefaultReasoningEffort string
	IsDefault, Hidden                 bool
	SupportedReasoningEfforts         []struct{ ReasoningEffort string }
}

func visitCodexModels(rpc *codexRPC, visit func(codexCatalogModel) bool) error {
	cursor := ""
	for range 10 {
		params := map[string]any{"limit": 100, "includeHidden": false}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var page struct {
			Data       []codexCatalogModel
			NextCursor string
		}
		if rpc.call("model/list", params, &page) != nil {
			return errors.New("无法读取本机 Codex 模型目录")
		}
		for _, item := range page.Data {
			if visit(item) {
				return nil
			}
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	return nil
}

func codexModelReasoning(rpc *codexRPC, modelID string) (*platform.CodexReasoning, error) {
	var reasoning *platform.CodexReasoning
	found := false
	if err := visitCodexModels(rpc, func(item codexCatalogModel) bool {
		if item.Hidden || item.ID != modelID && item.Model != modelID {
			return false
		}
		found = true
		reasoning = catalogReasoning(item)
		return true
	}); err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New("当前本机 Codex 账号的模型目录中没有该模型 ID")
	}
	if reasoning == nil {
		return nil, errors.New("本机 Codex 未提供有效的推理强度目录")
	}
	return reasoning, nil
}

func catalogReasoning(item codexCatalogModel) *platform.CodexReasoning {
	opts := make([]string, 0, len(item.SupportedReasoningEfforts))
	for _, option := range item.SupportedReasoningEfforts {
		if reasoningValue.MatchString(option.ReasoningEffort) && !slices.Contains(opts, option.ReasoningEffort) {
			opts = append(opts, option.ReasoningEffort)
		}
	}
	if !slices.Contains(opts, item.DefaultReasoningEffort) {
		return nil
	}
	return &platform.CodexReasoning{Options: opts, Default: item.DefaultReasoningEffort}
}

func verifyCodexModel(rpc *codexRPC, modelID, effort string) error {
	var created struct{ Thread struct{ ID string } }
	if rpc.call("thread/start", map[string]any{
		"model": modelID, "ephemeral": true, "approvalPolicy": "never", "sandbox": "read-only",
		"developerInstructions": "Connection test. Do not use tools or access any files. Reply with the requested text only.",
		"config": map[string]any{
			"mcp_servers": map[string]any{},
			"features":    map[string]bool{"shell_tool": false, "apps": false, "plugins": false},
		},
	}, &created) != nil || created.Thread.ID == "" {
		return errors.New("本机 Codex 无法启动测试会话")
	}
	rpc.captureEvents = true
	var submitted struct{ Turn struct{ ID string } }
	if rpc.call("turn/start", map[string]any{
		"threadId": created.Thread.ID, "effort": effort,
		"input": []map[string]any{{"type": "text", "text": "Reply exactly KIKO_CODEX_OK."}},
	}, &submitted) != nil || submitted.Turn.ID == "" {
		return errors.New("本机 Codex 未接受测试请求")
	}
	return verifyCodexTurn(*rpc, created.Thread.ID, submitted.Turn.ID)
}

func verifyCodexTurn(rpc codexRPC, threadID, turnID string) error {
	var output strings.Builder
	for {
		var event codexReply
		if len(rpc.pending) > 0 {
			event = rpc.pending[0]
			rpc.pending = rpc.pending[1:]
		} else if rpc.c.ReadJSON(&event) != nil {
			return errors.New("本机 Codex 测试未在时限内完成")
		}
		switch event.Method {
		case "item/agentMessage/delta":
			var part struct{ ThreadID, TurnID, Delta string }
			if json.Unmarshal(event.Params, &part) == nil && part.ThreadID == threadID && part.TurnID == turnID && output.Len()+len(part.Delta) <= 4096 {
				output.WriteString(part.Delta)
			}
		case "turn/completed":
			var done struct {
				ThreadID string
				Turn     struct{ ID, Status string }
			}
			if json.Unmarshal(event.Params, &done) != nil || done.Turn.ID != turnID || done.ThreadID != threadID {
				continue
			}
			if done.Turn.Status != "completed" || !strings.Contains(output.String(), "KIKO_CODEX_OK") {
				return errors.New("本机 Codex 模型未完成文字测试，请核对模型或账号权限")
			}
			return nil
		}
	}
}
