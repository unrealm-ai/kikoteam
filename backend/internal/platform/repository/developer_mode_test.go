package repository

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestDeveloperModeLocalCodexConfigurationAndExecution(t *testing.T) {
	db, m, _, w, actor, piAgent, cookie := managerFixture(t)
	ctx := t.Context()
	settingStore := &DeveloperModeStore{DB: db}
	api := (&controller.Server{
		Auth:          &service.AuthService{Store: &AuthStore{DB: db}},
		DeveloperMode: &service.DeveloperModeService{Store: settingStore},
		Origin:        "https://example.test",
	}).Handler()
	call := func(method, body string, csrf bool, status int) (out service.DeveloperModeSettings) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/platform/developer-mode-settings", strings.NewReader(body))
		req.Header.Set("Cookie", cookie)
		if csrf {
			req.Header.Set("Origin", "https://example.test")
			req.Header.Set("X-CSRF-Protection", "1")
		}
		res := httptest.NewRecorder()
		api.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("want HTTP %d, got %d: %s", status, res.Code, res.Body)
		}
		if status == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	const off = `{"expected_version":0,"enabled":false}`
	call("GET", "", false, 403)
	call("PATCH", off, true, 403) // A workspace owner is not a platform admin.
	reviewExec(t, db, `UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor)
	call("PATCH", off, false, 403)
	call("PATCH", `{"expected_version":0}`, true, 400)
	if got := call("GET", "", false, 200); got != (service.DeveloperModeSettings{Enabled: true}) {
		t.Fatal(got)
	}

	models := &service.ModelService{
		Store: NewModelStore(db), LocalCodex: localCodexFixture{}, Prober: modelProbeStub{},
		Secret:            []byte(strings.Repeat("k", 40)),
		NormalizeEndpoint: func(_ string, url string) (string, error) { return url, nil },
	}
	local := service.ModelConfig{Name: "Local", Protocol: service.LocalCodexProtocol, ModelID: "gpt-test-sol"}
	probe := func(c service.ModelConfig) service.ModelTestReceipt {
		t.Helper()
		r, err := models.Test(ctx, w, actor, service.ModelTestRequest{ModelConfig: c})
		if err != nil || r.Receipt == "" {
			t.Fatal(r, err)
		}
		return r
	}
	save := func(c service.ModelConfig, r service.ModelTestReceipt) service.ModelProfile {
		t.Helper()
		p, err := models.Save(ctx, w, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: r.Receipt})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	model := save(local, probe(local))
	draft := local
	draft.Name = "Not saved yet"
	previousReceipt := probe(draft)
	agents := &service.AgentService{Store: NewAgentStore(db)}
	employee, err := agents.Create(ctx, w, actor, service.AgentCreate{Name: "Local employee", ModelProfileID: model.ID})
	if err != nil {
		t.Fatal(err)
	}
	createChat := func(agent string) manager.Session {
		t.Helper()
		c, err := m.CreateConversation(ctx, w, actor, manager.CreateConversation{AgentID: agent})
		if err != nil {
			t.Fatal(err)
		}
		s, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: c.ID, Mode: "chat"})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	chat := createChat(employee.ID)
	piChat := createChat(piAgent)
	input, _, err := m.SubmitInput(ctx, w, actor, chat.ID, manager.NewID(), "Already admitted input")
	if err != nil {
		t.Fatal(err)
	}
	store := m.Store.(*managerrepo.Store)
	engine := manager.NewID()
	if err := store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "developer-mode-test", Endpoint: "http://127.0.0.1:1", Capacity: 4}); err != nil {
		t.Fatal(err)
	}
	if err = store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	var assignment string
	var generation int64
	if err = db.QueryRow(`SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, chat.ID).Scan(&assignment, &generation); err != nil {
		t.Fatal(err)
	}
	turn := reviewStartTurn(t, db, w, chat.ID, input.ID, assignment, generation)
	if got := call("PATCH", off, true, 200); got != (service.DeveloperModeSettings{Version: 1, Enabled: false}) {
		t.Fatal(got)
	}
	call("PATCH", off, true, 409)

	const blocked = "local_codex_developer_mode_disabled"
	assertBlocked := func(err error) {
		t.Helper()
		var platformErr *service.Error
		var managerErr *manager.Error
		if !(errors.As(err, &platformErr) && platformErr.Code == blocked || errors.As(err, &managerErr) && managerErr.Code == blocked) {
			t.Fatalf("want %s, got %v", blocked, err)
		}
	}
	_, err = models.Test(ctx, w, actor, service.ModelTestRequest{ModelConfig: local})
	assertBlocked(err)
	_, err = models.Save(ctx, w, actor, "", service.ModelSaveRequest{ModelConfig: draft, TestReceipt: previousReceipt.Receipt})
	assertBlocked(err)
	_, err = models.Change(ctx, w, actor, model.ID, "status", model.Version, true)
	assertBlocked(err)
	_, err = agents.Create(ctx, w, actor, service.AgentCreate{Name: "Blocked employee", ModelProfileID: model.ID})
	assertBlocked(err)
	_, _, err = m.SubmitInput(ctx, w, actor, chat.ID, manager.NewID(), "A new steer request")
	assertBlocked(err)
	_, _, err = m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: chat.ConversationID, Mode: "task"})
	assertBlocked(err)
	_, err = models.RuntimeModelKey(ctx, w, actor, model.ID, model.Protocol, model.BaseURL, model.ModelID)
	assertBlocked(err)
	page, err := models.List(ctx, w, actor, 1, 20)
	if err != nil || page.DeveloperModeEnabled == nil || *page.DeveloperModeEnabled || page.Total != 2 {
		t.Fatalf("management keeps the local profile visible and shows the switch: %+v, %v", page, err)
	}
	choices, err := models.Selection(ctx, w, actor, 1, 20)
	if err != nil || choices.Total != 1 || choices.Items[0].Protocol == service.LocalCodexProtocol {
		t.Fatalf("disabled native models must not be selectable: %+v, %v", choices, err)
	}
	p, err := models.Get(ctx, w, actor, model.ID)
	if err != nil || !p.Enabled || p.Version != model.Version {
		t.Fatalf("model changed: %+v, %v", p, err)
	}
	a, err := agents.Get(ctx, w, actor, employee.ID)
	if err != nil || !a.Enabled || a.ModelAvailable || a.Harness != "codex" || a.ModelProfileID != model.ID || a.Version != employee.Version {
		t.Fatalf("employee configuration changed: %+v, %v", a, err)
	}
	var active string
	if err = db.QueryRow(`SELECT active_turn_id FROM manager_sessions WHERE id=$1`, chat.ID).Scan(&active); err != nil || active != turn {
		t.Fatalf("current turn was interrupted: %q, %v", active, err)
	}
	reviewFinishTurn(t, db, chat.ID, input.ID, turn)
	if _, _, err := m.SubmitInput(ctx, w, actor, piChat.ID, manager.NewID(), "Pi stays usable"); err != nil {
		t.Fatal(err)
	}
	apiModel := configForTest()
	apiModel.Name = "API Codex"
	apiModel.Protocol = "openai_responses"
	remote := save(apiModel, probe(apiModel))
	if a, err := agents.Create(ctx, w, actor, service.AgentCreate{Name: "API Codex employee", Harness: "codex", ModelProfileID: remote.ID}); err != nil || a.Harness != "codex" || !a.ModelAvailable {
		t.Fatalf("API Codex affected: %+v, %v", a, err)
	}

	if got := call("PATCH", `{"expected_version":1,"enabled":true}`, true, 200); got != (service.DeveloperModeSettings{Version: 2, Enabled: true}) {
		t.Fatal(got)
	}
	save(draft, previousReceipt) // The rejected save did not consume the receipt.
	if _, err := models.RuntimeModelKey(ctx, w, actor, model.ID, model.Protocol, model.BaseURL, model.ModelID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.SubmitInput(ctx, w, actor, chat.ID, manager.NewID(), "Same chat works again"); err != nil {
		t.Fatal(err)
	}
}

func TestDeveloperModeUpgradeDefaultsOn(t *testing.T) {
	const before = "000152_employee_owned_harness.sql"
	db, _, _, _ := modelFixtureThrough(t, before)
	applyTestMigrations(t, t.Context(), db, before, "")
	var enabled bool
	var version int
	if err := db.QueryRow(`SELECT enabled,version FROM platform_developer_mode_settings WHERE singleton`).Scan(&enabled, &version); err != nil || !enabled || version != 0 {
		t.Fatalf("default on after existing database upgrade: enabled=%t version=%d, %v", enabled, version, err)
	}
}
