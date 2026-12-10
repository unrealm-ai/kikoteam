package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
)

func TestGroupLaneFollowsActorAdmissionAndResolvedResources(t *testing.T) {
	w := repository.Work{Mode: "chat", ChatGroup: true}
	cfg := integration.HarnessConfig{ChatAdmissionKey: "admitted-scope"}
	a := repository.Input{PrincipalType: "web", SubmittedBy: NewID()}
	b := repository.Input{PrincipalType: "web", SubmittedBy: NewID()}
	ch := repository.Input{PrincipalType: "channel", ChannelPrincipalID: &a.SubmittedBy}
	lane := groupLane(w, cfg, a)
	if !lane.persistent || !lane.isolated || lane != groupLane(w, cfg, a) {
		t.Fatal("the same actor and admitted scope must reuse its private journal")
	}
	if lane == groupLane(w, cfg, b) || lane == groupLane(w, cfg, ch) {
		t.Fatal("different group actors or identity kinds share a journal")
	}
	cfg.ChatAdmissionKey = "updated-scope"
	if lane == groupLane(w, cfg, a) {
		t.Fatal("changed authority reused old native context")
	}
	cfg.ChatAdmissionKey = "admitted-scope"
	cfg.Resources.Skills = []integration.Skill{{SkillID: NewID(), VersionID: NewID()}, {SkillID: NewID(), VersionID: NewID()}}
	withSkills := groupLane(w, cfg, a)
	cfg.Resources.Skills[0], cfg.Resources.Skills[1] = cfg.Resources.Skills[1], cfg.Resources.Skills[0]
	if lane == withSkills || withSkills != groupLane(w, cfg, a) {
		t.Fatal("resolved resource membership changes lanes, ordering does not")
	}
	cfg.Resources.Skills = nil
	cfg.ReportOnly = true
	if l := groupLane(w, cfg, a); !l.isolated || l.persistent {
		t.Fatal("report loaded an ordinary actor's history")
	}
	cfg.ReportOnly = false
	a.ProcessCompletion = true
	if l := groupLane(w, cfg, a); !l.isolated || l.persistent {
		t.Fatal("system continuation loaded an ordinary actor's history")
	}
	cfg.ChatCatalogGroup = false
	w.ChatGroup = false
	if l := groupLane(w, cfg, a); l.isolated {
		t.Fatal("ordinary direct chat must retain existing native history")
	}
	cfg.ChatCatalogGroup = true
	w.Mode = "task"
	if l := groupLane(w, cfg, a); l.isolated {
		t.Fatal("a task attached to a group must retain existing native history")
	}
}

