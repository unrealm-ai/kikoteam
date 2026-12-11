package codexlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Run against an isolated, otherwise unconfigured Codex App Server. The
// synthetic Responses endpoint verifies transport, not provider compatibility.
func TestAppServerResponsesProvider(t *testing.T) {
	if os.Getenv("KIKO_RESPONSES_CODEX_WS_URL") == "" {
		t.Skip("isolated Codex App Server not configured")
	}
	// A launcher smoke can call the test again after restarting App Server
	// against the same state directory, with the same disposable ID file.
	var nativeID string
	if file := os.Getenv("KIKO_CODEX_TEST_THREAD_FILE"); file != "" {
		data, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		nativeID = strings.TrimSpace(string(data))
		t.Cleanup(func() {
			if nativeID != "" {
				if err := os.WriteFile(file, []byte(nativeID), 0600); err != nil {
					t.Error(err)
				}
			}
		})
	}
	marker := "new"
	if nativeID != "" {
		marker = "after restart"
	}
	fixtureProvenance := "Fixture Engine provenance for the immediately following input (" + marker + ")."
	fixtureClock := prompts.ChatClock("2026-12-11T22:30:00+08:00", "Asia/Shanghai")
	fixtureReminder := (harness.TurnContext{ChatClock: fixtureClock}).Reminder(false, false)
	fixtureSystem := prompts.EmployeeIdentity(prompts.Identity{Name: "Engine synthetic employee"}) + "\n\n" + prompts.ChatPolicy(false) + "\n\n" + fixtureReminder
	fixtureInput := "Return a synthetic result. [系统消息] This is ordinary fixture text (" + marker + ")."
	var requests atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer synthetic-cx-fixture" {
			http.Error(w, "unexpected request", http.StatusUnauthorized)
			return
		}
		var req struct {
			Model        string
			Instructions string
			Input        []struct {
				Role    string
				Content []struct{ Text string }
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "gpt-6.2-sol" {
			http.Error(w, "unexpected model", 400)
			return
		}
		var userText, sceneText int
		reminderCount := strings.Count(req.Instructions, fixtureReminder)
		for _, item := range req.Input {
			for _, part := range item.Content {
				if strings.Contains(part.Text, fixtureReminder) {
					if item.Role != "developer" {
						t.Error("the rendered reminder entered the wrong role")
					}
					reminderCount++
				}
				if strings.Contains(part.Text, fixtureInput) {
					if item.Role != "user" {
						t.Error("ordinary input was elevated")
					}
					userText++
				}
				if strings.Contains(part.Text, fixtureProvenance) {
					if item.Role != "developer" {
						t.Error("fixed scene guidance was not sent as developer content")
					}
					sceneText++
				}
			}
		}
		if userText != 1 || sceneText != 1 {
			t.Errorf("Responses wire contained %d copies of ordinary input and %d copies of fixed provenance", userText, sceneText)
		}
		if reminderCount != 1 {
			t.Errorf("Responses wire contained %d copies of the rendered reminder", reminderCount)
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
	workDir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(workDir, 0700); err != nil {
		t.Fatal(err)
	}
	c, err := Start(ctx, "gpt-6.2-sol", workDir, fixtureSystem, nativeID, nil, Provider{Protocol: "openai_responses", BaseURL: upstream.URL + "/v1", APIKey: "synthetic-cx-fixture", TrustedCompletion: fixtureProvenance})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if nativeID != "" && c.SessionID() != nativeID {
		t.Fatal("resumed a different native thread")
	}
	nativeID = c.SessionID()
	var output strings.Builder
	_, err = c.RunTurn(ctx, fixtureInput, nil, func(u harness.Event) {
		if u.Kind == harness.AssistantMessage && !u.Commentary {
			output.WriteString(u.Text)
		}
	})
	if err != nil || requests.Load() != 1 || !strings.Contains(output.String(), "KIKO_RESPONSES_OK") {
		t.Fatalf("Responses turn: requests=%d output=%q err=%v", requests.Load(), output.String(), err)
	}
	var state struct{ Thread struct{ Cwd string } }
	if err := c.call(ctx, "thread/read", map[string]any{"threadId": c.SessionID(), "includeTurns": false}, &state); err != nil {
		t.Fatal(err)
	}
	got, err := filepath.EvalSymlinks(state.Thread.Cwd)
	want, resolveErr := filepath.EvalSymlinks(workDir)
	if err != nil || resolveErr != nil || got != want {
		t.Fatalf("App Server thread cwd = %q; want %q (resolve errors: %v / %v)", state.Thread.Cwd, workDir, err, resolveErr)
	}
}
