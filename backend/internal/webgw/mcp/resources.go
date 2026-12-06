package mcp

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type pluginDefinition struct {
	Document string `json:"definition_json" jsonschema:"插件 JSON 文件内容，字段与 create_plugin 的 body 相同。支持远程 HTTPS MCP 定义。"`
}
type pluginVersion struct {
	Plugin  string `json:"plugin_id"`
	Version string `json:"version_id"`
}
type pluginConnection struct {
	Plugin  string `json:"plugin_id"`
	Version string `json:"plugin_version_id"`
	Agent   string `json:"agent_id,omitempty" jsonschema:"留空表示工作区共享连接"`
}

func (g Gateway) resourceTools(sv *sdk.Server) {
	register(g, sv, "upload_plugin", "读取一个 JSON 插件定义文件并在当前工作区注册。", func(ctx context.Context, a platform.WorkspaceMCPActor, in pluginDefinition) (any, error) {
		var def platform.PluginCreate
		if len(in.Document) > 65536 {
			return nil, platform.Fail("invalid_plugin", 400, "定义文件过大")
		}
		dec := json.NewDecoder(strings.NewReader(in.Document))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&def); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			return nil, platform.Fail("invalid_plugin", 400, "插件定义应为单个 JSON 对象")
		}
		return g.Plugins.Create(ctx, a.Workspace, a.ID, def)
	})
	register(g, sv, "get_plugin_version", "查看一个固定版本的插件定义。", func(ctx context.Context, a platform.WorkspaceMCPActor, in pluginVersion) (any, error) {
		if !platform.ValidWorkspaceSubject(in.Plugin) || !platform.ValidWorkspaceSubject(in.Version) {
			return nil, invalidID()
		}
		return g.Plugins.Definition(ctx, a.Workspace, a.ID, in.Plugin, in.Version)
	})
	register(g, sv, "test_plugin_connection", "使用已保存的连接验证远程 MCP，并返回当前发现的工具和参数结构。", func(ctx context.Context, a platform.WorkspaceMCPActor, in pluginConnection) (any, error) {
		if !platform.ValidWorkspaceSubject(in.Plugin) || !platform.ValidWorkspaceSubject(in.Version) || in.Agent != "" && !platform.ValidWorkspaceSubject(in.Agent) {
			return nil, invalidID()
		}
		tools, err := g.Plugins.CheckConnection(ctx, a.Workspace, a.ID, in.Agent, in.Plugin, in.Version)
		return map[string]any{"tools": tools}, err
	})
}
