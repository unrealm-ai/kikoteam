package controller

import (
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (s *Server) developerModeRoutes(m *http.ServeMux) {
	if s.DeveloperMode == nil {
		return
	}
	const path = "/api/v1/platform/developer-mode-settings"
	m.HandleFunc("GET "+path, s.wrap("GET "+path, s.getDeveloperMode))
	m.HandleFunc("PATCH "+path, s.wrap("PATCH "+path, s.patchDeveloperMode))
}

func (s *Server) getDeveloperMode(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.DeveloperMode.Get(r.Context(), actor.ID)
	return out, http.StatusOK, err
}

func (s *Server) patchDeveloperMode(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	actor, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	var patch service.DeveloperModePatch
	if err := decode(r, &patch); err != nil {
		return nil, 0, err
	}
	out, err := s.DeveloperMode.Save(r.Context(), actor.ID, patch)
	return out, http.StatusOK, err
}
