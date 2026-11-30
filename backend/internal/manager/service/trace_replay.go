package service

import (
	"context"
	"time"
)

type ReplaySession struct {
	ID            string    `json:"id"`
	Mode          string    `json:"mode"`
	Title         string    `json:"title"`
	TaskID        string    `json:"task_id,omitempty"`
	SourceInputID string    `json:"source_input_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	NativeID      string    `json:"-"`
	Ambiguous     bool      `json:"-"`
}

type replayStore interface {
	ReplaySessions(context.Context, string, string, string, string, string) ([]ReplaySession, error)
}

type ReplayQuery struct {
	Kind, ID, Session string
	Offset            int64
}

type Replay struct {
	Sessions     []ReplaySession `json:"sessions"`
	Session      *ReplaySession  `json:"session,omitempty"`
	History      ReplayHistory   `json:"history"`
	MoreSessions bool            `json:"more_sessions,omitempty"`
}

// ReplayTrace authorizes the session through the original lookup on every page.
func (s *Service) ReplayTrace(ctx context.Context, w, actor string, q ReplayQuery) (Replay, error) {
	var out Replay
	if !ValidID(w) || !ValidID(actor) || !ValidID(q.ID) ||
		(q.Kind != "conversation" && q.Kind != "task" && q.Kind != "trigger") ||
		(q.Session != "" && !ValidID(q.Session)) || q.Offset < 0 || (q.Offset != 0 && q.Session == "") {
		return out, Fail("invalid_argument", 400, "Trace 查询参数无效")
	}
	store, ok := s.Store.(replayStore)
	if !ok {
		return out, Fail("dependency_unavailable", 503, "回放服务不可用")
	}
	sessions, err := store.ReplaySessions(ctx, w, actor, q.Kind, q.ID, q.Session)
	if err != nil {
		return out, err
	}
	out.Sessions = sessions
	out.History.State = "missing"
	if len(sessions) == 0 {
		return out, Fail("resource_not_found", 404, "未找到可回放的记录")
	}
	if len(sessions) > 100 {
		out.MoreSessions = true
		out.Sessions = sessions[:100]
	}
	selected := sessions[0]
	out.Session = &selected
	switch {
	case selected.Ambiguous:
		out.History.State = "ambiguous"
	case selected.NativeID != "":
		out.History, err = readReplay(ctx, s.ProjectRoot, w, selected, q.Offset)
		if err == nil && q.Kind == "trigger" && out.History.State == "ready" {
			// A competing trigger can append to a reused session while replay
			// is reading. Recheck the scope after taking the file snapshot.
			current, e := store.ReplaySessions(ctx, w, actor, q.Kind, q.ID, selected.ID)
			if e != nil {
				return Replay{}, e
			}
			if len(current) == 0 {
				return Replay{}, Fail("resource_not_found", 404, "未找到可回放的记录")
			}
			if current[0].Ambiguous {
				out.History = ReplayHistory{State: "ambiguous"}
			}
		}
	}
	return out, err
}
