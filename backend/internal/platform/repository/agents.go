package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type AgentKeyWriter func(context.Context, *sql.Tx, string, string) error
type AgentStore struct {
	DB        *sql.DB
	EnsureKey AgentKeyWriter
}

func NewAgentStore(db *sql.DB) *AgentStore { return &AgentStore{DB: db} }
func (s *AgentStore) WithWorkspace(ctx context.Context, w string, fn func(service.AgentTx) error) error {
	return (&ModelStore{DB: s.DB}).WithWorkspace(ctx, w, func(t service.ModelTx) error { return fn(&agentTx{model: t.(*modelTx), ensureKey: s.EnsureKey}) })
}

type agentTx struct {
	model     *modelTx
	ensureKey AgentKeyWriter
}

func (t *agentTx) Member(ctx context.Context, a string) (service.Member, error) {
	if caller, ok := service.EmployeeManagementFrom(ctx); ok {
		if err := lockManagementSource(ctx, t.model, caller, caller.Employee); err != nil {
			return service.Member{}, err
		}
		isAssistant, err := liveManagementCaller(ctx, t.model, caller)
		if err != nil {
			return service.Member{}, err
		}
		if !isAssistant || caller.Channel || caller.Actor != a {
			return service.Member{}, managementDenied()
		}
	}
	return t.model.Member(ctx, a)
}
func (t *agentTx) Model(ctx context.Context, id string) (service.ModelProfile, error) {
	return t.model.Get(ctx, id)
}

func (t *agentTx) CheckNewLocalCodexBinding(ctx context.Context) error {
	enabled, err := t.model.DeveloperModeEnabled(ctx, true)
	if err == nil && !enabled {
		return service.LocalCodexDeveloperModeDisabled()
	}
	return err
}

func (t *agentTx) OfficialModel(ctx context.Context, id string) (m service.ModelProfile, e error) {
	e = t.model.tx.QueryRowContext(ctx, `SELECT name,enabled,validated,protocol FROM platform_proxy_models WHERE id=$1 AND protocol<>'codex_local' FOR SHARE`, id).Scan(&m.Name, &m.Enabled, &m.Validated, &m.Protocol)
	return m, workspaceDBError(e)
}
func (t *agentTx) EnsureModelKey(ctx context.Context, id string) error {
	if t.ensureKey == nil {
		return nil
	}
	{
		var local bool
		if err := t.model.tx.QueryRowContext(ctx, `SELECT COALESCE(o.protocol,m.protocol,'')='codex_local'
 FROM platform_agents a LEFT JOIN platform_proxy_models o ON o.id=a.platform_model_id
 LEFT JOIN platform_model_profiles m ON m.id=a.model_profile_id AND m.workspace_id=a.workspace_id
 WHERE a.id=$1 AND a.workspace_id=$2`, id, t.model.workspace).Scan(&local); err != nil {
			return err
		}
		if local {
			return nil // A native App Server account never creates a model proxy wallet or key.
		}
	}
	return t.ensureKey(ctx, t.model.tx, t.model.workspace, id)
}

const agentModelJoins = ` LEFT JOIN LATERAL platform_assistant_default_model(a.workspace_id) d ON a.follows_default_model
 LEFT JOIN platform_model_profiles m ON m.id=COALESCE(a.model_profile_id,d.model_profile_id) AND m.workspace_id=a.workspace_id
 LEFT JOIN platform_proxy_models o ON o.id=COALESCE(a.platform_model_id,d.platform_model_id) LEFT JOIN platform_agent_model_keys k ON k.agent_id=a.id
 LEFT JOIN platform_accounts p ON p.id=k.payer_account_id`

func agentColumns() string {
	return `a.id,a.name,a.role,a.avatar,a.instruction,coalesce(a.model_profile_id::text,''),coalesce(a.platform_model_id::text,''),coalesce(m.name,o.name,''),coalesce(m.enabled AND m.validated,o.enabled AND o.validated,false),a.enabled,a.version,a.config_version,a.admission_epoch,a.created_at,a.updated_at,a.web_access,COALESCE(a.source_agent_template_version_id::text,''),a.template_parameters,COALESCE((SELECT template_id::text FROM platform_agent_template_versions WHERE id=a.source_agent_template_version_id),''),coalesce(p.id::text,''),coalesce(p.name,''),EXISTS(SELECT 1 FROM platform_workspaces w WHERE w.id=a.workspace_id AND w.assistant_agent_id=a.id),a.harness,COALESCE(m.protocol,o.protocol,''),a.reasoning_effort,m.codex_reasoning`
}

