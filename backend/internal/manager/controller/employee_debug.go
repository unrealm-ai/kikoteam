package controller

import (
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func (s *Server) employeeDebugRoutes(mux *http.ServeMux) {
	base := "/api/v1/workspaces/{workspace_id}/agents/{agent_id}/debug-tasks"
	mux.HandleFunc("GET "+base, s.wrap("listEmployeeDebugTasks", s.listEmployeeDebug))
	mux.HandleFunc("POST "+base, s.wrap("createEmployeeDebugTask", s.createEmployeeDebug))
}
func (s *Server) listEmployeeDebug(r *http.Request, actor string) (any, int, error) {
	if err := taskQuery(r, "cursor", "limit"); err != nil {
		return nil, 400, err
	}
	n, err := limit(r)
	if err != nil {
		return nil, 400, err
	}
	v, err := s.Service.EmployeeDebugTasks(r.Context(), workspace(r), actor, r.PathValue("agent_id"), r.URL.Query().Get("cursor"), n)
	return v, 200, err
}
func (s *Server) createEmployeeDebug(r *http.Request, actor string) (any, int, error) {
	var q service.EmployeeDebugInput
	if err := decode(r, &q); err != nil {
		return nil, 400, err
	}
	v, err := s.Service.CreateEmployeeDebug(r.Context(), workspace(r), actor, r.PathValue("agent_id"), q)
	return v, 201, err
}
