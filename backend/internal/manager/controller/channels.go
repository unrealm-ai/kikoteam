package controller

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

type ChannelServer struct {
	Store     service.ChannelStore
	Manager   *service.Service
	Token     string
	Logger    *slog.Logger
	replyOnce sync.Once
	replyWake chan struct{}
	inboxOnce sync.Once
	inboxWake chan struct{}
}

func (s *ChannelServer) Routes(mux *http.ServeMux) {
	s.mediaRoutes(mux)
	s.reactionRoutes(mux)
	s.triggerScheduleRoutes(mux)
	s.sharedGroupHistoryRoutes(mux)
	s.notificationContextRoutes(mux)
	s.lifecycleRoutes(mux)
	s.humanNoticeRoutes(mux)
	mux.HandleFunc("POST /api/internal/v1/task-results/reconcile", s.wrap(s.reconcileReports))
	mux.HandleFunc("POST /api/internal/v1/channel-history/claim", s.wrap(func(r *http.Request) (any, error) {
		var v struct {
			Limit int `json:"limit"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		items, e := s.Store.ClaimChannelHistory(r.Context(), v.Limit)
		return map[string]any{"items": items}, e
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-history/{id}/authorize", s.wrap(func(r *http.Request) (any, error) {
		var v struct {
			LeaseToken string `json:"lease_token"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		return s.Store.AuthorizeChannelHistory(r.Context(), r.PathValue("id"), v.LeaseToken)
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-history/{id}/complete", s.wrap(func(r *http.Request) (any, error) {
		var v service.ChannelHistoryCompletion
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		e := s.Store.CompleteChannelHistory(r.Context(), r.PathValue("id"), v)
		if e == nil {
			s.WakeInbox()
		}
		return map[string]bool{"accepted": e == nil}, e
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-inbox", s.wrap(func(r *http.Request) (any, error) {
		var v service.ChannelInbound
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		receipt, err := s.Store.ReceiveChannel(r.Context(), v)
		if err == nil {
			s.WakeInbox()
		}
		return receipt, err
	}))

	mux.HandleFunc("POST /api/internal/v1/channel-delivery-queries/claim", s.wrap(func(r *http.Request) (any, error) {
		var v struct {
			Limit int `json:"limit"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		items, e := s.Store.ClaimChannelDeliveryQueries(r.Context(), v.Limit)
		return map[string]any{"items": items}, e
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-deliveries/claim", s.wrap(func(r *http.Request) (any, error) {
		var v struct {
			Limit int `json:"limit"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		ordered := r.Header.Get("X-Kiko-Delivery-Ordered-Lanes") == "1"
		items, e := s.Store.ClaimChannelDeliveries(r.Context(), v.Limit, r.Header.Get("X-Kiko-Delivery-Markdown") == "1", r.Header.Get("X-Kiko-Delivery-Media") == "1", r.Header.Get("X-Kiko-Delivery-Task-Detail") == "1", r.Header.Get("X-Kiko-Delivery-Task-Detail-Body") == "1", ordered)
		body := map[string]any{"items": items}
		if ordered {
			body["ordered_lanes"] = true
		}
		return body, e
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-deliveries/{id}/authorize", s.wrap(func(r *http.Request) (any, error) {
		var v struct {
			LeaseToken string `json:"lease_token"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		return s.Store.AuthorizeChannelDelivery(r.Context(), r.PathValue("id"), v.LeaseToken)
	}))
	mux.HandleFunc("POST /api/internal/v1/channel-deliveries/{id}/complete", s.wrap(func(r *http.Request) (any, error) {
		var v service.DeliveryCompletion
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		e := s.Store.CompleteChannelDelivery(r.Context(), r.PathValue("id"), v)
		return map[string]bool{"accepted": e == nil}, e
	}))
}
func (s *ChannelServer) wrap(op func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || len(s.Token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
			w.WriteHeader(401)
			return
		}
		limit := int64(1 << 20)
		if r.Pattern == "PUT /api/internal/v1/channel-media/{id}/{ordinal}" {
			limit = service.ChannelMediaUploadLimit + 1
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		v, e := op(r.WithContext(ctx))
		status := 200
		if e != nil {
			status = 503
			code := "dependency_unavailable"
			var problem *service.Error
			if errors.As(e, &problem) {
				status = problem.Status
				code = problem.Code
			}
			v = map[string]any{"error": map[string]string{"code": code}}
		}
		w.WriteHeader(status)
		if e = json.NewEncoder(w).Encode(v); e != nil && s.Logger != nil {
			s.Logger.Debug("Channel response closed", "event", "channel.response_closed")
		}
	}
}

// WakeReplies is a coalesced hint after commit. Periodic materialization
// still recovers missed hints and failures, including inbox rejections.
func (s *ChannelServer) WakeReplies() {
	s.initReplyWake()
	select {
	case s.replyWake <- struct{}{}:
	default:
	}
}
func (s *ChannelServer) initReplyWake() {
	s.replyOnce.Do(func() { s.replyWake = make(chan struct{}, 1) })
}
func (s *ChannelServer) runReplies(ctx context.Context) {
	s.initReplyWake()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if e := s.Store.MaterializeChannelReplies(ctx); e != nil && s.Logger != nil && ctx.Err() == nil {
			s.Logger.Warn("Channel replies pending", "event", "channel.reply_retry")
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		case <-s.replyWake:
		}
	}
}

func (s *ChannelServer) WakeInbox() {
	s.inboxOnce.Do(func() { s.inboxWake = make(chan struct{}, 1) })
	select {
	case s.inboxWake <- struct{}{}:
	default:
	}
}

func (s *ChannelServer) Run(ctx context.Context) {
	if len(s.Token) < 32 {
		return
	}
	replyDone := make(chan struct{})
	go func() {
		defer close(replyDone)
		s.runReplies(ctx)
	}()
	defer func() { <-replyDone }()
	s.WakeInbox() // Drain durable backlog on the first pass after a restart.
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.inboxWake:
		}
		s.drainInbox(ctx)
	}
}

func (s *ChannelServer) drainInbox(ctx context.Context) {
	step, supportsProgress := s.Store.(interface {
		ProcessChannelInboxOne(context.Context, *service.Service, bool) (bool, error)
	})
	for n := 0; n < 20 && ctx.Err() == nil; n++ {
		more, err := true, error(nil)
		if supportsProgress {
			more, err = step.ProcessChannelInboxOne(ctx, s.Manager, n == 0)
		} else {
			err = s.Store.ProcessChannelInbox(ctx, s.Manager)
		}
		if err != nil {
			if s.Logger != nil && ctx.Err() == nil {
				s.Logger.Warn("Channel inbox pending", "event", "channel.inbox_retry")
			}
			return
		}
		if !more {
			return
		}
	}
	if supportsProgress && ctx.Err() == nil {
		s.WakeInbox()
	}
}
