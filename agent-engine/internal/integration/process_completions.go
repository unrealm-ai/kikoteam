package integration

import (
	"context"
	"errors"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

// ReportProcessCompletions conveys terminal evidence from the Runner's private
// management plane. Only Manager decides whether the original session may wake.
func (b *Backend) ReportProcessCompletions(ctx context.Context, w repository.Work, completions []ProcessCompletion) ([]string, error) {
	body := struct {
		EngineID     string              `json:"engine_id"`
		AssignmentID string              `json:"assignment_id"`
		Generation   int64               `json:"generation"`
		Completions  []ProcessCompletion `json:"completions"`
	}{b.EngineID, w.AssignmentID, w.Generation, completions}
	var result struct {
		Acked []string `json:"acked"`
	}
	if err := b.Call(ctx, "POST", "/sessions/"+w.SessionID+"/process-completions", body, &result); err != nil {
		return nil, err
	}
	pending := make(map[string]bool, len(completions))
	for _, completion := range completions {
		pending[completion.ProcessID] = true
	}
	for _, id := range result.Acked {
		if !pending[id] {
			return nil, errors.New("invalid process completion acknowledgement")
		}
		delete(pending, id)
	}
	return result.Acked, nil
}
