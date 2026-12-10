package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type LocalFirstRunStore struct{ Auth *AuthStore }

func (s *LocalFirstRunStore) Initialize(ctx context.Context, account service.Account, w service.Workspace, hash string, expiry time.Time) (bool, error) {
	tx, err := s.Auth.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit owns success.
	if err := lockAdminInitialization(ctx, tx); err != nil {
		return false, err
	}
	var empty bool
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT FROM platform_accounts)
 AND NOT EXISTS (SELECT FROM platform_admin_state WHERE singleton AND initialized_at IS NOT NULL)`).Scan(&empty); err != nil || !empty {
		return false, err
	}
	auth := &authTx{tx: tx, initCredits: s.Auth.InitCredits}
	if err := auth.CreateAccount(ctx, account); err != nil {
		return false, err
	}
	if err := auth.CreatePersonalWorkspace(ctx, account.ID, w); err != nil {
		return false, err
	}
	if err := claimInitialAdmin(ctx, tx, account.ID); err != nil {
		return false, err
	}
	// Give the short discovery a head start. If the launcher exits mid-probe,
	// normal provisioning resumes on its own rather than stranding the assistant.
	if _, err := tx.ExecContext(ctx, `UPDATE platform_assistant_provisioning
 SET next_attempt_at=now()+interval '2 minutes' WHERE workspace_id=$1`, w.ID); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO platform_local_first_run(account_id,workspace_id,login_hash,login_expires_at)
 VALUES($1,$2,$3,$4)`, account.ID, w.ID, hash, expiry)
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *LocalFirstRunStore) SetCandidate(ctx context.Context, w, actor, model string) error {
	if model == "" {
		return s.skip(ctx, w, actor, "unavailable")
	}
	result, err := s.Auth.DB.ExecContext(ctx, `WITH available AS (
 UPDATE platform_local_first_run SET model_id=$2
 WHERE singleton AND account_id=$1 AND choice='pending'
 AND EXISTS (SELECT FROM platform_developer_mode_settings WHERE singleton AND enabled)
 RETURNING workspace_id
 ) UPDATE platform_assistant_provisioning SET status='skipped'
 WHERE workspace_id IN (SELECT workspace_id FROM available) AND status='pending'`, actor, model)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return s.skip(ctx, w, actor, "unavailable")
	}
	return err
}

func (s *LocalFirstRunStore) Redeem(ctx context.Context, offer, session string, expiry time.Time) error {
	// Consumption and creating the HTTP session are one statement, so even
	// concurrent redemptions can never issue more than one cookie.
	result, err := s.Auth.DB.ExecContext(ctx, `WITH redeemed AS (
 UPDATE platform_local_first_run SET login_hash=NULL
 WHERE singleton AND login_hash=$1 AND login_expires_at>now()
 RETURNING account_id
 ) INSERT INTO platform_sessions(token_hash,account_id,expires_at)
 SELECT $2,account_id,$3 FROM redeemed`, offer, session, expiry)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return service.Fail("local_first_run_login_invalid", 401, "本地自动登录链接无效或已过期")
	}
	return err
}

const localOffer = `SELECT f.model_id FROM platform_local_first_run f
 JOIN platform_workspaces w ON w.id=f.workspace_id AND w.assistant_agent_id IS NULL
 JOIN platform_members m ON m.workspace_id=f.workspace_id AND m.user_id=f.account_id AND m.role='owner' AND m.status='active'
 JOIN platform_accounts owner ON owner.id=f.account_id AND owner.is_platform_admin
 WHERE f.singleton AND f.workspace_id=$1 AND f.account_id=$2 AND f.choice='pending'
 AND EXISTS(SELECT FROM platform_developer_mode_settings WHERE singleton AND enabled)`

func (s *LocalFirstRunStore) Offer(ctx context.Context, w, actor string) (string, error) {
	var model string
	err := s.Auth.DB.QueryRowContext(ctx, localOffer, w, actor).Scan(&model)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return model, err
}

