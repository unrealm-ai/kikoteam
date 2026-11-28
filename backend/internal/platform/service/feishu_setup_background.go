package service

import (
	"context"
	"sync"
	"time"
)

// AdvanceBackground discovers pending device codes from the database. Poll
// claims the row before making a provider call; restarts do not create a code.
func (s *FeishuSetupService) AdvanceBackground(ctx context.Context, onError func(error)) {
	if s.Provider == nil {
		return
	}
	store, ok := s.Store.(interface {
		DueFeishuDevicePolls(context.Context, time.Time) ([]FeishuRegistration, error)
	})
	if !ok {
		return
	}
	rows, err := store.DueFeishuDevicePolls(ctx, s.now())
	if err != nil {
		if ctx.Err() == nil {
			onError(err)
		}
		return
	}
	var work sync.WaitGroup
	for _, r := range rows {
		work.Go(func() {
			if r.State != "credentials_saved" {
				result, err := s.Poll(ctx, r.WorkspaceID, r.ActorID, r.AgentID, r.ID)
				if err != nil {
					if ctx.Err() == nil {
						onError(err)
					}
					return
				}
				if result.Registration == nil || result.Registration.State != "credentials_saved" {
					return
				}
			}
			if _, err := s.retry(ctx, r.WorkspaceID, r.ActorID, r.AgentID, r.ID, true); err != nil && ctx.Err() == nil {
				onError(err)
			}
		})
	}
	work.Wait()
}

func setupPending(state string) bool {
	return state == "starting" || state == "awaiting_confirmation" || state == "polling"
}

func (s *FeishuSetupService) checkActive(r FeishuRegistration) bool {
	_, local := s.activeChecks.Load(r.ID)
	return local || r.CheckLeaseUntil != nil && s.now().Before(*r.CheckLeaseUntil)
}

// AdvanceScheduledChecks resumes only persisted, safely repeatable checks.
// The per-registration lease is acquired by retry itself.
func (s *FeishuSetupService) AdvanceScheduledChecks(ctx context.Context, onError func(error)) {
	store, ok := s.Store.(interface {
		DueFeishuRegistrations(context.Context) ([]FeishuRegistration, error)
	})
	if !ok {
		return
	}
	rows, err := store.DueFeishuRegistrations(ctx)
	if err != nil {
		onError(err)
		return
	}
	var work sync.WaitGroup
	for _, r := range rows {
		work.Go(func() {
			_, err := s.retry(ctx, r.WorkspaceID, r.ActorID, r.AgentID, r.ID, true)
			if err != nil && ctx.Err() == nil {
				onError(err)
			}
		})
	}
	work.Wait()
}
