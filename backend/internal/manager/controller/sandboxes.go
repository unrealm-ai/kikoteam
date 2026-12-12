package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

func (s *Server) runnerToken(id, engine, generation string) string {
	mac := hmac.New(sha256.New, []byte(s.EngineToken))
	scope := "runner-config:" + id + ":" + engine
	if generation != "" {
		scope += ":" + generation
	}
	mac.Write([]byte(scope))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (s *Server) sandboxes(r *http.Request) (any, int, error) {
	engine := r.PathValue("engine_id")
	if !service.ValidID(engine) {
		return nil, 400, service.Fail("invalid_argument", 400, "Engine 标识无效")
	}
	out, err := s.Engines.Sandboxes(r.Context(), engine, "")
	for i := range out {
		out[i].ConfigToken = s.runnerToken(out[i].ID, engine, runnerGeneration(out[i]))
	}
	return map[string]any{"items": out}, 200, err
}
func runnerGeneration(v environment.Descriptor) string {
	if v.Mode == environment.Podman {
		return strconv.FormatInt(v.Generation, 10)
	}
	return ""
}
func (s *Server) sandboxConfig(r *http.Request) (any, int, error) {
	id, engine := r.PathValue("environment_id"), r.URL.Query().Get("engine_id")
	if !service.ValidID(id) || !service.ValidID(engine) {
		return nil, 400, service.Fail("invalid_argument", 400, "环境身份无效")
	}
	start := time.Now()
	items, err := s.Engines.Sandboxes(r.Context(), engine, id)
	scopeMS := time.Since(start).Milliseconds()
	outcome := "not_found"
	sessionCount := 0
	defer func() {
		if s.Logger != nil {
			s.Logger.InfoContext(r.Context(), "Runner scope timing", "event", "engine.sandbox_config_stages",
				"sandbox_id", id, "engine_id", engine, "outcome", outcome, "sandbox_count", len(items),
				"session_count", sessionCount, "scope_ms", scopeMS, "elapsed_ms", time.Since(start).Milliseconds())
		}
	}()
	if err != nil {
		outcome = "failed"
		return nil, 0, err
	}
	for _, v := range items {
		if v.ID == id && !v.Released() && runnerGeneration(v) == r.URL.Query().Get("instance_generation") {
			outcome, sessionCount = "ready", len(v.Sessions)
			return v, 200, nil
		}
	}
	return nil, 404, service.Fail("resource_not_found", 404, "环境不存在或不属于当前 Engine")
}
func (s *Server) sandboxState(r *http.Request) (any, int, error) {
	var in environment.Report
	if err := decode(r, &in); err != nil {
		return nil, 400, err
	}
	if !service.ValidID(in.EngineID) || !service.ValidID(r.PathValue("environment_id")) || in.Generation < 0 || len(in.ProviderID) > 256 || (in.State != "preparing" && in.State != "ready" && in.State != "stopped" && in.State != "unknown" && in.State != "lost") {
		return nil, 400, service.Fail("invalid_argument", 400, "环境状态无效")
	}
	err := s.Engines.ReportEnvironment(r.Context(), r.PathValue("environment_id"), in)
	return map[string]bool{"accepted": err == nil}, 200, err
}
