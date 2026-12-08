package controller

import (
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"net/http"
	"slices"
	"time"
)

func (s *ChannelServer) triggerScheduleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/internal/v1/trigger-schedules/poll", s.wrap(func(r *http.Request) (any, error) {
		var q struct {
			Limit int `json:"limit"`
		}
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		store, ok := s.Manager.Store.(service.TriggerScheduleStore)
		if !ok {
			return nil, service.Fail("dependency_unavailable", 503, "定时服务不可用")
		}
		poll, err := store.PollTriggerSchedules(r.Context(), q.Limit)
		if err != nil || r.URL.Query().Get("include_chat") != "true" {
			return poll, err
		}
		if chat, ok := s.Manager.Store.(service.ChatScheduleStore); ok {
			items, e := chat.PollChatSchedules(r.Context(), poll.ServerTime, q.Limit)
			if e != nil {
				return poll, e
			}
			poll = mergeSchedulePoll(poll, items, q.Limit)
		}
		return poll, nil
	}))
	mux.HandleFunc("POST /api/internal/v1/trigger-schedules/{id}/tick", s.wrap(func(r *http.Request) (any, error) {
		var q service.TriggerScheduleTick
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		store, ok := s.Manager.Store.(service.TriggerScheduleStore)
		if !ok {
			return nil, service.Fail("dependency_unavailable", 503, "定时服务不可用")
		}
		started := time.Now()
		id := r.PathValue("id")
		var result service.TriggerScheduleResult
		var err error
		switch q.Kind {
		case "chat":
			result, err = s.Manager.TickChatSchedule(r.Context(), id, q)
		case "":
			result, err = store.TickTriggerSchedule(r.Context(), id, q)
		default:
			return nil, service.Fail("invalid_argument", 400, "不支持的定时来源")
		}
		s.logScheduleTick(r, id, q, started, result, err)
		return result, err
	}))
}

func (s *ChannelServer) logScheduleTick(r *http.Request, id string, tick service.TriggerScheduleTick, started time.Time, result service.TriggerScheduleResult, err error) {
	if s.Logger == nil || (err == nil && result.Status != "accepted" && result.Status != "skipped") {
		return
	}
	kind := tick.Kind
	if kind == "" {
		kind = "trigger"
	}
	fields := []any{"schedule_kind", kind, "version", tick.Version, "request_ms", time.Since(started).Milliseconds()}
	if service.ValidID(id) {
		fields = append(fields, "schedule_id", id)
	}
	if err != nil {
		// Never log unvalidated IDs, error bodies, or the original trigger input.
		s.Logger.WarnContext(r.Context(), "Schedule tick failed", append(fields, "event", "trigger.schedule_tick_failed")...)
		return
	}
	fields = append(fields, "event", "trigger.schedule_tick", "status", result.Status, "expected_due", tick.ExpectedDue,
		"due_to_receipt_ms", max(0, time.Since(tick.ExpectedDue).Milliseconds()))
	if receipt := result.Receipt; receipt != nil {
		fields = append(fields, "event_id", receipt.EventID, "task_id", receipt.TaskID, "session_id", receipt.SessionID,
			"input_id", receipt.InputID, "duplicate", receipt.Duplicate)
	}
	s.Logger.InfoContext(r.Context(), "Schedule occurrence settled", fields...)
}

func mergeSchedulePoll(p service.TriggerSchedulePoll, chat []service.TriggerScheduleItem, limit int) service.TriggerSchedulePoll {
	p.Items = append(p.Items, chat...)
	slices.SortFunc(p.Items, func(a, b service.TriggerScheduleItem) int {
		if order := a.NextDue.Compare(b.NextDue); order != 0 {
			return order
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	p.Items = p.Items[:min(limit, len(p.Items))]
	return p
}
