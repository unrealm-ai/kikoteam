package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

// CapabilityDirectoryReader reuses task admission, not SnapshotCapabilities,
// which can install connections. The injected descriptions share the real
// assistant MCP registration, without importing the Manager protocol layer.
func CapabilityDirectoryReader(demo []service.AssistantToolDescription) func(context.Context, *sql.Tx, string, string, string) (service.CapabilityDirectory, error) {
	return func(ctx context.Context, tx *sql.Tx, workspace, actor, employee string) (service.CapabilityDirectory, error) {
		return readCapabilityDirectory(ctx, tx, workspace, actor, employee, demo)
	}
}

func readCapabilityDirectory(ctx context.Context, tx *sql.Tx, workspace, actor, employee string, demo []service.AssistantToolDescription) (service.CapabilityDirectory, error) {
	var out service.CapabilityDirectory
	if err := authorizeSnapshotSource(ctx, tx, workspace, actor, employee); err != nil {
		return out, err
	}
	pins, err := defaultPluginPins(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Entries = platformCapabilityEntries(pins)
	t := &packageTx{model: &modelTx{tx: tx, workspace: workspace}}
	packs, err := t.admittedPackages(ctx, actor, employee, nil, false)
	if err != nil || len(packs) == 0 {
		return out, err
	}
	err = t.appendPackageCapabilities(ctx, employee, packs, demo, &out)
	return out, err
}

func (t *packageTx) appendPackageCapabilities(ctx context.Context, employee string, packs []service.CapabilityPackage, demo []service.AssistantToolDescription, out *service.CapabilityDirectory) error {
	ids := make([]string, 0, len(packs))
	for _, p := range packs {
		ids = append(ids, p.ID)
	}
	skills, err := t.directorySkillMetadata(ctx, ids)
	if err != nil {
		return err
	}
	out.Entries = append(out.Entries, skills...)
	if err = t.directoryPluginMetadata(ctx, employee, ids, out); err != nil {
		return err
	}
	if err = t.directoryXiaohongshuMetadata(ctx, employee, ids, out); err != nil {
		return err
	}
	return t.appendAssistantDemoCapabilities(ctx, employee, packs, demo, out)
}

func (t *packageTx) appendAssistantDemoCapabilities(ctx context.Context, employee string, packs []service.CapabilityPackage, specs []service.AssistantToolDescription, out *service.CapabilityDirectory) error {
	if len(specs) == 0 {
		return nil
	}
	for _, p := range packs {
		if p.AssistantToolSet != "demo" {
			continue
		}
		id, err := assistantToolPackageID(ctx, t.model.tx, t.model.workspace, employee, "demo")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if id != p.ID {
			continue
		}
		for _, spec := range specs {
			out.Entries = append(out.Entries, service.CapabilityDescriptor{
				Key: p.ID, Type: "mcp", Service: "助手体验", Name: spec.Name,
				Description: "模拟数据：" + spec.Description, Package: p.Name, Source: service.CapabilitySourceAssistantDemo,
			})
		}
		return nil
	}
	return nil
}

// List the default media MCP tools that ordinary tasks can actually mount.
// Project their purpose, not task-side invocation, pricing or delivery guidance.
func platformCapabilityEntries(pins []service.DefaultPluginPin) []service.CapabilityDescriptor {
	out := []service.CapabilityDescriptor{}
	for _, pin := range pins {
		for _, tool := range pin.Tools {
			name, description := platformCapabilitySummary(pin.Handler, tool.Name)
			if name == "" {
				continue
			}
			out = append(out, service.CapabilityDescriptor{
				Key: pin.VersionID, Type: "mcp", Service: name, Name: tool.Name,
				Description: description, Source: service.CapabilitySourcePlatform,
			})
		}
	}
	return out
}

func platformCapabilitySummary(handler, tool string) (string, string) {
	switch handler + "/" + tool {
	case "image_generation/generate_image":
		return "官方文生图", "根据文字描述生成图片。"
	case "image_generation/edit_image":
		return "官方文生图", "根据用户要求编辑已授权的参考图片。"
	case "video_generation/generate_video":
		return "官方文生视频", "根据文字描述生成 AI 短片，完成后交付视频。"
	default:
		return "", ""
	}
}

func (t *packageTx) directorySkillMetadata(ctx context.Context, packages []string) ([]service.CapabilityDescriptor, error) {
	rows, err := t.model.tx.QueryContext(ctx, `SELECT v.id,v.technical_name,v.description,p.name
FROM platform_capability_package_skills b
JOIN platform_capability_packages p ON p.workspace_id=b.workspace_id AND p.id=b.package_id
JOIN platform_skills s ON s.id=b.skill_id AND (s.workspace_id=b.workspace_id OR s.workspace_id IS NULL)
JOIN platform_skill_versions v ON v.skill_id=s.id AND v.id=b.version_id
WHERE b.workspace_id=$1 AND b.package_id=ANY($2::uuid[]) AND s.enabled AND s.archived_at IS NULL`,
		t.model.workspace, packages)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors are returned below.
	var out []service.CapabilityDescriptor
	for rows.Next() {
		item := service.CapabilityDescriptor{Type: "skill"}
		if err = rows.Scan(&item.Key, &item.Name, &item.Description, &item.Package); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (t *packageTx) directoryPluginMetadata(ctx context.Context, employee string, packages []string, out *service.CapabilityDirectory) error {
	rows, err := t.model.tx.QueryContext(ctx, `SELECT v.name,p.name,COALESCE(c.id::text,''),
CASE WHEN c.validated AND (c.expires_at IS NULL OR c.expires_at>now())
THEN (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', x->>'name', 'description', COALESCE(x->>'description',''))),'[]'::jsonb)
FROM jsonb_array_elements(c.tools) x) ELSE NULL END
FROM platform_capability_package_plugins b
JOIN platform_capability_packages p ON p.workspace_id=b.workspace_id AND p.id=b.package_id
JOIN platform_plugins pl ON pl.id=b.plugin_id AND (pl.workspace_id=b.workspace_id OR pl.workspace_id IS NULL)
JOIN platform_plugin_versions v ON v.plugin_id=pl.id AND v.id=b.version_id AND v.distribution='manual'
LEFT JOIN platform_plugin_connections c ON c.workspace_id=b.workspace_id AND c.plugin_id=pl.id AND c.plugin_version_id=v.id
AND c.agent_id IS NOT DISTINCT FROM platform_plugin_connection_owner(b.workspace_id,$2,pl.id)
WHERE b.workspace_id=$1 AND b.package_id=ANY($3::uuid[]) AND pl.enabled AND pl.archived_at IS NULL
AND (c.id IS NULL OR c.enabled)`,
		t.model.workspace, employee, packages)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors are returned below.
	for rows.Next() {
		item := service.CapabilityDescriptor{Type: "mcp"}
		var raw []byte
		if err = rows.Scan(&item.Service, &item.Package, &item.Key, &raw); err != nil {
			return err
		}
		if raw == nil {
			out.Unverified = append(out.Unverified, item)
			continue
		}
		var tools []struct{ Name, Description string }
		if err = json.Unmarshal(raw, &tools); err != nil {
			return err
		}
		for _, tool := range tools {
			if tool.Name == "" {
				continue
			}
			entry := item
			entry.Name, entry.Description = tool.Name, tool.Description
			out.Entries = append(out.Entries, entry)
		}
	}
	return rows.Err()
}

func (t *packageTx) directoryXiaohongshuMetadata(ctx context.Context, employee string, packages []string, out *service.CapabilityDirectory) error {
	rows, err := t.model.tx.QueryContext(ctx, `SELECT e.id,p.name
FROM platform_xiaohongshu_package_bindings b
JOIN platform_xiaohongshu_employee_bindings e ON e.id=b.binding_id AND e.workspace_id=b.workspace_id AND e.agent_id=b.agent_id
JOIN platform_capability_packages p ON p.id=b.package_id AND p.workspace_id=b.workspace_id
WHERE b.workspace_id=$1 AND b.agent_id=$2 AND b.package_id=ANY($3::uuid[])`, t.model.workspace, employee, packages)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors are returned below.
	for rows.Next() {
		item := service.CapabilityDescriptor{Type: "mcp", Service: "小红书"}
		if err = rows.Scan(&item.Key, &item.Package); err != nil {
			return err
		}
		item.Name, item.Description = "list_accounts", "查询当前任务获准使用的小红书账号。"
		out.Entries = append(out.Entries, item)
		item.Name, item.Description = "post_comment", "用获授权的小红书账号评论指定笔记。"
		out.Entries = append(out.Entries, item)
		item.Name, item.Description = "publish_note", "在小红书公开发布图文或视频。"
		out.Entries = append(out.Entries, item)
	}
	return rows.Err()
}
