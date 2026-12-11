package service

import (
	"context"
	"encoding/hex"
	"net/url"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// LocalFirstRunEnabled applies only to the standard loopback Compose launcher.
// HTTP in the container listens on all interfaces, but the host port is bound
// to IPv4 loopback only. A deployment configured behind a proxy is not local.
func LocalFirstRunEnabled(origin, proxies, enabled string) bool {
	u, err := url.Parse(origin)
	return enabled == "1" && proxies == "" && err == nil && u.Scheme == "http" &&
		(u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") &&
		u.User == nil && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

const LocalFirstRunEmail = "kiko@localhost"
const LocalFirstRunPassword = "kikoadmin"

type LocalFirstRunStore interface {
	Initialize(context.Context, Account, Workspace, string, time.Time) (bool, error)
	SetCandidate(context.Context, string, string, string) error
	Redeem(context.Context, string, string, time.Time) error
	Offer(context.Context, string, string) (string, error)
	Claim(context.Context, string, string, string) (string, error)
	Release(context.Context, string, string, string) error
	Decline(context.Context, string, string) error
	Bind(context.Context, string, string, string, *CodexReasoning, time.Time) error
}

type LocalCodexDiscovery interface {
	DefaultModel(context.Context) (string, error)
}

type LocalFirstRun struct {
	Store     LocalFirstRunStore
	Discovery LocalCodexDiscovery
	Verifier  LocalCodexVerifier
}

func (s *LocalFirstRun) Initialize(ctx context.Context) (string, error) {
	// This preset is specific to the launcher-created loopback account. The
	// regular registration password policy and login path are unchanged.
	password, err := bcrypt.GenerateFromPassword([]byte(LocalFirstRunPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	raw, err := newToken()
	if err != nil {
		return "", err
	}
	a := Account{ID: NewID(), Name: "kiko", Email: LocalFirstRunEmail, PasswordHash: string(password)}
	w := personalWorkspace(a.Name)
	created, err := s.Store.Initialize(ctx, a, w, HashToken(raw), time.Now().Add(5*time.Minute))
	if err != nil || !created {
		return "", err
	}
	var candidate string
	if s.Discovery != nil {
		probe, cancel := context.WithTimeout(ctx, 25*time.Second)
		model, err := s.Discovery.DefaultModel(probe)
		cancel()
		if err == nil && validFirstRunModel(model) {
			candidate = model
		}
	}
	// Finalize even if discovery failed: no candidate means create the usual Pi assistant.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	return raw, s.Store.SetCandidate(finish, w.ID, a.ID, candidate)
}

func validFirstRunModel(model string) bool {
	return model != "" && len(model) <= 160
}

func (s *LocalFirstRun) Redeem(ctx context.Context, raw string) (string, error) {
	if len(raw) != 64 {
		return "", expiredFirstRunLink()
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return "", expiredFirstRunLink()
	}
	session, err := newToken()
	if err != nil {
		return "", err
	}
	return session, s.Store.Redeem(ctx, HashToken(raw), HashToken(session), time.Now().Add(30*24*time.Hour))
}

func expiredFirstRunLink() error {
	return Fail("local_first_run_login_invalid", 401, "本地自动登录链接无效或已过期")
}

func (s *LocalFirstRun) Decide(ctx context.Context, workspace, actor string, accept bool, selected string) error {
	if !accept {
		return s.Store.Decline(ctx, workspace, actor)
	}
	if selected != "" && !validFirstRunModel(selected) {
		return Fail("invalid_request", 400, "本地 Codex 模型 ID 无效")
	}
	if s.Verifier == nil {
		return Fail("local_first_run_offer_unavailable", 409, "本地 Codex 配置已处理或不可用")
	}
	lease := NewID()
	model, err := s.Store.Claim(ctx, workspace, actor, lease)
	if err != nil {
		return err
	}
	if model == "" {
		return Fail("local_first_run_offer_unavailable", 409, "本地 Codex 配置已处理或不可用")
	}
	if selected != "" {
		model = selected
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		// The lease is short and will expire after a failed release.
		_ = s.Store.Release(cleanup, workspace, actor, lease)
	}()
	// Verify checks that the signed-in Codex account currently advertises
	// the exact selection before doing a disposable connectivity test.
	reasoning, err := s.Verifier.Verify(ctx, model)
	if err != nil || reasoning == nil {
		return Fail("local_first_run_codex_failed", 422, "本地 Codex 连接测试失败")
	}
	return s.Store.Bind(ctx, workspace, actor, model, reasoning, time.Now().UTC())
}
