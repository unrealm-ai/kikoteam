package repository

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestMarketOnboardingCollapseAndGlobalReset(t *testing.T) {
	db, _, _, workspace1, actor, _, cookie := managerFixture(t)
	ctx := t.Context()
	assistants := &HostedAssistantStore{DB: db}
	onboardingStore := &MarketOnboardingSettingsStore{DB: db}
	wsService := &service.WorkspaceService{Store: NewWorkspaceStore(db)}
	workspace2, err := wsService.Create(ctx, actor, "Second Workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	for {
		worked, err := assistants.ProvisionNext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	otherUser := service.NewID()
	insertWorkspaceAccount(t, db, otherUser, "onboarding-peer@example.test")
	reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, workspace1, otherUser)

	api := (&controller.Server{
		Auth:             &service.AuthService{Store: &AuthStore{DB: db}},
		Assistants:       assistants,
		MarketOnboarding: &service.MarketOnboardingSettingsService{Store: onboardingStore},
		Origin:           "https://kikoteam.com",
	}).Handler()

	callRaw := func(method, path, body, authCookie string, csrf bool, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if authCookie != "" {
			r.Header.Set("Cookie", authCookie)
		}
		if csrf {
			r.Header.Set("Origin", "https://kikoteam.com")
			r.Header.Set("X-CSRF-Protection", "1")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	errorCode := func(raw []byte) string {
		t.Helper()
		var payload struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Error.Code
	}
	readEntry := func(workspaceID string) service.AssistantEntry {
		t.Helper()
		raw := callRaw(http.MethodGet, "/api/v1/workspaces/"+workspaceID+"/assistant", "", cookie, false, http.StatusOK)
		var out service.AssistantEntry
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	const collapsePath = "/api/v1/me/market-onboarding/collapse"
	const settingsPath = "/api/v1/platform/market-onboarding-settings"
	const resetPath = settingsPath + "/reset"

	// Unauthenticated callers are rejected.
	callRaw(http.MethodPost, collapsePath, "", "", true, http.StatusUnauthorized)
	callRaw(http.MethodGet, settingsPath, "", "", false, http.StatusUnauthorized)
	callRaw(http.MethodPost, resetPath, `{"expected_version":0}`, "", true, http.StatusUnauthorized)

	// Cookie-authenticated writes require CSRF protection.
	callRaw(http.MethodPost, collapsePath, "", cookie, false, http.StatusForbidden)

	// Non-admins cannot read or reset global onboarding settings.
	if code := errorCode(callRaw(http.MethodGet, settingsPath, "", cookie, false, http.StatusForbidden)); code != "platform_admin_required" {
		t.Fatalf("unexpected code: %s", code)
	}
	if code := errorCode(callRaw(http.MethodPost, resetPath, `{"expected_version":0}`, cookie, true, http.StatusForbidden)); code != "platform_admin_required" {
		t.Fatalf("unexpected code: %s", code)
	}

	// Invalid bodies on collapse are rejected.
	for _, bad := range []string{`{"extra":true}`, `not-json`, `null`, `[]`} {
		callRaw(http.MethodPost, collapsePath, bad, cookie, true, http.StatusBadRequest)
	}

	// Default entry is expanded at reset version 0 across both workspaces.
	for _, wsID := range []string{workspace1, workspace2.ID} {
		entry := readEntry(wsID)
		if entry.AgentID == "" || len(entry.Cards) != 3 || entry.OnboardingCollapsed || entry.OnboardingResetVersion != 0 {
			t.Fatalf("expected expanded initial onboarding for %s, got %+v", wsID, entry)
		}
	}

	// Collapsing with empty body persists per-account across all workspaces and is idempotent with {}.
	for _, body := range []string{"", "{}"} {
		raw := callRaw(http.MethodPost, collapsePath, body, cookie, true, http.StatusOK)
		var res service.MarketOnboardingCollapseResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		if !res.Collapsed || res.ResetVersion != 0 {
			t.Fatalf("unexpected collapse result: %+v", res)
		}
	}
	for _, wsID := range []string{workspace1, workspace2.ID} {
		entry := readEntry(wsID)
		if !entry.OnboardingCollapsed || entry.OnboardingResetVersion != 0 || len(entry.Cards) != 3 {
			t.Fatalf("expected collapsed onboarding for %s, got %+v", wsID, entry)
		}
	}
	// Another account in the same workspace remains expanded.
	peerEntry, err := assistants.Entry(ctx, workspace1, otherUser)
	if err != nil || peerEntry.OnboardingCollapsed || peerEntry.OnboardingResetVersion != 0 || len(peerEntry.Cards) != 3 {
		t.Fatalf("peer onboarding should stay expanded: %+v err=%v", peerEntry, err)
	}

	// Promote actor to platform admin and inspect global reset settings.
	reviewExec(t, db, `UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor)
	callRaw(http.MethodPost, resetPath, `{"expected_version":0}`, cookie, false, http.StatusForbidden)
	var settings service.MarketOnboardingSettings
	if err := json.Unmarshal(callRaw(http.MethodGet, settingsPath, "", cookie, false, http.StatusOK), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.ResetVersion != 0 || settings.ResetAt != nil {
		t.Fatalf("expected initial reset state, got %+v", settings)
	}

	// Invalid reset payloads return 400.
	for _, bad := range []string{`{}`, `{"expected_version":-1}`, `{"expected_version":0,"extra":1}`, `{"expected_version":null}`} {
		callRaw(http.MethodPost, resetPath, bad, cookie, true, http.StatusBadRequest)
	}

	// Global reset bumps version to 1 with UTC timestamp and re-opens collapsed onboarding.
	rawReset := callRaw(http.MethodPost, resetPath, `{"expected_version":0}`, cookie, true, http.StatusOK)
	var resetOne service.MarketOnboardingSettings
	if err := json.Unmarshal(rawReset, &resetOne); err != nil {
		t.Fatal(err)
	}
	if resetOne.ResetVersion != 1 || resetOne.ResetAt == nil || resetOne.ResetAt.Location() != time.UTC {
		t.Fatalf("unexpected reset result: %+v", resetOne)
	}
	// Stale expected_version returns 409 conflict without incrementing.
	if code := errorCode(callRaw(http.MethodPost, resetPath, `{"expected_version":0}`, cookie, true, http.StatusConflict)); code != "market_onboarding_settings_version_conflict" {
		t.Fatalf("expected conflict code, got %s", code)
	}
	for _, wsID := range []string{workspace1, workspace2.ID} {
		entry := readEntry(wsID)
		if entry.OnboardingCollapsed || entry.OnboardingResetVersion != 1 {
			t.Fatalf("expected re-opened onboarding after global reset for %s, got %+v", wsID, entry)
		}
	}

	// Account can collapse again at version 1 and re-opens on version 2.
	var collapseV1 service.MarketOnboardingCollapseResult
	if err := json.Unmarshal(callRaw(http.MethodPost, collapsePath, "", cookie, true, http.StatusOK), &collapseV1); err != nil {
		t.Fatal(err)
	}
	if !collapseV1.Collapsed || collapseV1.ResetVersion != 1 {
		t.Fatalf("unexpected v1 collapse: %+v", collapseV1)
	}
	if entry := readEntry(workspace1); !entry.OnboardingCollapsed || entry.OnboardingResetVersion != 1 {
		t.Fatalf("expected collapsed at v1, got %+v", entry)
	}
	var resetTwo service.MarketOnboardingSettings
	if err := json.Unmarshal(callRaw(http.MethodPost, resetPath, `{"expected_version":1}`, cookie, true, http.StatusOK), &resetTwo); err != nil {
		t.Fatal(err)
	}
	if resetTwo.ResetVersion != 2 || resetTwo.ResetAt == nil {
		t.Fatalf("unexpected v2 reset: %+v", resetTwo)
	}
	if entry := readEntry(workspace1); entry.OnboardingCollapsed || entry.OnboardingResetVersion != 2 {
		t.Fatalf("expected re-opened at v2, got %+v", entry)
	}
}

func TestMarketOnboardingConcurrentCollapseAndReset(t *testing.T) {
	db, _, _, workspace, admin, _, _ := managerFixture(t)
	ctx := t.Context()
	reviewExec(t, db, `UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, admin)
	peer := service.NewID()
	insertWorkspaceAccount(t, db, peer, "concurrent-peer@example.test")
	reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, workspace, peer)

	assistants := &HostedAssistantStore{DB: db}
	for {
		worked, err := assistants.ProvisionNext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	store := &MarketOnboardingSettingsStore{DB: db}

	for round := int64(0); round < 8; round++ {
		var wg sync.WaitGroup
		errs := make(chan error, 3)
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, err := store.CollapseAccount(ctx, admin)
			if err != nil {
				errs <- err
			}
		}()
		go func() {
			defer wg.Done()
			_, err := store.CollapseAccount(ctx, peer)
			if err != nil {
				errs <- err
			}
		}()
		go func(expected int64) {
			defer wg.Done()
			_, err := store.ResetAdmin(ctx, admin, expected)
			if err != nil {
				errs <- err
			}
		}(round)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("round %d concurrent failure (possible deadlock): %v", round, err)
		}
		for _, userID := range []string{admin, peer} {
			var collapsedVersion int64
			if err := db.QueryRowContext(ctx, `SELECT market_onboarding_collapsed_version FROM platform_accounts WHERE id=$1`, userID).Scan(&collapsedVersion); err != nil {
				t.Fatal(err)
			}
			entry, err := assistants.Entry(ctx, workspace, userID)
			if err != nil {
				t.Fatal(err)
			}
			wantCollapsed := collapsedVersion >= round+1
			if entry.OnboardingResetVersion != round+1 || entry.OnboardingCollapsed != wantCollapsed {
				t.Fatalf("round %d user %s: collapsedVersion=%d entry=%+v", round, userID, collapsedVersion, entry)
			}
		}
	}
}
