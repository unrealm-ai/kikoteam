package controller

import (
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func (s *Server) processCompletions(r *http.Request) (any, int, error) {
	var b service.ProcessCompletionBatch
	if err := decode(r, &b); err != nil {
		return nil, 400, err
	}
	id := r.PathValue("session_id")
	if err := b.Validate(id); err != nil {
		return nil, 400, err
	}
	store, ok := s.Engines.(service.ProcessCompletionStore)
	if !ok {
		return nil, 503, service.Fail("dependency_unavailable", 503, "命令回告未接入")
	}
	acked, err := store.AcceptProcessCompletions(r.Context(), id, b)
	return map[string][]string{"acked": acked}, 200, err
}
