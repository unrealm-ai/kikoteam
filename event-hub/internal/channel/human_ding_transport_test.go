package channel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDingHumanCardTextFallbackRequiresDefiniteNonDelivery(t *testing.T) {
	const track = "c0000000-0000-4000-8000-000000000001"
	for _, c := range []struct {
		name, body, result string
		status             int
		wantText           bool
	}{
		{"sent", `{"success":true,"result":{"outTrackId":"%s","deliverResults":[{"success":true}]}}`, "sent", 200, false},
		{"not_delivered", `{"success":true,"result":{"outTrackId":"%s","deliverResults":[{"success":false}]}}`, "sent", 200, true},
		{"delivery_missing", `{"success":true,"result":{"outTrackId":"%s","deliverResults":[{}]}}`, "unknown", 200, false},
		{"rejected", `{"code":"InvalidTemplate"}`, "sent", 400, true},
		{"unproved_bad_request", `{}`, "unknown", 400, false},
		{"provider_unknown", `{"code":"ServiceUnavailable"}`, "unknown", 503, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1.0/oauth2/accessToken":
					fixtureWriteJSON(t, w, map[string]any{"accessToken": "fixture", "expireIn": 7200})
				case "/v1.0/card/instances/createAndDeliver":
					body := c.body
					if c.status == 200 {
						body = fmt.Sprintf(body, track)
					}
					w.WriteHeader(c.status)
					if _, err := io.WriteString(w, body); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected provider request: %s", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			d := Delivery{ID: track, IdempotencyKey: track, ChatType: "direct", RecipientID: "staff", Format: "text",
				Text: "新确认单，请回复", HumanCard: &humanConfirmationCard{Title: "是否批准新方案？", Description: "新确认单", DecisionRequired: true}}
			b := Binding{Provider: "dingtalk", BotOpenID: "ding123", Credentials: Credentials{AppID: "app", AppSecret: "secret"}}
			textSent := false
			result := sendDingHumanConfirmationWithClient(t.Context(), dingHTTP{server.Client(), server.URL}, b, d, func(_ context.Context, _ Binding, got Delivery) deliveryReceipt {
				if textSent || got.Format != "text" || got.RecipientID != d.RecipientID || got.Text != d.Text || got.IdempotencyKey != d.IdempotencyKey {
					t.Fatalf("bad duplicate or redirected text fallback: %+v", got)
				}
				textSent = true
				return deliveryReceipt{Status: "sent"}
			})
			if result.Status != c.result || textSent != c.wantText || c.result == "sent" && result.HumanConfirmationCard == textSent {
				t.Fatalf("incorrect outcome: %+v text=%v", result, textSent)
			}
		})
	}
}
