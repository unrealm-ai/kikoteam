package controller

import (
	"net/http"
	"strconv"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func (s *Server) traceReplay(r *http.Request, actor string) (any, int, error) {
	if err := taskQuery(r, "kind", "id", "session", "offset"); err != nil {
		return nil, 400, err
	}
	v := r.URL.Query()
	q := service.ReplayQuery{Kind: v.Get("kind"), ID: v.Get("id"), Session: v.Get("session")}
	if value := v.Get("offset"); value != "" {
		offset, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil, 400, service.Fail("invalid_argument", 400, "回放位置无效")
		}
		q.Offset = offset
	}
	out, err := s.Service.ReplayTrace(r.Context(), workspace(r), actor, q)
	return out, 200, err
}
