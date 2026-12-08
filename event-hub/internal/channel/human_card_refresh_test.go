package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
)

func TestHumanCardRefreshThroughManagerAndProvider(t *testing.T) {
	for _, mode := range []string{"feishu", "dingtalk", "wecom", "stale", "unknown", "ding_incomplete_ack", "feishu_replaced", "dingtalk_replaced", "ding_form_replaced"} {
		t.Run(mode, func(t *testing.T) {
			provider := mode
			if strings.HasPrefix(mode, "ding") {
				provider = "dingtalk"
			}
			if mode == "stale" || mode == "unknown" || mode == "feishu_replaced" {
				provider = "feishu"
			}
			j := humanCardRefresh{ID: "a0000000-0000-4000-8000-000000000001", LeaseToken: "a0000000-0000-4000-8000-000000000002",
				BindingID: "binding", Provider: provider, TenantID: "tenant", Generation: 1, Revision: 2, Version: 1,
				State: "rejected", ProviderCardID: "om_original", Card: &humanConfirmationCard{Title: "测试", Description: "original safe summary", DecisionRequired: true}}
			terminalLabel := "已拒绝"
			if strings.HasSuffix(mode, "_replaced") {
				j.State = "replaced"
				terminalLabel = "已作废，请查看新确认单"
			}
			if mode == "ding_form_replaced" {
				j.Card.DecisionRequired = false
				j.Card.Questions = []humanConfirmationQuestion{{ID: "details", Text: "补充", AnswerType: "text", Required: true}}
			}
			if provider == "dingtalk" {
				j.ProviderCardID = j.ID
			}
			binding := Binding{ID: j.BindingID, Provider: provider, TenantID: j.TenantID, Generation: 1, Revision: 2, Enabled: true, Credentials: Credentials{AppID: "app", AppSecret: "secret"}}
			var writes, authorizes int
			var completion string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == humanRefreshPath+"/claim":
					fixtureWriteJSON(t, w, map[string]any{"items": []humanCardRefresh{j}})
				case strings.HasSuffix(r.URL.Path, "/authorize"):
					authorizes++
					authorized := j
					if mode == "stale" {
						// Simulate a changed/reissued original just before transport.
						authorized.Version++
						authorized.ProviderCardID = "om_other"
					}
					fixtureWriteJSON(t, w, authorized)
				case strings.HasSuffix(r.URL.Path, "/complete"):
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["lease_token"] != j.LeaseToken {
						t.Error("completion mismatched lease", err)
					}
					completion = body["result"]
					w.WriteHeader(204)
				case strings.Contains(r.URL.Path, "tenant_access_token"):
					fixtureWriteJSON(t, w, map[string]any{"code": 0, "tenant_access_token": "fixture", "expire": 7200})
				case strings.HasSuffix(r.URL.Path, "/accessToken"):
					fixtureWriteJSON(t, w, map[string]any{"accessToken": "fixture", "expireIn": 7200})
				case r.Method == http.MethodPatch && r.URL.Path == "/open-apis/im/v1/messages/"+j.ProviderCardID:
					writes++
					var raw map[string]string
					if err := json.NewDecoder(r.Body).Decode(&raw); err != nil || strings.Contains(raw["content"], `"tag":"button"`) ||
						!strings.Contains(raw["content"], terminalLabel) || !strings.Contains(raw["content"], j.Card.Description) {
						t.Error("incorrect replacement", err)
					}
					if mode == "unknown" {
						fixtureWriteJSON(t, w, map[string]any{}) // Not proved by default numeric zero.
					} else {
						fixtureWriteJSON(t, w, map[string]int{"code": 0})
					}
				case r.Method == http.MethodPut && r.URL.Path == "/v1.0/card/instances":
					writes++
					var raw struct {
						Track string `json:"outTrackId"`
						Card  struct {
							Params map[string]string `json:"cardParamMap"`
						} `json:"cardData"`
					}
					if err := json.NewDecoder(r.Body).Decode(&raw); err != nil || raw.Track != j.ProviderCardID ||
						!strings.Contains(strings.Join(valuesForHumanRefresh(raw.Card.Params), " "), j.Card.Description) {
						t.Error("incorrect Ding update", err)
					}
					if j.State == "replaced" && !strings.Contains(strings.Join(valuesForHumanRefresh(raw.Card.Params), " "), terminalLabel) {
						t.Error("DingTalk missing replaced status")
					}
					if mode == "ding_form_replaced" && (raw.Card.Params["card_status"] != "submitted" || raw.Card.Params["form_btn_text"] != "已作废") {
						t.Error("DingTalk form still actionable")
					}
					if mode == "ding_incomplete_ack" {
						fixtureWriteJSON(t, w, map[string]bool{"success": true})
					} else {
						fixtureWriteJSON(t, w, map[string]bool{"success": true, "result": true})
					}
				default:
					t.Errorf("unexpected new send or cross-target provider route: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			manager, err := NewBackend(server.URL, "hub")
			if err != nil {
				t.Fatal(err)
			}
			fapi := lark.NewClient("app", "secret", lark.WithOpenBaseUrl(server.URL), lark.WithLogger(quietLogger{}), lark.WithEnableTokenCache(false))
			write := func(ctx context.Context, b Binding, j humanCardRefresh, check func() bool) string {
				if j.Provider == "feishu" {
					return refreshFeishuHumanCard(ctx, fapi, j, check)
				}
				if j.Provider != "dingtalk" {
					t.Error("attempted proactive WeCom update")
					return "failed"
				}
				return refreshDingHumanCard(ctx, b, dingHTTP{server.Client(), server.URL}, j, check)
			}
			if err = refreshTerminalHumanCards(context.Background(), manager, func(string) (Binding, bool) { return binding, true }, write); err != nil {
				t.Fatal(err)
			}
			wantWrites, wantAuth, wantCompletion := 1, 1, "updated"
			switch mode {
			case "wecom":
				wantWrites, wantAuth, wantCompletion = 0, 0, ""
			case "stale":
				wantWrites, wantCompletion = 0, "unknown"
			case "unknown", "ding_incomplete_ack":
				wantCompletion = "unknown"
			}
			if writes != wantWrites || authorizes != wantAuth || completion != wantCompletion {
				t.Fatalf("writes=%d authorize=%d completion=%q", writes, authorizes, completion)
			}
		})
	}
}

func valuesForHumanRefresh(p map[string]string) []string {
	out := make([]string, 0, len(p))
	for _, v := range p {
		out = append(out, v)
	}
	return out
}

func TestHumanNoticeDeliveryDoesNotWaitForOldCardRefresh(t *testing.T) {
	started := make(chan struct{}, 1)
	freshClaims := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == humanRefreshPath+"/claim" {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		if r.URL.Path == "/api/internal/v1/human-notices/claim" {
			select {
			case freshClaims <- struct{}{}:
			default:
			}
		}
		fixtureWriteJSON(t, w, map[string]any{"items": []any{}})
	}))
	defer server.Close()
	defer close(release)
	backend, err := NewBackend(server.URL, "hub")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker := HumanNotices{Backend: backend, Lookup: func(string) (Binding, bool) { return Binding{}, false }}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx, nil) }()
	for _, ch := range []<-chan struct{}{started, freshClaims} {
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("card refresh and new notice claims were not independent")
		}
	}
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop with both operations")
	}
}
