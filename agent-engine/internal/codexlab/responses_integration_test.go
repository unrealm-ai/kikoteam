package codexlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

// Run against an isolated, otherwise unconfigured Codex App Server. The
// synthetic Responses endpoint verifies transport, not provider compatibility.
func TestAppServerResponsesProvider(t *testing.T) {
	if os.Getenv("KIKO_RESPONSES_CODEX_WS_URL") == "" {
		t.Skip("isolated Codex App Server not configured")
	}
	var requests atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer synthetic-cx-fixture" {
			http.Error(w, "unexpected request", http.StatusUnauthorized)
			return
		}
		var req struct{ Model string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "gpt-6.2-sol" {
			http.Error(w, "unexpected model", 400)
			return
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		messages := []string{
			`{"type":"response.created","response":{"id":"resp_kiko","model":"gpt-6.2-sol","status":"in_progress","object":"response","output":[]}}`,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_kiko","role":"assistant","status":"in_progress","content":[]}}`,
			`{"type":"response.output_text.delta","item_id":"msg_kiko","output_index":0,"content_index":0,"delta":"KIKO_RESPONSES_OK"}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_kiko","role":"assistant","status":"completed","content":[{"type":"output_text","text":"KIKO_RESPONSES_OK","annotations":[]}]}}`,
			`{"type":"response.completed","response":{"id":"resp_kiko","status":"completed","output":[],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}}}}`,
		}
		for _, m := range messages {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", m)
		}
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Start(ctx, "gpt-6.2-sol", t.TempDir(), "", "", nil, Provider{Protocol: "openai_responses", BaseURL: upstream.URL + "/v1", APIKey: "synthetic-cx-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var output strings.Builder
	_, err = c.Prompt(ctx, "Return a synthetic result.", nil, func(u pi.Update) {
		message, _ := u["message"].(map[string]any)
		if u["type"] != "message_end" || message["role"] != "assistant" || u["intermediate"] == true {
			return
		}
		blocks, _ := message["content"].([]any)
		for _, raw := range blocks {
			block, _ := raw.(map[string]any)
			if text, ok := block["text"].(string); block["type"] == "text" && ok {
				output.WriteString(text)
			}
		}
	})
	if err != nil || requests.Load() != 1 || !strings.Contains(output.String(), "KIKO_RESPONSES_OK") {
		t.Fatalf("Responses turn: requests=%d output=%q err=%v", requests.Load(), output.String(), err)
	}
}
