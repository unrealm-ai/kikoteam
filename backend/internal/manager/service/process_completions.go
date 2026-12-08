package service

import "context"

type ProcessCompletion struct {
	ProcessID    string `json:"process_id"`
	OriginTurnID string `json:"origin_turn_id"`
	Outcome      string `json:"outcome"`
	ExitCode     *int   `json:"exit_code,omitempty"`
}

type ProcessCompletionBatch struct {
	EngineID     string              `json:"engine_id"`
	AssignmentID string              `json:"assignment_id"`
	Generation   int64               `json:"generation"`
	Completions  []ProcessCompletion `json:"completions"`
}

type ProcessCompletionStore interface {
	AcceptProcessCompletions(context.Context, string, ProcessCompletionBatch) ([]string, error)
}

func (b ProcessCompletionBatch) Validate(session string) error {
	if !ValidID(session) || !ValidID(b.EngineID) || !ValidID(b.AssignmentID) || b.Generation < 1 || len(b.Completions) == 0 || len(b.Completions) > 16 {
		return Fail("invalid_argument", 400, "命令回告批次无效")
	}
	seen := make(map[string]bool, len(b.Completions))
	for _, c := range b.Completions {
		if !ValidID(c.ProcessID) || !ValidID(c.OriginTurnID) || seen[c.ProcessID] || !c.validOutcome() {
			return Fail("invalid_argument", 400, "命令回告记录无效")
		}
		seen[c.ProcessID] = true
	}
	return nil
}

func (c ProcessCompletion) validOutcome() bool {
	if c.ExitCode != nil && (*c.ExitCode < 0 || *c.ExitCode > 255) {
		return false
	}
	switch c.Outcome {
	case "succeeded":
		return c.ExitCode != nil && *c.ExitCode == 0
	case "failed":
		return c.ExitCode == nil || *c.ExitCode != 0
	case "timed_out", "cancelled":
		return true
	case "unknown":
		return c.ExitCode == nil
	default:
		return false
	}
}
