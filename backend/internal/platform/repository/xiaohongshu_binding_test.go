package repository

import (
	"context"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

type xhsBindingRuntime struct {
	live map[string]xiaohongshu.Account
}

func (r *xhsBindingRuntime) Scan(context.Context, string) (xiaohongshu.QRCode, error) {
	return xiaohongshu.QRCode{ExpiresInSeconds: 240}, nil
}
func (r *xhsBindingRuntime) Account(_ context.Context, id string) (xiaohongshu.Account, error) {
	return r.live[id], nil
}

func TestXiaohongshuPackageMultiAccountPersistence(t *testing.T) {
	db, models, w, owner := modelFixture(t)
	ctx := context.Background()
	m := saveTestModel(t, models, w, owner)
	agents := &service.AgentService{Store: NewAgentStore(db)}
	a, err := agents.Create(ctx, w, owner, service.AgentCreate{Name: "XHS test", ModelProfileID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	other, err := agents.Create(ctx, w, owner, service.AgentCreate{Name: "Other", ModelProfileID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	store := &XiaohongshuBindingStore{DB: db}
	runtime := &xhsBindingRuntime{live: map[string]xiaohongshu.Account{}}
	binding := &service.XiaohongshuBindingService{Store: store, Runtime: runtime}
	packages := &service.PackageService{Store: NewPackageStore(db)}
	var selections []service.XiaohongshuAccountSelection
	for _, id := range []string{"xhs-A", "xhs-B"} {
		scan, err := binding.Scan(ctx, w, a.ID, owner)
		if err != nil {
			t.Fatal(err)
		}
		runtime.live[scan.DraftID] = xiaohongshu.Account{LoggedIn: true, ID: id, Name: id}
		selections = append(selections, service.XiaohongshuAccountSelection{DraftID: scan.DraftID, AccountID: id})
	}
	if found, err := store.List(ctx, w, a.ID, owner); err != nil || len(found) != 0 {
		t.Fatalf("unsaved scans were visible: %v, %v", found, err)
	}
	verified, err := binding.VerifyPackageBinding(ctx, w, a.ID, owner, selections)
	if err != nil {
		t.Fatal(err)
	}
	created, err := packages.Create(verified, w, owner, a.ID, service.PackageCreate{Name: "Two Accounts"})
	if err != nil || len(created.XiaohongshuBindingIDs) != 2 {
		t.Fatalf("multi-account save: %#v %v", created, err)
	}
	ref := []service.XiaohongshuAccountSelection{{BindingID: created.XiaohongshuBindingIDs[0]}}
	if _, err = binding.VerifyPackageBinding(ctx, w, other.ID, owner, ref); err == nil {
		t.Fatal("accepted cross-employee binding")
	}
	reuse, err := binding.VerifyPackageBinding(ctx, w, a.ID, owner, ref)
	if err != nil {
		t.Fatal(err)
	}
	second, err := packages.Create(reuse, w, owner, a.ID, service.PackageCreate{Name: "Reuse"})
	if err != nil || len(second.XiaohongshuBindingIDs) != 1 {
		t.Fatalf("reuse: %#v %v", second, err)
	}
	enabled := false
	disabled, err := packages.Update(ctx, w, owner, a.ID, created.ID, service.PackagePatch{Version: created.Version, Enabled: &enabled})
	if err != nil || disabled.Enabled || len(disabled.XiaohongshuBindingIDs) != 2 {
		t.Fatalf("disable cleared account links: %#v %v", disabled, err)
	}
	enabled = true
	reenabled, err := packages.Update(ctx, w, owner, a.ID, created.ID, service.PackagePatch{Version: disabled.Version, Enabled: &enabled})
	if err != nil || !reenabled.Enabled || len(reenabled.XiaohongshuBindingIDs) != 2 {
		t.Fatalf("re-enable did not restore links: %#v %v", reenabled, err)
	}
}

func (f *xhsBindingRuntime) ScanProgress(ctx context.Context, id string, _ bool) (xiaohongshu.ScanProgress, error) {
	a, err := f.Account(ctx, id)
	phase := xiaohongshu.ScanWaiting
	if a.Verified() {
		phase = xiaohongshu.ScanReady
	}
	return xiaohongshu.ScanProgress{Phase: phase, Account: a}, err
}
