package controller

import (
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"net/http"
)

func (s *Server) workspaceMCPRoutes(m *http.ServeMux) {
	if s.WorkspaceMCP == nil {
		return
	}
	const base = "/api/v1/workspaces/{workspace_id}/mcp-link"
	for pattern, action := range map[string]string{"GET " + base: "status", "PUT " + base: "create", "POST " + base + "/reveal": "reveal", "POST " + base + "/rotate": "rotate", "DELETE " + base: "delete"} {
		m.HandleFunc(pattern, s.wrap(pattern, func(_ http.ResponseWriter, r *http.Request) (any, int, error) {
			a, e := s.Auth.Me(r.Context(), token(r))
			if e != nil {
				return nil, 0, e
			}
			var b struct {
				Version *int64 `json:"version"`
			}
			var v int64
			if action != "status" {
				if e = decode(r, &b); e != nil {
					return nil, 0, e
				}
				if b.Version == nil || *b.Version < 0 {
					return nil, 0, service.Fail("invalid_version", 400, "需要当前链接版本")
				}
				v = *b.Version
			}
			result, e := s.WorkspaceMCP.Manage(r.Context(), r.PathValue("workspace_id"), a.ID, action, v)
			return result, 200, e
		}))
	}
}
