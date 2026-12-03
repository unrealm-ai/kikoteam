package controller

import (
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (s *Server) landingPageSettingsRoutes(m *http.ServeMux) {
	if s.LandingPage == nil {
		return
	}
	const path = "/api/v1/platform/landing-page-settings"
	m.HandleFunc("GET "+path, s.wrap("GET "+path, s.getLandingPageSettings))
	m.HandleFunc("PATCH "+path, s.wrap("PATCH "+path, s.patchLandingPageSettings))
}

func (s *Server) getLandingPageSettings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.LandingPage.Get(r.Context(), actor.ID)
	return out, http.StatusOK, err
}

func (s *Server) patchLandingPageSettings(w http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	var patch service.LandingPageSettingsPatch
	if err := decode(r, &patch); err != nil {
		return nil, 0, err
	}
	out, err := s.LandingPage.Save(r.Context(), actor.ID, patch)
	if err == nil && s.Logger != nil {
		s.Logger.InfoContext(r.Context(), "Platform landing page settings saved",
			"event", "platform.landing_page_updated",
			"trace_id", w.Header().Get("X-Request-ID"),
			"actor_id", actor.ID,
			"version", out.Version,
			"enabled", out.Enabled,
			"serve_at_root", out.ServeAtRoot,
			"path_suffix", out.PathSuffix,
			"html_bytes", len(out.HTML),
		)
	}
	return out, http.StatusOK, err
}