func (s *LocalFirstRunStore) Claim(ctx context.Context, w, actor, lease string) (model string, err error) {
	err = NewModelStore(s.Auth.DB).WithWorkspace(ctx, w, func(t service.ModelTx) error {
		err := t.(*modelTx).tx.QueryRowContext(ctx, localOffer, w, actor).Scan(&model)
		if errors.Is(err, sql.ErrNoRows) || err == nil && model == "" {
			return nil
		}
		if err != nil {
			return err
		}
		return t.ClaimProbe(ctx, actor, lease, 55*time.Second)
	})
	return model, err
}

func (s *LocalFirstRunStore) Release(ctx context.Context, w, actor, lease string) error {
	return NewModelStore(s.Auth.DB).WithWorkspace(ctx, w, func(t service.ModelTx) error {
		return t.ReleaseProbe(ctx, actor, lease)
	})
}

func (s *LocalFirstRunStore) Decline(ctx context.Context, w, actor string) error {
	return s.skip(ctx, w, actor, "declined")
}

func (s *LocalFirstRunStore) skip(ctx context.Context, w, actor, choice string) error {
	return NewModelStore(s.Auth.DB).WithWorkspace(ctx, w, func(raw service.ModelTx) error {
		t := raw.(*modelTx)
		result, err := t.tx.ExecContext(ctx, `UPDATE platform_local_first_run SET choice=$3
 WHERE singleton AND workspace_id=$1 AND account_id=$2 AND choice='pending'`, w, actor, choice)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		return s.createAssistant(ctx, t, "")
	})
}

func (s *LocalFirstRunStore) createAssistant(ctx context.Context, t *modelTx, profile string) error {
	status, err := (&HostedAssistantStore{DB: s.Auth.DB}).provisionWithModel(ctx, t.tx, t.workspace, profile)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx, `UPDATE platform_assistant_provisioning SET status=$2 WHERE workspace_id=$1`, t.workspace, status)
	return err
}

func (s *LocalFirstRunStore) Bind(ctx context.Context, w, actor, model string, reasoning *service.CodexReasoning, tested time.Time) error {
	return NewModelStore(s.Auth.DB).WithWorkspace(ctx, w, func(raw service.ModelTx) error {
		t := raw.(*modelTx)
		var candidate string
		err := t.tx.QueryRowContext(ctx, localOffer+" FOR UPDATE OF f", w, actor).Scan(&candidate)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (candidate == "" || candidate != model) {
			return service.Fail("local_first_run_offer_unavailable", 409, "本地 Codex 配置已处理或不可用")
		}
		if err != nil {
			return err
		}
		if err := (&agentTx{model: t}).CheckNewLocalCodexBinding(ctx); err != nil {
			return err
		}
		p, err := t.firstRunModel(ctx, model, reasoning, tested)
		if err != nil {
			return err
		}
		if err := s.createAssistant(ctx, t, p.ID); err != nil {
			return err
		}
		_, err = t.tx.ExecContext(ctx, `UPDATE platform_local_first_run SET choice='bound' WHERE singleton`)
		return err
	})
}

func (t *modelTx) firstRunModel(ctx context.Context, model string, reasoning *service.CodexReasoning, tested time.Time) (service.ModelProfile, error) {
	p, err := scanModel(t.tx.QueryRowContext(ctx, `SELECT `+modelColumns+` FROM platform_model_profiles
 WHERE workspace_id=$1 AND protocol='codex_local' AND model_id=$2 ORDER BY enabled DESC,validated DESC,id LIMIT 1`, t.workspace, model))
	if err == nil {
		if !p.Enabled || !p.Validated {
			return p, service.Fail("model_unavailable", 409, "已配置的本地 Codex 模型未启用，不能自动绑定")
		}
		return p, nil
	}
	if !errors.Is(err, service.ErrWorkspaceMissing) {
		return p, err
	}
	p = service.ModelProfile{ID: service.NewID(), Name: model, Protocol: service.LocalCodexProtocol, ModelID: model,
		Enabled: true, Validated: true, Version: 1, CredentialRevision: 1, TestedAt: tested, VisionStatus: "unsupported", CodexReasoning: reasoning}
	return p, t.Save(ctx, p, true)
}