func scanAgent(row scanner, extra ...any) (service.Agent, error) {
	var a service.Agent
	var access, params, reasoning []byte
	var source, template, protocol string
	var payer service.AgentPayer
	columns := []any{&a.ID, &a.Name, &a.Role, &a.Avatar, &a.Instruction, &a.ModelProfileID, &a.PlatformModelID, &a.ModelName, &a.ModelAvailable, &a.Enabled, &a.Version, &a.ConfigVersion, &a.AdmissionEpoch, &a.CreatedAt, &a.UpdatedAt, &access, &source, &params, &template, &payer.ID, &payer.Name, &a.IsAssistant, &a.Harness, &protocol, &a.ReasoningEffort, &reasoning}
	e := row.Scan(append(columns, extra...)...)
	if e == nil && len(reasoning) > 0 {
		e = json.Unmarshal(reasoning, &a.CodexReasoning)
	}
	a.ModelLocked = protocol == service.LocalCodexProtocol
	a.ModelAvailable = a.ModelAvailable && service.HarnessSupportsModel(a.Harness, protocol)
	if payer.ID != "" {
		a.Payer = &payer
	}
	if e == nil {
		e = json.Unmarshal(access, &a.WebAccess)
	}
	if e == nil && source != "" {
		origin := &service.TemplateOrigin{TemplateID: template, TemplateVersionID: source}
		e = json.Unmarshal(params, &origin.Parameters)
		a.TemplateOrigin = origin
	}
	return a, workspaceDBError(e)
}
func (t *agentTx) Get(ctx context.Context, id string) (service.Agent, error) {
	out, err := scanAgent(t.model.tx.QueryRowContext(ctx, `SELECT `+agentColumns()+` FROM platform_agents a`+agentModelJoins+` WHERE a.workspace_id=$1 AND a.id=$2`, t.model.workspace, id))
	if err == nil && out.ModelLocked && out.ModelAvailable {
		out.ModelAvailable, err = t.model.DeveloperModeEnabled(ctx, false)
	}
	return out, err
}

// strpos treats wildcard characters in a search term literally.
const agentSearchScope = ` WHERE a.workspace_id=$1 AND ($2='' OR
    strpos(lower(a.name),lower($2))>0 OR strpos(lower(a.role),lower($2))>0)`

