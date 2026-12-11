package repository

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type firstRunProbe struct {
	discover, verify int
	noModel, fail    bool
}

func (p *firstRunProbe) DefaultModel(context.Context) (string, error) {
	p.discover++
	if p.noModel {
		return "", errors.New("not signed in")
	}
	return "test-sol", nil
}

func (p *firstRunProbe) Verify(_ context.Context, id string) (*service.CodexReasoning, error) {
	p.verify++
	if p.fail || id != "test-sol" && id != "test-astra" {
		return nil, errors.New("model unavailable")
	}
	return &service.CodexReasoning{Default: "medium", Options: []string{"medium"}}, nil
}

func TestLocalFirstRunHTTP(t *testing.T) {
	for _, action := range []string{"accept", "decline", "not signed in", "existing"} {
		t.Run(action, func(t *testing.T) {
			ctx, db := t.Context(), workspaceTestDB(t)
			auth := &AuthStore{DB: db}
			probe := &firstRunProbe{noModel: action == "not signed in"}
			store := &LocalFirstRunStore{Auth: auth}
			first := &service.LocalFirstRun{Store: store, Discovery: probe, Verifier: probe}
			if action == "existing" {
				insertWorkspaceAccount(t, db, service.NewID(), "existing@example.test")
				raw, err := first.Initialize(ctx)
				if err != nil || raw != "" || probe.discover != 0 {
					t.Fatalf("existing database entered setup: discover=%d err=%v", probe.discover, err)
				}
				return
			}
			raw, err := first.Initialize(ctx)
			if err != nil || len(raw) != 64 || probe.discover != 1 || probe.verify != 0 {
				t.Fatalf("first run not discovered: discover=%d verify=%d err=%v", probe.discover, probe.verify, err)
			}
			var w string
			if err := db.QueryRow("SELECT workspace_id FROM platform_local_first_run").Scan(&w); err != nil {
				t.Fatal(err)
			}
			check := func(count int, protocol, state string) {
				t.Helper()
				var gotCount int
				var gotHarness, gotChoice string
				if err := db.QueryRow(`SELECT (SELECT count(*) FROM platform_model_profiles WHERE workspace_id=f.workspace_id),COALESCE(a.harness,''),f.choice
 FROM platform_local_first_run f JOIN platform_workspaces w ON w.id=f.workspace_id LEFT JOIN platform_agents a ON a.id=w.assistant_agent_id`).Scan(&gotCount, &gotHarness, &gotChoice); err != nil {
					t.Fatal(err)
				}
				if gotCount != count || gotHarness != protocol || gotChoice != state {
					t.Fatalf("models=%d harness=%s choice=%s; wanted %d %s %s", gotCount, gotHarness, gotChoice, count, protocol, state)
				}
			}
			const origin = "http://localhost:18080"
			h := (&controller.Server{Auth: &service.AuthService{Store: auth}, Origin: origin,
				LocalFirstRun: first, Assistants: &HostedAssistantStore{DB: db}, Workspaces: &service.WorkspaceService{Store: NewWorkspaceStore(db)}}).Handler()
			request := func(method, path, body, cookie, from string, status int) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
				req.Header.Set("Origin", from)
				req.Header.Set("X-CSRF-Protection", "1")
				if cookie != "" {
					req.Header.Set("Cookie", cookie)
				}
				result := httptest.NewRecorder()
				h.ServeHTTP(result, req)
				if result.Code != status {
					t.Fatalf("%s %s: %d, want %d (%s)", method, path, result.Code, status, result.Body)
				}
				return result
			}
			if action == "not signed in" {
				check(0, "pi", "unavailable")
			} else {
				check(0, "", "pending")
			}
			exchange := `{"token":"` + raw + `"}`
			request(http.MethodPost, "/api/v1/auth/local-first-run", exchange, "", "http://other.test", 403)
			issued := request(http.MethodPost, "/api/v1/auth/local-first-run", exchange, "", origin, 204)
			cookies := issued.Result().Cookies()
			if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Value == raw {
				t.Fatal("invalid session cookie")
			}
			request(http.MethodPost, "/api/v1/auth/local-first-run", exchange, "", origin, 401)
			cookie := cookies[0].Name + "=" + cookies[0].Value
			var me struct {
				User service.Account
			}
			if err := json.Unmarshal(request("GET", "/api/v1/me", "", cookie, origin, 200).Body.Bytes(), &me); err != nil || !me.User.IsPlatformAdmin || me.User.Name != "kiko" {
				t.Fatal("bootstrap should log in as local admin", me.User.Name, err)
			}
			assistant := "/api/v1/workspaces/" + w + "/assistant"
			offer := func(want string) {
				t.Helper()
				var entry service.AssistantEntry
				if err := json.Unmarshal(request("GET", assistant, "", cookie, origin, 200).Body.Bytes(), &entry); err != nil || entry.LocalCodexOffer != want {
					t.Fatal("invalid offer", entry.LocalCodexOffer, err)
				}
			}
			choice := "/api/v1/workspaces/" + w + "/local-first-run/codex"
			request("POST", choice, `{"accept":true}`, "", origin, 401)
			switch action {
			case "accept":
				offer("test-sol")
				probe.fail = true
				request("POST", choice, `{"accept":true}`, cookie, origin, 422)
				check(0, "", "pending")
				probe.fail = false
				request("POST", choice, `{"accept":true,"model_id":"missing-model"}`, cookie, origin, 422)
				check(0, "", "pending")
				request("POST", choice, `{"accept":true,"model_id":"test-astra"}`, cookie, origin, 204)
				check(1, "codex", "bound")
				var picked, boundModel string
				if err := db.QueryRow(`SELECT f.model_id,p.model_id FROM platform_local_first_run f
 JOIN platform_workspaces w ON w.id=f.workspace_id JOIN platform_agents a ON a.id=w.assistant_agent_id
 JOIN platform_model_profiles p ON p.id=a.model_profile_id`).Scan(&picked, &boundModel); err != nil || picked != "test-astra" || boundModel != picked {
					t.Fatalf("selected model was not bound: picked=%q bound=%q err=%v", picked, boundModel, err)
				}
				request("POST", choice, `{"accept":true}`, cookie, origin, 409)
				if probe.verify != 3 {
					t.Fatal("verify should be attempted only while pending")
				}
			case "decline":
				offer("test-sol")
				request("POST", choice, `{"accept":false}`, cookie, origin, 204)
				request("POST", choice, `{"accept":true}`, cookie, origin, 409)
				check(0, "pi", "declined")
				if probe.verify != 0 {
					t.Fatal("decline must never run inference")
				}
			default:
				offer("")
				check(0, "pi", "unavailable")
			}
			offer("")
			again, err := first.Initialize(ctx)
			if err != nil || again != "" || probe.discover != 1 {
				t.Fatal("second startup should not create a login or detect Codex again", err)
			}
		})
	}
}

func TestLocalFirstRunDeploymentBoundary(t *testing.T) {
	for _, origin := range []string{"https://example.test", "http://0.0.0.0:18080", "https://localhost:18080", "http://localhost:18080/path", "http://localhost:18080/?a=b"} {
		if service.LocalFirstRunEnabled(origin, "", "1") {
			t.Fatal("not a local launcher origin:", origin)
		}
	}
	if !service.LocalFirstRunEnabled("http://127.0.0.1:18080", "", "1") ||
		service.LocalFirstRunEnabled("http://localhost:18080", "10.0.0.0/8", "1") ||
		service.LocalFirstRunEnabled("http://localhost:18080", "", "") {
		t.Fatal("local launcher gate is not explicit")
	}
	h := (&controller.Server{Origin: "https://example.test"}).Handler()
	r := httptest.NewRequest("POST", "https://example.test/api/v1/auth/local-first-run", strings.NewReader(`{}`))
	r.Header.Set("X-CSRF-Protection", "1")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, r)
	if res.Code != 404 {
		t.Fatal("non-local deployment exposed local first-run route", res.Code)
	}
}
