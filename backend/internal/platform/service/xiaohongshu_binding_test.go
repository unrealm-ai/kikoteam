package service

import (
	"context"
	"errors"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

type xhsFixture struct {
	accounts []XiaohongshuBinding
	drafts   map[string]string
	live     map[string]xiaohongshu.Account
	scans    int
}

func (f *xhsFixture) List(context.Context, string, string, string) ([]XiaohongshuBinding, error) {
	return f.accounts, nil
}
func (f *xhsFixture) BeginScan(_ context.Context, w, agent, actor, id string) error {
	f.drafts[id] = w + ":" + agent + ":" + actor
	return nil
}
func (f *xhsFixture) CheckScan(_ context.Context, w, agent, actor, id string) error {
	if f.drafts[id] != w+":"+agent+":"+actor {
		return errors.New("wrong owner")
	}
	return nil
}
func (f *xhsFixture) Scan(_ context.Context, id string) (xiaohongshu.QRCode, error) {
	f.scans++
	return xiaohongshu.QRCode{ExpiresInSeconds: 240}, nil
}
func (f *xhsFixture) Account(_ context.Context, id string) (xiaohongshu.Account, error) {
	return f.live[id], nil
}

func TestXiaohongshuBinding(t *testing.T) {
	ctx := context.Background()
	w, agent, actor := NewID(), NewID(), NewID()
	f := &xhsFixture{drafts: map[string]string{}, live: map[string]xiaohongshu.Account{}}
	s := XiaohongshuBindingService{Store: f, Runtime: f}
	scan, err := s.Scan(ctx, w, agent, actor)
	if err != nil || f.scans != 1 {
		t.Fatalf("scan: %v", err)
	}
	f.live[scan.DraftID] = xiaohongshu.Account{LoggedIn: true, ID: "new-xhs-id", Name: "新的账号"}
	if _, err := s.ScanStatus(ctx, w, NewID(), actor, scan.DraftID, false); err == nil {
		t.Fatal("scan visible to another employee")
	}
	existing := NewID()
	f.accounts = []XiaohongshuBinding{{ID: existing, AccountID: "old-xhs-id"}}
	picks := []XiaohongshuAccountSelection{{BindingID: existing}, {DraftID: scan.DraftID, AccountID: "new-xhs-id"}}
	result, err := s.VerifyPackageBinding(ctx, w, agent, actor, picks)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := XiaohongshuPackageBindingFrom(result)
	if !ok || len(v.Existing) != 1 || v.Existing[0] != existing || len(v.New) != 1 || v.New[0].ID != scan.DraftID {
		t.Fatalf("bad multi-account selection: %#v", v)
	}
	picks[1].AccountID = "wrong-xhs-id"
	if _, err := s.VerifyPackageBinding(ctx, w, agent, actor, picks); err == nil {
		t.Fatal("changed identity accepted")
	}
}

func (f *xhsFixture) ScanProgress(ctx context.Context, id string, _ bool) (xiaohongshu.ScanProgress, error) {
	a, err := f.Account(ctx, id)
	phase := xiaohongshu.ScanWaiting
	if a.Verified() {
		phase = xiaohongshu.ScanReady
	}
	return xiaohongshu.ScanProgress{Phase: phase, Account: a}, err
}

type xhsWakeFixture struct {
	ready    bool
	requests int
	err      error
}

func (w *xhsWakeFixture) Ready(context.Context) bool { return w.ready }

func (w *xhsWakeFixture) Request() error {
	w.requests++
	return w.err
}

type blockedXHSBinding struct{ *xhsFixture }

func (b blockedXHSBinding) List(context.Context, string, string, string) ([]XiaohongshuBinding, error) {
	return nil, Fail("workspace_forbidden", 403, "forbidden")
}

func TestXiaohongshuScanWakesOnlyForAuthorizedColdRequests(t *testing.T) {
	ctx := context.Background()
	w, agent, actor := NewID(), NewID(), NewID()
	store := &xhsFixture{drafts: map[string]string{}}
	wake := &xhsWakeFixture{}
	s := XiaohongshuBindingService{Store: blockedXHSBinding{store}, Runtime: store, Wake: wake}
	if _, err := s.Scan(ctx, w, agent, actor); err == nil || wake.requests != 0 || len(store.drafts) != 0 {
		t.Fatalf("unauthorized request woke runtime: %v", err)
	}
	s.Store = store
	for i := 0; i < 6; i++ {
		if _, err := s.Scan(ctx, w, agent, actor); err == nil {
			t.Fatal("cold scan returned a draft")
		}
	}
	if wake.requests != 6 || store.scans != 0 || len(store.drafts) != 0 {
		t.Fatal("warming allocated a draft or attempted to fetch a QR code")
	}
	wake.ready = true
	qr, err := s.Scan(ctx, w, agent, actor)
	if err != nil || qr.DraftID == "" || store.scans != 1 || len(store.drafts) != 1 || wake.requests != 6 {
		t.Fatalf("ready scan did not run exactly once: %v", err)
	}
}
