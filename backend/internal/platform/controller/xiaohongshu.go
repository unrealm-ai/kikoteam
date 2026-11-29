package controller

import "net/http"

const xhsScanRoute = "startXiaohongshuBinding"

func (s *Server) xiaohongshuRoutes(m *http.ServeMux) {
	if s.Xiaohongshu == nil {
		return
	}
	const base = "/api/v1/workspaces/{workspace_id}/agents/{agent_id}/plugins/xiaohongshu"
	m.HandleFunc("GET "+base+"/bindings", s.wrap("xiaohongshuBindings", s.xiaohongshuBindings))
	m.HandleFunc("POST "+base+"/scan", s.wrap(xhsScanRoute, s.xiaohongshuScan))
	m.HandleFunc("GET "+base+"/scan", s.wrap("xiaohongshuScanStatus", s.xiaohongshuScanStatus))
	m.HandleFunc("POST "+base+"/scan/retry", s.wrap("retryXiaohongshuBinding", s.xiaohongshuScanStatus))
}

func (s *Server) xiaohongshuBindings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	v, err := s.Xiaohongshu.List(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID)
	return v, 200, err
}

func (s *Server) xiaohongshuScan(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	v, err := s.Xiaohongshu.Scan(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID)
	return v, 200, err
}

func (s *Server) xiaohongshuScanStatus(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	v, err := s.Xiaohongshu.ScanStatus(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID, r.URL.Query().Get("draft_id"), r.Method == http.MethodPost)
	return v, 200, err
}