func (t *agentTx) List(ctx context.Context, q service.AgentListQuery) (service.AgentPage, error) {
	page := service.AgentPage{Items: []service.Agent{}, Page: q.Page, PageSize: q.PageSize}
	err := t.model.tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE enabled),count(*) FILTER (WHERE NOT enabled)
        FROM platform_agents a`+agentSearchScope, t.model.workspace, q.Search).Scan(&page.Counts.Enabled, &page.Counts.Disabled)
	if err != nil {
		return page, err
	}
	page.Total = page.Counts.Enabled + page.Counts.Disabled
	if q.Enabled != nil {
		if *q.Enabled {
			page.Total = page.Counts.Enabled
		} else {
			page.Total = page.Counts.Disabled
		}
	}
	const resources = `, platform_can_manage_agent(a.workspace_id,a.id,NULLIF($6,'')::uuid), platform_agent_web_allowed(a.workspace_id,a.id,NULLIF($6,'')::uuid),
        (SELECT coalesce(json_agg(b.provider ORDER BY b.provider),'[]')
            FROM platform_channel_bindings b WHERE b.workspace_id=a.workspace_id AND b.agent_id=a.id),
        (SELECT count(*) FROM platform_capability_packages c WHERE c.workspace_id=a.workspace_id AND c.agent_id=a.id),
        (SELECT count(*) FROM manager_triggers t WHERE t.workspace_id=a.workspace_id AND t.agent_id=a.id)`
	// Page the employees before evaluating any per-card aggregates, including on deep pages.
	pageFrom := ` FROM (SELECT a.* FROM platform_agents a` + agentSearchScope +
		` AND ($3::boolean IS NULL OR a.enabled=$3) ORDER BY a.created_at DESC,a.id DESC LIMIT $4 OFFSET $5) a`
	rows, err := t.model.tx.QueryContext(ctx, `SELECT `+agentColumns()+resources+pageFrom+agentModelJoins+
		` ORDER BY a.created_at DESC,a.id DESC`, t.model.workspace, q.Search, q.Enabled, q.PageSize, (q.Page-1)*q.PageSize, q.ViewerID)
	if err != nil {
		return page, err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors checked below.
	var hasLocal bool
	for rows.Next() {
		var resources service.AgentCardResources
		var channels []byte
		var canManage, canChat bool
		agent, err := scanAgent(rows, &canManage, &canChat, &channels, &resources.PackageCount, &resources.TriggerCount)
		if err != nil {
			return page, err
		}
		if err := json.Unmarshal(channels, &resources.Channels); err != nil {
			return page, err
		}
		agent.CardResources = &resources
		agent.CanManage, agent.CanChat = canManage, canChat
		page.Items = append(page.Items, agent)
		hasLocal = hasLocal || (agent.ModelLocked && agent.ModelAvailable)
	}
	if err := rows.Err(); err != nil || !hasLocal {
		return page, err
	}
	// Exhausted Rows closes the result before reading the policy in the same
	// transaction. Pi-only pages never need this read.
	enabled, err := t.model.DeveloperModeEnabled(ctx, false)
	if err == nil && !enabled {
		for i := range page.Items {
			if page.Items[i].ModelLocked {
				page.Items[i].ModelAvailable = false
			}
		}
	}
	return page, err
}

// Create is shared by manual, template and system provisioning. The creator
// must be the trusted Web account for the new employee, not a service identity.
func (t *agentTx) Create(ctx context.Context, a service.Agent, creator string) error {
	usage, err := json.Marshal(service.InitialAgentUsage())
	if err != nil {
		return err
	}
	w := t.model.workspace
	if _, err := t.model.tx.ExecContext(ctx, `INSERT INTO platform_agents(id,workspace_id,name,role,avatar,instruction,model_profile_id,enabled,version,config_version,admission_epoch,platform_model_id,usage_config,creator_account_id,follows_default_model,harness)
 VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8,$9,$10,$11,NULLIF($12,'')::uuid,$13,$14,$15,COALESCE(NULLIF($16,''),'pi'))`,
		a.ID, w, a.Name, a.Role, a.Avatar, a.Instruction, a.ModelProfileID, a.Enabled, a.Version, a.ConfigVersion, a.AdmissionEpoch, a.PlatformModelID, usage, creator, followsDefaultModel(a), a.Harness); err != nil {
		return err
	}
	if err := t.saveVersion(ctx, a); err != nil {
		return err
	}
	if err := t.createDefaultHumanRecipient(ctx, a.ID, creator, a.DefaultHumanRecipientID); err != nil {
		return err
	}
	return (&packageTx{model: t.model}).Save(ctx, service.NewDefaultEmployeePackage(a.ID), true)
}

func (t *agentTx) createDefaultHumanRecipient(ctx context.Context, agent, creator, recipient string) error {
	w := t.model.workspace
	if recipient != "" {
		creator = recipient
	} else if a, ok := service.WorkspaceMCPFrom(ctx); ok && a.ID == creator {
		if err := t.model.tx.QueryRowContext(ctx, "SELECT user_id FROM platform_members WHERE workspace_id=$1 AND role='owner' AND status='active' ORDER BY user_id LIMIT 1", w).Scan(&creator); err != nil {
			return err
		}
	}
	ref, err := json.Marshal(service.SelectionRef{Kind: "user", Provider: "web", WorkspaceID: w, AgentID: agent, ExternalID: creator})
	if err != nil {
		return err
	}
	result, err := t.model.tx.ExecContext(ctx, `INSERT INTO platform_agent_human_recipients(agent_id,version,recipients)
 SELECT $2,1,jsonb_build_array(jsonb_build_object('id',$4::text,'name',candidate.name,'scope','','is_default',true,'ref',$3::jsonb))
 FROM (SELECT manager_human_recipient_name($1,$2,$3::jsonb) AS name) candidate WHERE candidate.name IS NOT NULL`,
		w, agent, ref, service.NewID())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return service.Fail("human_recipient_forbidden", 403, "所选成员当前无权使用员工，无法设为默认确认人")
	}
	return err
}

func (t *agentTx) Update(ctx context.Context, a service.Agent, config bool) error {
	result, err := t.model.tx.ExecContext(ctx, `UPDATE platform_agents SET name=$3,role=$4,avatar=$5,instruction=$6,model_profile_id=NULLIF($7,'')::uuid,platform_model_id=NULLIF($12,'')::uuid,enabled=$8,version=$9,config_version=$10,admission_epoch=$11,follows_default_model=$13,reasoning_effort=$14,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND version=$9-1`,
		a.ID, t.model.workspace, a.Name, a.Role, a.Avatar, a.Instruction, a.ModelProfileID, a.Enabled, a.Version, a.ConfigVersion, a.AdmissionEpoch, a.PlatformModelID, followsDefaultModel(a), a.ReasoningEffort)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return service.Fail("agent_version_conflict", 409, "员工已更新，请刷新后重试")
	}
	if config {
		return t.saveVersion(ctx, a)
	}
	if a.WebAccess.Mode != "" {
		raw, err := json.Marshal(a.WebAccess)
		if err != nil {
			return err
		}
		_, err = t.model.tx.ExecContext(ctx, `UPDATE platform_agents SET web_access=$2 WHERE id=$1`, a.ID, raw)
		return err
	}
	return nil
}

func followsDefaultModel(a service.Agent) bool {
	return a.IsAssistant && a.ModelProfileID == "" && a.PlatformModelID == ""
}

func (t *agentTx) saveVersion(ctx context.Context, a service.Agent) error {
	_, err := t.model.tx.ExecContext(ctx, `INSERT INTO platform_agent_versions(workspace_id,agent_id,version,name,role,avatar,instruction,model_profile_id,platform_model_id,follows_default_model) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,NULLIF($9,'')::uuid,$10)`, t.model.workspace, a.ID, a.ConfigVersion, a.Name, a.Role, a.Avatar, a.Instruction, a.ModelProfileID, a.PlatformModelID, followsDefaultModel(a))
	return err
}

func (t *agentTx) CanChatEmployee(ctx context.Context, employee, actor string) (bool, error) {
	var out bool
	err := t.model.tx.QueryRowContext(ctx, "SELECT platform_agent_web_allowed($1,$2,$3)", t.model.workspace, employee, actor).Scan(&out)
	return out, err
}
