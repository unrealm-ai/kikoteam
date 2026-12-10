package controller

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type skillCapabilityFixture struct {
	cfg    service.HarnessConfig
	active string
	err    error
	calls  int
	service.CapabilityStore
}

func (f *skillCapabilityFixture) CapabilityContext(context.Context, service.DelegationIdentity) (service.HarnessConfig, string, string, error) {
	f.calls++
	return f.cfg, "synthetic-actor", f.active, f.err
}

func TestSkillCapabilityRejectsUnscopedStaleAndRestrictedInputs(t *testing.T) {
	active, skill, version := service.NewID(), service.NewID(), service.NewID()
	initial := service.HarnessConfig{Mode: "task", Configuration: service.Configuration{Harness: "codex"}}
	s := &Server{Runtime: &platform.RuntimeService{Skills: &platform.SkillService{}}}
	for _, tc := range []struct {
		name, signed, skill string
		configure           func(*skillCapabilityFixture)
		checks, status      int
	}{
		{name: "malformed id", signed: active, skill: "/etc/passwd", status: 400},
		{name: "no per-input credential", skill: skill, status: 403},
		{name: "stale input", signed: service.NewID(), skill: skill, checks: 1, status: 403},
		{name: "no package grants", signed: active, skill: skill, checks: 1, status: 403},
		{name: "review is restricted", signed: active, skill: skill, configure: func(f *skillCapabilityFixture) { f.cfg.WorkRole = "review" }, checks: 1, status: 403},
		{name: "correction is restricted", signed: active, skill: skill, configure: func(f *skillCapabilityFixture) { f.cfg.CardBoundaryCorrection = true }, checks: 1, status: 403},
		{name: "Pi credential not accepted for CX file handler", signed: active, skill: skill, configure: func(f *skillCapabilityFixture) { f.cfg.Configuration.Harness = "pi" }, checks: 1, status: 403},
		{name: "turn stopped", signed: active, skill: skill, configure: func(f *skillCapabilityFixture) { f.err = service.Fail("capability_forbidden", 403, "已停止") }, checks: 1, status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &skillCapabilityFixture{cfg: initial, active: active}
			if tc.configure != nil {
				tc.configure(f)
			}
			value, _, err := s.checkRuntimeSkill(httptest.NewRequest("POST", "/internal", nil), f, service.DelegationIdentity{}, tc.signed, tc.skill, version)
			var denied *service.Error
			if value != nil || !errors.As(err, &denied) || denied.Status != tc.status || f.calls != tc.checks {
				t.Fatalf("skill check result=%v error=%v context calls=%d", value, err, f.calls)
			}
		})
	}
}
