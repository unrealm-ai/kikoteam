package service

import (
	"context"
	"strings"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

const XiaohongshuPluginKey = "xiaohongshu"

type XiaohongshuBinding struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
}

type XiaohongshuBindingStore interface {
	List(context.Context, string, string, string) ([]XiaohongshuBinding, error)
	BeginScan(context.Context, string, string, string, string) error
	CheckScan(context.Context, string, string, string, string) error
}

type XiaohongshuRuntime interface {
	Scan(context.Context, string) (xiaohongshu.QRCode, error)
	Account(context.Context, string) (xiaohongshu.Account, error)
	ScanProgress(context.Context, string, bool) (xiaohongshu.ScanProgress, error)
}

type XiaohongshuRuntimeWake interface {
	Ready(context.Context) bool
	Request() error
}

type XiaohongshuBindingService struct {
	Store   XiaohongshuBindingStore
	Runtime XiaohongshuRuntime
	Wake    XiaohongshuRuntimeWake
}

type XiaohongshuScan struct {
	xiaohongshu.QRCode
	DraftID string `json:"draft_id"`
}

func (s *XiaohongshuBindingService) List(ctx context.Context, workspace, employee, actor string) ([]XiaohongshuBinding, error) {
	return s.Store.List(ctx, workspace, employee, actor)
}

func (s *XiaohongshuBindingService) Scan(ctx context.Context, workspace, employee, actor string) (XiaohongshuScan, error) {
	if s.Wake != nil && !s.Wake.Ready(ctx) {
		// List checks employee management without allocating a scan draft.
		// Cold-start retries must not consume the user's three draft slots.
		if _, err := s.Store.List(ctx, workspace, employee, actor); err != nil {
			return XiaohongshuScan{}, err
		}
		if err := s.Wake.Request(); err != nil {
			return XiaohongshuScan{}, Fail("xhs_unavailable", 503, "小红书服务暂未启动，请稍后重试")
		}
		return XiaohongshuScan{}, Fail("xhs_starting", 503, "正在启动小红书服务")
	}
	id := NewID()
	if err := s.Store.BeginScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuScan{}, err
	}
	qr, err := s.Runtime.Scan(ctx, id)
	if err != nil {
		return XiaohongshuScan{}, Fail("xhs_unavailable", 503, "小红书连接暂不可用，请稍后重试")
	}
	if err := s.Store.CheckScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuScan{}, err
	}
	return XiaohongshuScan{QRCode: qr, DraftID: id}, nil
}

type XiaohongshuScanStatus struct {
	XiaohongshuBinding
	Phase xiaohongshu.ScanPhase `json:"phase"`
}

func (s *XiaohongshuBindingService) ScanStatus(ctx context.Context, workspace, employee, actor, id string, retry bool) (XiaohongshuScanStatus, error) {
	if err := s.Store.CheckScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuScanStatus{}, err
	}
	p, err := s.Runtime.ScanProgress(ctx, id, retry)
	if err != nil {
		return XiaohongshuScanStatus{}, Fail("xhs_unavailable", 503, "暂时无法查询小红书扫码进度")
	}
	if err := s.Store.CheckScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuScanStatus{}, err
	}
	b := XiaohongshuBinding{ID: id}
	if p.Phase == xiaohongshu.ScanReady {
		b = xhsVerifiedAccount(id, p.Account)
		if b.AccountID == "" {
			p.Phase = xiaohongshu.ScanTimedOut
		}
	}
	return XiaohongshuScanStatus{XiaohongshuBinding: b, Phase: p.Phase}, nil
}

func (s *XiaohongshuBindingService) verifyScanForSave(ctx context.Context, workspace, employee, actor, id string) (XiaohongshuBinding, error) {
	if err := s.Store.CheckScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuBinding{}, err
	}
	a, err := s.Runtime.Account(ctx, id)
	if err != nil {
		return XiaohongshuBinding{}, Fail("xhs_unavailable", 503, "小红书连接暂不可用，请稍后重试")
	}
	if err := s.Store.CheckScan(ctx, workspace, employee, actor, id); err != nil {
		return XiaohongshuBinding{}, err
	}
	return xhsVerifiedAccount(id, a), nil
}

func xhsVerifiedAccount(id string, a xiaohongshu.Account) XiaohongshuBinding {
	if !a.Verified() || len([]rune(a.ID)) > 256 {
		return XiaohongshuBinding{ID: id}
	}
	name := []rune(a.Name)
	if len(name) > 256 {
		name = name[:256]
	}
	return XiaohongshuBinding{ID: id, AccountID: a.ID, AccountName: string(name)}
}

type XiaohongshuAccountSelection struct {
	BindingID string `json:"binding_id,omitempty"`
	DraftID   string `json:"draft_id,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

type xiaohongshuSaveKey struct{}

type XiaohongshuPackageBinding struct {
	Workspace, Employee, Actor string
	Existing                   []string
	New                        []XiaohongshuBinding
}

func (s *XiaohongshuBindingService) VerifyPackageBinding(ctx context.Context, workspace, employee, actor string, selections []XiaohongshuAccountSelection) (context.Context, error) {
	if len(selections) > 10 || !ValidWorkspaceSubject(employee) || (s == nil && len(selections) != 0) {
		return ctx, Fail("xhs_selection_invalid", 400, "仅支持为员工选择最多 10 个小红书账号")
	}
	v := XiaohongshuPackageBinding{Workspace: workspace, Employee: employee, Actor: actor}
	if len(selections) != 0 {
		existing, err := s.Store.List(ctx, workspace, employee, actor)
		if err != nil {
			return ctx, err
		}
		known := map[string]string{}
		for _, b := range existing {
			known[b.ID] = b.AccountID
		}
		used := map[string]bool{}
		for _, pick := range selections {
			accountID, exists := known[pick.BindingID]
			if exists && pick.DraftID == "" && pick.AccountID == "" && !used[accountID] {
				v.Existing = append(v.Existing, pick.BindingID)
				used[accountID] = true
				continue
			}
			if pick.BindingID != "" || !ValidWorkspaceSubject(pick.DraftID) || strings.TrimSpace(pick.AccountID) == "" || used[pick.AccountID] {
				return ctx, Fail("xhs_selection_invalid", 400, "请核对所选小红书账号")
			}
			b, err := s.verifyScanForSave(ctx, workspace, employee, actor, pick.DraftID)
			if err != nil {
				return ctx, err
			}
			if b.AccountID != pick.AccountID {
				return ctx, Fail("xhs_account_changed", 409, "小红书扫码账号已变化，请重新核对")
			}
			v.New = append(v.New, b)
			used[b.AccountID] = true
		}
	}
	return context.WithValue(ctx, xiaohongshuSaveKey{}, v), nil
}

func XiaohongshuPackageBindingFrom(ctx context.Context) (XiaohongshuPackageBinding, bool) {
	v, ok := ctx.Value(xiaohongshuSaveKey{}).(XiaohongshuPackageBinding)
	return v, ok
}
