package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type HostedAssistantStore struct {
	DB *sql.DB
}

// ProvisionNext retries technical failures without leaving partially created employees or packages.
func (s *HostedAssistantStore) ProvisionNext(ctx context.Context) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit owns success.
	var w string
	err = tx.QueryRowContext(ctx, `SELECT workspace_id FROM platform_assistant_provisioning WHERE status='pending'
 AND next_attempt_at<=now() ORDER BY next_attempt_at,workspace_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&w)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "SAVEPOINT assistant_attempt"); err != nil {
		return false, err
	}
	status, err := s.provision(ctx, tx, w)
	if err != nil {
		if _, restoreErr := tx.ExecContext(ctx, "ROLLBACK TO assistant_attempt"); restoreErr != nil {
			return false, errors.Join(err, restoreErr)
		}
		if _, retryErr := tx.ExecContext(ctx, `UPDATE platform_assistant_provisioning SET attempts=attempts+1,
 status=CASE WHEN attempts+1>=5 THEN 'failed' ELSE 'pending' END,
 next_attempt_at=now()+(15*(attempts+1)*interval '1 second') WHERE workspace_id=$1`, w); retryErr != nil {
			return false, errors.Join(err, retryErr)
		}
		return false, errors.Join(err, tx.Commit())
	}
	if _, err = tx.ExecContext(ctx, "UPDATE platform_assistant_provisioning SET status=$2 WHERE workspace_id=$1", w, status); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *HostedAssistantStore) provision(ctx context.Context, tx *sql.Tx, w string) (string, error) {
	return s.provisionWithModel(ctx, tx, w, "")
}

// The local first-run assistant chooses its harness at creation, just like any other employee.
func (s *HostedAssistantStore) provisionWithModel(ctx context.Context, tx *sql.Tx, w, profile string) (string, error) {
	var existing, owner string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(assistant_agent_id::text,'') FROM platform_workspaces
 WHERE id=$1 FOR UPDATE`, w).Scan(&existing); err != nil || existing != "" {
		return "provisioned", err
	}
	err := tx.QueryRowContext(ctx, `SELECT user_id FROM platform_members
 WHERE workspace_id=$1 AND role='owner' AND status='active' FOR SHARE`, w).Scan(&owner)
	if err != nil {
		return "", err
	}
	m := &modelTx{tx: tx, workspace: w}
	at := &agentTx{model: m}
	a := service.Agent{ID: service.NewID(), Name: "KIKO 助手", Role: "体验 AI 员工工作方式，帮你配置自己的 AI 员工。",
		Instruction: "你是 KIKO 助手。根据用户需要推进任务；样例工具不代表真实业务操作。", IsAssistant: true,
		Enabled: true, Version: 1, ConfigVersion: 1, AdmissionEpoch: 1}
	if profile != "" {
		a.ModelProfileID, a.Harness = profile, "codex"
	}
	if err = at.Create(ctx, a, owner); err != nil {
		return "", err
	}
	if err = (&packageTx{model: m}).Save(ctx, service.NewAssistantDemoPackage(a.ID), true); err != nil {
		return "", err
	}

	_, err = tx.ExecContext(ctx, "UPDATE platform_workspaces SET assistant_agent_id=$2 WHERE id=$1", w, a.ID)
	return "provisioned", err
}

func (s *HostedAssistantStore) Entry(ctx context.Context, workspace, actor string) (service.AssistantEntry, error) {
	out := service.AssistantEntry{Cards: []service.AssistantCard{}}
	err := s.DB.QueryRowContext(ctx, `SELECT a.id FROM platform_workspaces w
 JOIN platform_agents a ON a.workspace_id=w.id AND a.id=w.assistant_agent_id AND a.enabled
 WHERE w.id=$1 AND platform_agent_web_allowed(w.id,a.id,$2)`, workspace, actor).Scan(&out.AgentID)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM platform_assistant_provisioning p
 JOIN platform_members m ON m.workspace_id=p.workspace_id AND m.user_id=$2 AND m.status='active'
 WHERE p.workspace_id=$1 AND p.status='pending')`, workspace, actor).Scan(&out.Pending)
		return out, err
	}
	if err != nil {
		return out, err
	}
	ok, err := s.ToolAllowed(ctx, workspace, actor, out.AgentID, "demo", nil)
	if err != nil {
		return out, err
	}
	if ok {
		out.Cards = service.AssistantCards()
	}
	err = s.DB.QueryRowContext(ctx, `SELECT s.reset_version, COALESCE(a.market_onboarding_collapsed_version >= s.reset_version, false)
 FROM platform_market_onboarding_settings s
 JOIN platform_accounts a ON a.id=$1
 WHERE s.singleton`, actor).Scan(&out.OnboardingResetVersion, &out.OnboardingCollapsed)
	return out, err
}

func (s *HostedAssistantStore) ToolAllowed(ctx context.Context, w, actor, agent, key string, snapshot *service.ExecutionCapabilities) (bool, error) {
	var allowed bool
	if key != "demo" && key != "platform" {
		return false, nil
	}
	err := (&ModelStore{DB: s.DB}).WithWorkspace(ctx, w, func(raw service.ModelTx) error {
		m := raw.(*modelTx)
		id, err := assistantToolPackageID(ctx, m.tx, w, agent, key)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = authorizeSnapshotSource(ctx, m.tx, w, actor, agent); err != nil {
			return err
		}
		t := &packageTx{model: m}
		if snapshot != nil {
			found := false
			for _, old := range snapshot.Packages {
				if old.ID == id && old.AssistantToolSet == key {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}
		p, err := t.Get(ctx, agent, id)
		if err != nil {
			return err
		}
		allowed, err = t.PackageScopeAllows(ctx, p, actor)
		return err
	})
	return allowed, err
}

func assistantToolPackageID(ctx context.Context, tx *sql.Tx, w, agent, key string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT p.id FROM platform_capability_packages p
 JOIN platform_workspaces w ON w.id=p.workspace_id AND w.assistant_agent_id=p.agent_id
 JOIN platform_agents a ON a.id=p.agent_id AND a.enabled
 WHERE p.workspace_id=$1 AND p.agent_id=$2 AND p.assistant_tool_set=$3 AND p.enabled`, w, agent, key).Scan(&id)
	return id, err
}
