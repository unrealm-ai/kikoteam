package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type question struct {
	Agent        string   `json:"agent_id,omitempty" jsonschema:"员工 ID，新会话必填；续问可省略"`
	Key          string   `json:"idempotency_key" jsonschema:"本次输入的稳定去重键，重试时复用"`
	Text         string   `json:"text"`
	Conversation string   `json:"conversation_id,omitempty" jsonschema:"续问时指定原 MCP 对话"`
	Attachments  []string `json:"attachment_ids,omitempty"`
}
type inputID struct {
	ID string `json:"input_id"`
}
type observation struct {
	Session string `json:"session_id"`
	After   string `json:"after_cursor,omitempty"`
}
type taskAction struct {
	Task    string `json:"task_id"`
	Edition int    `json:"edition"`
}
type supplement struct {
	Task        string   `json:"task_id"`
	Text        string   `json:"text"`
	Key         string   `json:"idempotency_key"`
	Artifact    string   `json:"artifact_id,omitempty"`
	Attachments []string `json:"attachment_ids,omitempty"`
}
type upload struct {
	Conversation string `json:"conversation_id"`
	ID           string `json:"attachment_id"`
	Data         string `json:"content_base64"`
}
type oauth struct {
	Plugin string `json:"plugin_id"`
	Agent  string `json:"agent_id,omitempty"`
}
type resultStore interface {
	WorkspaceQuestionResult(context.Context, string, string, string) (json.RawMessage, error)
}

func register[I any](g Gateway, sv *sdk.Server, name, desc string, run func(context.Context, platform.WorkspaceMCPActor, I) (any, error)) {
	sdk.AddTool(sv, &sdk.Tool{Name: name, Description: desc}, func(ctx context.Context, _ *sdk.CallToolRequest, in I) (*sdk.CallToolResult, any, error) {
		a, ok := platform.WorkspaceMCPFrom(ctx)
		if !ok {
			return nil, nil, errors.New("缺少工作区身份")
		}
		data, err := run(ctx, a, in)
		if g.Logger != nil {
			g.Logger.InfoContext(ctx, "Workspace MCP tool", "event", "workspace_mcp.tool", "workspace_id", a.Workspace, "actor_id", a.ID, "link_version", a.Version, "tool", name, "success", err == nil)
		}
		if err != nil {
			code, msg := "operation_failed", "操作未完成，请稍后重试"
			var m *manager.Error
			var p *platform.Error
			if errors.As(err, &m) {
				code, msg = m.Code, m.Message
			} else if errors.As(err, &p) {
				code, msg = p.Code, p.Message
			}
			r, e := toolResult(map[string]any{"error": map[string]string{"code": code, "message": msg}}, true)
			return r, nil, e
		}
		r, e := toolResult(data, false)
		return r, nil, e
	})
}

