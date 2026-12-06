package controller

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (s *Server) marketOnboardingRoutes(m *http.ServeMux) {
	if s.MarketOnboarding == nil {
		return
	}
	const collapsePath = "/api/v1/me/market-onboarding/collapse"
	const settingsPath = "/api/v1/platform/market-onboarding-settings"
	const resetPath = settingsPath + "/reset"
	m.HandleFunc("POST "+collapsePath, s.wrap("POST "+collapsePath, s.collapseMarketOnboarding))
	m.HandleFunc("GET "+settingsPath, s.wrap("GET "+settingsPath, s.getMarketOnboardingSettings))
	m.HandleFunc("POST "+resetPath, s.wrap("POST "+resetPath, s.resetMarketOnboardingSettings))
}

func decodeEmpty(r *http.Request) error {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return service.Fail("invalid_request", 400, "请求内容过大")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil || fields == nil || len(fields) > 0 {
		return service.Fail("invalid_request", 400, "请求参数无效")
	}
	return nil
}

func (s *Server) collapseMarketOnboarding(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	if err = decodeEmpty(r); err != nil {
		return nil, 0, err
	}
	out, err := s.MarketOnboarding.Collapse(r.Context(), actor.ID)
	return out, http.StatusOK, err
}

func (s *Server) getMarketOnboardingSettings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.MarketOnboarding.Get(r.Context(), actor.ID)
	return out, http.StatusOK, err
}

func (s *Server) resetMarketOnboardingSettings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	var req service.MarketOnboardingResetRequest
	if err = decode(r, &req); err != nil {
		return nil, 0, err
	}
	out, err := s.MarketOnboarding.Reset(r.Context(), actor.ID, req)
	return out, http.StatusOK, err
}
