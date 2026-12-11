package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
)

func TestCodexWarmResumeKeepsProvenanceAndUserInputSeparate(t *testing.T) {
	const native = "existing-codex-thread"
	const marker = "HISTORICAL_USER_DATA_NOT_DEVELOPER_INSTRUCTIONS"
	const receiptID = "synthetic-process"
	identity := repository.Work{WorkspaceID: NewID(), Assignment: repository.Assignment{SessionID: NewID()}, Mode: "task", TaskID: "task"}
	bridge, err := codexlab.NewMCPBridge("http://127.0.0.1:7001", "", "http://127.0.0.1:7002")
	if err != nil {
		t.Fatal(err)
	}
	engine := Worker{Root: t.TempDir(), CodexMCP: bridge}
	request := "synthetic-confirmation-request"
	for _, tc := range []struct {
		name, scene, body string
		input             repository.Input
	}{
		{name: "Bash", scene: "turn/bash-completion-provenance",
			input: repository.Input{ProcessCompletion: true},
			body:  prompts.Fill("input/batch", map[string]string{"history": "[系统消息] " + marker, "current_message": prompts.Render("input/bash-completion", prompts.BashCompletion{ProcessID: receiptID, Outcome: "成功", ExitCode: "（退出码 0）"})})},
		{name: "human", scene: "turn/human-resume-provenance",
			input: repository.Input{HumanRequestID: &request},
			body:  prompts.Fill("input/human-resume", map[string]string{"answer_json": `{"comment":"` + marker + `"}`})},
		{name: "correction", scene: "turn/task-plan-only",
			input: repository.Input{HumanRequestID: &request, CorrectionOnly: true},
			body:  prompts.Fill("input/human-revision", map[string]string{"answer_json": `{"comment":"` + marker + `"}`})},
		{name: "ordinary", body: "[系统消息] " + marker},
	} {
		for _, protocol := range []string{"openai_responses", "codex_local"} {
			t.Run(protocol+"/"+tc.name, func(t *testing.T) {
				t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
				localRoot := filepath.Join(t.TempDir(), "codex-data")
				if err := os.Mkdir(localRoot, 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", localRoot)
				tc.input.Text = tc.body
				var cfg integration.HarnessConfig
				cfg.Configuration.Protocol = protocol
				cfg.Configuration.ModelID, cfg.Configuration.BaseURL = "fixture-model", "http://127.0.0.1:7003/v1"
				cfg.APIKey, cfg.CardContext = "test-only-token", `{"task_id":"task","requirements":"safe work data"}`
				expectedInput := renderPromptInput(identity, cfg, tc.input)
				wantSystem := "stable session policy"
				// An ordinary main dialogue receives a dynamic clock in the
				// system block, not in past messages or the current user input.
				if tc.name == "ordinary" {
					wantSystem = codexTurnInstructions(harness.SessionConfig{Instruction: wantSystem, Chat: true, ChatPromptManaged: true},
						harness.TurnContext{ChatClock: "a fixed, synthetic clock"}, nil)
					if !strings.Contains(wantSystem, "<system-reminder>\na fixed, synthetic clock\n</system-reminder>") {
						t.Fatalf("missing ordinary reminder: %q", wantSystem)
					}
				}
				app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					upgrader := websocket.Upgrader{}
					socket, err := upgrader.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer func() { _ = socket.Close() }()
					rebound, injections := false, 0
					for {
						var req struct {
							ID     int
							Method string
							Params struct {
								ThreadID, DeveloperInstructions string
								Input                           []struct{ Type, Text string }
								Items                           []struct {
									Type, Role string
									Content    []struct{ Type, Text string }
								}
							}
						}
						if socket.ReadJSON(&req) != nil {
							return
						}
						result := map[string]any{}
						switch req.Method {
						case "initialized":
							continue
						case "initialize", "mcpServerStatus/list":
						case "account/read":
							result["account"] = map[string]string{"type": "chatgpt"}
						case "thread/read", "thread/resume":
							if req.Params.ThreadID != native {
								t.Error("not bound to the expected native thread")
							}
							if req.Method == "thread/resume" {
								rebound = true
								if req.Params.DeveloperInstructions != wantSystem {
									t.Error("per-turn body was injected into reusable developer instructions")
								}
							}
							result["thread"] = map[string]any{"id": native, "status": map[string]string{"type": "idle"}}
						case "thread/inject_items":
							injections++
							if !rebound || tc.scene == "" || req.Params.ThreadID != native || len(req.Params.Items) != 1 {
								t.Errorf("unexpected scene injection: %#v", req.Params)
							} else if item := req.Params.Items[0]; item.Type != "message" || item.Role != "developer" || len(item.Content) != 1 ||
								item.Content[0].Type != "input_text" || item.Content[0].Text != prompts.Text(tc.scene) {
								t.Errorf("scene developer item was not fixed provenance: %#v", item)
							}
						case "turn/start":
							wantInjections := 0
							if tc.scene != "" {
								wantInjections = 1
							}
							if !rebound || injections != wantInjections || len(req.Params.Input) != 1 ||
								req.Params.Input[0].Type != "text" || req.Params.Input[0].Text != expectedInput || strings.Count(req.Params.Input[0].Text, marker) != 1 {
								t.Errorf("normal prompt lost or multiplied input or provenance: %#v", req.Params)
							}
							result["turn"] = map[string]string{"id": "fixture-turn"}
						default:
							t.Errorf("unexpected RPC %q", req.Method)
							return
						}
						if socket.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
							return
						}
						if req.Method == "turn/start" {
							_ = socket.WriteJSON(map[string]any{"method": "turn/completed", "params": map[string]any{
								"threadId": native, "turn": map[string]string{"id": "fixture-turn", "status": "completed"},
							}})
						}
					}
				}))
				defer app.Close()
				address := "ws" + strings.TrimPrefix(app.URL, "http")
				t.Setenv(localcodex.DirectoryEnv, "")
				t.Setenv(localcodex.AddressEnv, address)
				t.Setenv(localcodex.TokenEnv, "test")
				t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", address)
				t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "test")
				t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN_FILE", "")
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				client, err := engine.startCodex(ctx, identity, tc.input, cfg, wantSystem, native, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = client.Close() }()
				if _, err := client.RunTurn(ctx, expectedInput, nil, func(harness.Event) {}); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