func TestPiGroupShardsNeverReadLegacyOrAnotherActor(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	t.Setenv("KIKO_CONTEXT_ROOT", t.TempDir())
	worker := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://127.0.0.1:8010"}}
	w := repository.Work{WorkspaceID: NewID(), AgentID: NewID(), ConversationID: NewID(), Mode: "chat", ChatGroup: true, Assignment: repository.Assignment{SessionID: NewID()}}
	cfg := integration.HarnessConfig{WorkspaceID: w.WorkspaceID, AgentID: w.AgentID, ConversationID: w.ConversationID,
		SessionID: w.SessionID, Mode: w.Mode, ChatAdmissionKey: "admitted-scope"}
	first := repository.Turn{ID: NewID(), Input: repository.Input{ID: NewID(), PrincipalType: "web", SubmittedBy: NewID()}}
	a, sigA, err := worker.prepareConfiguration(t.Context(), w, first, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	writePiFixture := func(directory, id string) {
		t.Helper()
		raw, err := json.Marshal(map[string]string{"id": id})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(directory, "session.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	privateA := NewID()
	writePiFixture(a.Directory, privateA)
	writePiFixture(worker.nativeDirectory(w), NewID())

	other := repository.Turn{ID: NewID(), Input: repository.Input{ID: NewID(), PrincipalType: "web", SubmittedBy: NewID()}}
	b, sigB, err := worker.prepareConfiguration(t.Context(), w, other, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Directory == b.Directory || a.RuntimeDirectory == b.RuntimeDirectory || sigA == sigB {
		t.Fatal("warm Pi would be shared by a second group actor")
	}
	if resumed, err := groupNativeRecord(b.Directory, ""); err != nil || resumed != "" {
		t.Fatalf("second actor found a native ID: %q, %v", resumed, err)
	}
	if resumed, err := groupNativeRecord(a.Directory, ""); err != nil || resumed != privateA {
		t.Fatalf("returning actor failed to recover only its own native ID: %q, %v", resumed, err)
	}

	cfg.ChatAdmissionKey = "" // Old admission path or no actor provenance.
	c, _, err := worker.prepareConfiguration(t.Context(), w, other, cfg, integration.Endpoint{})
	if err != nil || !strings.Contains(c.Directory, filepath.Join("group-turns", other.ID)) {
		t.Fatalf("unscoped group input didn't get a one-turn journal: %+v, %v", c, err)
	}
	if err := os.Symlink(filepath.Join(a.Directory, "session.json"), filepath.Join(b.Directory, "session.json")); err != nil {
		t.Fatal(err)
	}
	if id, err := groupNativeRecord(b.Directory, ""); err == nil || id != "" {
		t.Fatal("the record reader must not follow cross-shard symlinks")
	}
}

func TestCodexGroupWireIsolation(t *testing.T) {
	for _, protocol := range []string{"openai_responses", "codex_local"} {
		t.Run(protocol, func(t *testing.T) {
			t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
			hostRoot := filepath.Join(t.TempDir(), "host-codex")
			if err := os.Mkdir(hostRoot, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", hostRoot)
			bridge, err := codexlab.NewMCPBridge("http://127.0.0.1:7001", "", "http://127.0.0.1:7002")
			if err != nil {
				t.Fatal(err)
			}
			worker := Worker{Root: t.TempDir(), CodexMCP: bridge}
			w := repository.Work{Mode: "chat", ChatGroup: true, WorkspaceID: NewID(), Assignment: repository.Assignment{SessionID: NewID()}}
			cfg := integration.HarnessConfig{ChatAdmissionKey: "scope"}
			cfg.Configuration.Protocol = protocol
			cfg.Configuration.ModelID, cfg.Configuration.BaseURL, cfg.APIKey = "fixture-model", "http://127.0.0.1:7003/v1", "fixture-key"
			a := repository.Input{ID: NewID(), PrincipalType: "web", SubmittedBy: NewID()}
			b := repository.Input{ID: NewID(), PrincipalType: "web", SubmittedBy: NewID()}
			legacy, aID, bID, reportID := NewID(), NewID(), NewID(), NewID()

			type wireCall struct {
				method, id string
				ephemeral  bool
			}
			var started atomic.Uint32
			calls := make(chan wireCall, 8)
			app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upgrader := websocket.Upgrader{}
				s, e := upgrader.Upgrade(w, r, nil)
				if e != nil {
					t.Error(e)
					return
				}
				defer s.Close()
				for {
					var req struct {
						ID     int
						Method string
						Params struct {
							ThreadID  string
							Ephemeral bool
						}
					}
					if s.ReadJSON(&req) != nil {
						return
					}
					result := map[string]any{}
					switch req.Method {
					case "initialized":
						continue
					case "initialize", "mcpServerStatus/list":
					case "account/read":
						result["account"] = map[string]string{"type": "chatgpt"}
					case "thread/start", "thread/resume", "thread/read":
						id := req.Params.ThreadID
						if req.Method == "thread/start" {
							ids := []string{aID, bID, reportID}
							i := started.Add(1)
							if i > uint32(len(ids)) {
								t.Errorf("unexpected extra thread/start")
								return
							}
							id = ids[i-1]
						}
						if req.Method != "thread/read" {
							calls <- wireCall{req.Method, req.Params.ThreadID, req.Params.Ephemeral}
						}
						result["thread"] = map[string]any{"id": id, "status": map[string]string{"type": "idle"}}
					default:
						t.Errorf("unexpected RPC %s", req.Method)
						return
					}
					if s.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
						return
					}
				}
			}))
			defer app.Close()
			address := "ws" + strings.TrimPrefix(app.URL, "http")
			t.Setenv(localcodex.DirectoryEnv, "")
			t.Setenv(localcodex.ActivationEnv, "")
			t.Setenv(localcodex.AddressEnv, address)
			t.Setenv(localcodex.TokenEnv, "fixture-token")
			t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", address)
			t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "fixture-token")
			t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN_FILE", "")

			check := func(input repository.Input, native string, want wireCall) {
				t.Helper()
				client, err := worker.startCodex(t.Context(), w, input, cfg, "group test", legacy, nil)
				if err != nil {
					t.Fatal(err)
				}
				cx := client.(*bridgedCodex)
				if got := <-calls; got != want || cx.SessionID() != native {
					t.Errorf("wrong App Server binding: call=%+v, session=%q; expected %+v, %q", got, cx.SessionID(), want, native)
				}
				if !want.ephemeral {
					if err = writeCodexSessionRecord(cx.recordDirectory, cx.SessionID(), cx.protocol); err != nil {
						t.Error(err)
					}
				}
				if err = client.Close(); err != nil {
					t.Error(err)
				}
			}
			check(a, aID, wireCall{method: "thread/start"})
			check(b, bID, wireCall{method: "thread/start"})
			check(a, aID, wireCall{method: "thread/resume", id: aID})
			cfg.ReportOnly = true
			check(a, reportID, wireCall{method: "thread/start", ephemeral: true})
		})
	}
}
