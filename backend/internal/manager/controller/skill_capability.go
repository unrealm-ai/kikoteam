package controller

import (
	"net/http"
	"slices"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

// CX reads Skill content in Engine rather than via the Pi filesystem mount.
// An earlier catalogue grant doesn't authorize this read after stop, revoke
// or an Input change. Never open caller-provided paths on Backend.
func (s *Server) checkRuntimeSkill(r *http.Request, store service.CapabilityStore, identity service.DelegationIdentity, signedInput, skillID, versionID string) (any, int, error) {
	if !service.ValidID(skillID) || !service.ValidID(versionID) {
		return nil, http.StatusBadRequest, service.Fail("invalid_argument", 400, "技能版本标识无效")
	}
	denied := service.Fail("capability_forbidden", 403, "当前输入无权读取该技能版本")
	if signedInput == "" || s.Runtime.Skills == nil {
		return nil, http.StatusForbidden, denied
	}
	cfg, actor, activeInput, err := store.CapabilityContext(r.Context(), identity)
	if err != nil {
		return nil, 0, err
	}
	if signedInput != activeInput || cfg.Configuration.Harness != "codex" || !cfg.EmployeeResourcesAllowed() || cfg.ReportOnly || cfg.ConfirmationOnly || cfg.CardBoundaryCorrection || cfg.WorkRole == "assignee" || cfg.WorkRole == "review" {
		return nil, http.StatusForbidden, denied
	}
	ctx := cfg.ExecutionContext(r.Context())
	packs, err := s.Runtime.Effective(ctx, cfg.WorkspaceID, actor, cfg.AgentID, cfg.Configuration.Capabilities)
	if err != nil {
		return nil, 0, err
	}
	pin := platform.PackageSkill{SkillID: skillID, VersionID: versionID}
	if !slices.ContainsFunc(packs, func(p platform.CapabilityPackage) bool { return slices.Contains(p.Skills, pin) }) {
		return nil, http.StatusForbidden, denied
	}
	if _, err := s.Runtime.Skills.RuntimeSkill(ctx, cfg.WorkspaceID, actor, pin); err != nil {
		return nil, 0, err
	}
	return map[string]bool{"allowed": true}, http.StatusOK, nil
}
