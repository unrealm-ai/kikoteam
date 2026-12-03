package pi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeModeModelBudgets(t *testing.T) {
	for _, tc := range []struct {
		name string
		chat bool
		want int
	}{
		{"chat", true, 32768},
		{"task", false, 65536},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan int, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					MaxTokens           int `json:"max_tokens"`
					MaxCompletionTokens int `json:"max_completion_tokens"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				budget := max(payload.MaxTokens, payload.MaxCompletionTokens)
				select {
				case got <- budget:
				default:
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if _, err := fmt.Fprint(w, "data: {\"id\":\"x\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"done\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"x\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()

			cfg := upstreamConfig(t, server.URL+"/v1")
			cfg.Chat = tc.chat
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			client, err := Start(ctx, cfg, "")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()

			data, err := os.ReadFile(filepath.Join(cfg.RuntimeDirectory, "agent", "models.json"))
			if err != nil {
				t.Fatal(err)
			}
			var native struct {
				Providers map[string]struct {
					Models []struct {
						ContextWindow int `json:"contextWindow"`
						MaxTokens     int `json:"maxTokens"`
					} `json:"models"`
				} `json:"providers"`
			}
			if err = json.Unmarshal(data, &native); err != nil {
				t.Fatal(err)
			}
			models := native.Providers["platform"].Models
			if len(models) != 1 || models[0].ContextWindow != 200000 || models[0].MaxTokens != tc.want {
				t.Fatalf("unexpected Pi config: %+v", models)
			}

			if _, err = client.Prompt(ctx, "Reply OK.", nil, func(Update) {}); err != nil {
				t.Fatal(err)
			}
			select {
			case budget := <-got:
				if budget != tc.want {
					t.Fatalf("outgoing output cap = %d, want %d", budget, tc.want)
				}
			default:
				t.Fatal("native Pi did not send a model request")
			}
		})
	}
}