func (g Gateway) chatTools(sv *sdk.Server) {
	register(g, sv, "ask_employee", "向员工提问或继续工作区对话。返回回执和网页链接，可用 get_question_result 读取本条输入的结果。", g.ask)
	register(g, sv, "get_question_result", "按 input_id 获取状态、正式答复、关联任务卡和交付文件。", func(ctx context.Context, a platform.WorkspaceMCPActor, in inputID) (any, error) {
		if !manager.ValidID(in.ID) {
			return nil, invalidID()
		}
		return g.Manager.Store.(resultStore).WorkspaceQuestionResult(ctx, a.Workspace, a.ID, in.ID)
	})
	register(g, sv, "observe_session", "查看会话已提交的消息、工具名与运行状态。用 after_cursor 增量读取。", func(ctx context.Context, a platform.WorkspaceMCPActor, in observation) (any, error) {
		if !manager.ValidID(in.Session) {
			return nil, invalidID()
		}
		return g.Manager.ObserveWorkspaceSession(ctx, a.Workspace, a.ID, in.Session, in.After)
	})
	register(g, sv, "append_task_input", "补充指定任务。内联任务使用带 task_id 的引用，独立任务写入执行会话。", g.appendTask)
	register(g, sv, "stop_task", "停止指定交付轮次的任务，可用 get_task 获取 edition。", g.stopTask)
	register(g, sv, "upload_attachment", "为 reserve_web_attachment 的预留记录上传 Base64 文件，再将 attachment_id 随问题提交。", g.upload)
	register(g, sv, "authorize_plugin", "返回工作区网页入口，供成员本人完成插件 OAuth 授权。", func(_ context.Context, a platform.WorkspaceMCPActor, in oauth) (any, error) {
		if !manager.ValidID(in.Plugin) || in.Agent != "" && !manager.ValidID(in.Agent) {
			return nil, invalidID()
		}
		params := url.Values{"ws": {a.Workspace}, "view": {"resources"}, "sub": {"mcp"}, "res": {in.Plugin}}
		if in.Agent != "" {
			params = url.Values{"ws": {a.Workspace}, "view": {"employees"}, "sub": {"packages"}, "emp": {in.Agent}}
		}
		return map[string]any{"status": "human_action_required", "web_url": g.Links.Origin + "/#/?" + params.Encode(), "plugin_id": in.Plugin, "agent_id": in.Agent}, nil
	})
}
func invalidID() error { return manager.Fail("invalid_argument", 400, "资源标识无效") }
func (g Gateway) ask(ctx context.Context, a platform.WorkspaceMCPActor, in question) (any, error) {
	var session, input string
	agent := in.Agent
	var replay bool
	if in.Conversation == "" {
		if !manager.ValidID(agent) {
			return nil, invalidID()
		}
		// Bind the first request to a stable conversation before opening the admission transaction.
		sum := sha256.Sum256([]byte("kiko/workspace-mcp/chat/" + a.Workspace + "/" + a.ID + "/" + in.Key))
		sum[6] = (sum[6] & 15) | 0x80
		sum[8] = (sum[8] & 63) | 0x80
		in.Conversation = fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
		req := manager.CreateSession{WorkspaceMCPAgent: agent, ConversationID: in.Conversation, Mode: "chat", AttachmentIDs: in.Attachments}
		req.Input = &struct {
			Text string `json:"text"`
		}{in.Text}
		v, r, err := g.Manager.CreateSession(ctx, a.Workspace, a.ID, in.Key, req)
		if err != nil {
			return nil, err
		}
		replay = r
		session = v.ID
		input = *v.InitialInputID
	} else {
		if !manager.ValidID(in.Conversation) {
			return nil, invalidID()
		}
		c, err := g.Manager.Store.Conversation(ctx, a.Workspace, a.ID, in.Conversation)
		if err != nil {
			return nil, err
		}
		if !c.WorkspaceMCP || (agent != "" && c.AgentID != agent) || c.ChatSessionID == nil {
			return nil, manager.Fail("resource_not_found", 404, "对话不可见")
		}
		agent = c.AgentID
		v, r, err := g.Manager.SubmitCardInput(ctx, a.Workspace, a.ID, *c.ChatSessionID, in.Key, in.Text, "queue", nil, in.Attachments)
		if err != nil {
			return nil, err
		}
		replay = r
		session = v.SessionID
		input = v.ID
	}
	params := url.Values{"ws": {a.Workspace}, "view": {"chat"}, "emp": {agent}, "sub": {in.Conversation}}
	return map[string]any{"conversation_id": in.Conversation, "session_id": session, "input_id": input, "replayed": replay, "web_url": g.Links.Origin + "/#/?" + params.Encode()}, nil
}
func (g Gateway) appendTask(ctx context.Context, a platform.WorkspaceMCPActor, in supplement) (any, error) {
	if !manager.ValidID(in.Task) {
		return nil, invalidID()
	}
	t, err := g.Manager.GetTask(ctx, a.Workspace, a.ID, in.Task)
	if err != nil {
		return nil, err
	}
	var focus *manager.CardFocus
	id := t.SessionID
	if t.Inline && t.Source.ChatSessionID != nil {
		id = *t.Source.ChatSessionID
		focus = &manager.CardFocus{TaskID: in.Task, ArtifactID: in.Artifact}
	}
	if focus == nil && in.Artifact != "" {
		return nil, manager.Fail("invalid_argument", 400, "文件引用需在原对话中提交")
	}
	v, _, err := g.Manager.SubmitCardInput(ctx, a.Workspace, a.ID, id, in.Key, in.Text, "queue", focus, in.Attachments)
	return v, err
}
func (g Gateway) stopTask(ctx context.Context, a platform.WorkspaceMCPActor, in taskAction) (any, error) {
	if !manager.ValidID(in.Task) || in.Edition < 1 {
		return nil, invalidID()
	}
	t, err := g.Manager.GetTask(ctx, a.Workspace, a.ID, in.Task)
	if err != nil {
		return nil, err
	}
	if t.Card == nil || t.Card.Edition != in.Edition {
		return nil, manager.Fail("card_changed", 409, "请读取当前交付轮次")
	}
	if t.Inline {
		err = g.Manager.Store.(manager.CardStore).DecideCard(ctx, a.Workspace, a.ID, in.Task, in.Edition, "stopped")
		return map[string]bool{"ok": err == nil}, err
	}
	return g.Manager.StopCardExecution(ctx, a.Workspace, a.ID, t.SessionID, in.Task, in.Edition)
}
func (g Gateway) upload(ctx context.Context, a platform.WorkspaceMCPActor, in upload) (any, error) {
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		return nil, manager.Fail("invalid_base64", 400, "文件编码无效")
	}
	u, err := g.Manager.BeginWebAttachment(ctx, a.Workspace, a.ID, in.Conversation, in.ID)
	if err != nil {
		return nil, err
	}
	if u.Status == "ready" {
		return u.Attachment, nil
	}
	v, err := g.Manager.PublishWebAttachment(ctx, u, u.Name, int64(len(data)), bytes.NewReader(data))
	if err != nil {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		err = errors.Join(err, g.Manager.FailWebAttachment(release, u))
	}
	return v, err
}
