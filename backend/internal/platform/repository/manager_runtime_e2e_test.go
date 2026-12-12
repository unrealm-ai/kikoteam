package repository

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	managercontroller "github.com/unrealm-ai/kikoteam/backend/internal/manager/controller"
	assistantmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/assistant"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/grouphistory"
	humanconfirmation "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/humanconfirmation"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/inputattachments"
	platformmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/platform"
	delegation "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	taskspacehistory "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskspacehistory"
	workitems "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/workitems"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platformcontroller "github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

const taskBFollowup = "task-read shared file and check background"
const taskBProgressSummary = "已核对共享文件和后台命令。"

// This exercises real HTTP, PostgreSQL, a separate Engine executable and the
// unmodified upstream Pi RPC process. Only the model provider is deterministic.
func TestManagerRuntimeWorkspaceMCP(t *testing.T) { testManagerRuntime(t, "workspace-mcp") }

func TestManagerRuntimeCapabilitiesEndToEnd(t *testing.T) { testManagerRuntime(t, "capabilities") }

func TestManagerRuntimeEmployeeDebugEndToEnd(t *testing.T) { testManagerRuntime(t, "debug") }

func TestManagerRuntimeProjectFiles(t *testing.T) { testManagerRuntime(t, "files") }

// Reuse the same Backend, real Pi and builtin scenarios in container mode.
func TestManagerRuntimePodman(t *testing.T) {
	image := os.Getenv("KIKO_TEST_PODMAN_IMAGE")
	if image == "" || os.Getenv("KIKO_RUNTIME_E2E") != "1" {
		t.Skip("set KIKO_RUNTIME_E2E=1 and KIKO_TEST_PODMAN_IMAGE to a local Runner image")
	}
	t.Setenv("KIKO_SANDBOX_MODE", "podman")
	t.Setenv("KIKO_SANDBOX_IMAGE", image)
	for _, mode := range []string{"files", "crash", "crash-to-process", "container-loss", "container-unresponsive", "chat"} {
		t.Run(mode, func(t *testing.T) { testManagerRuntime(t, mode) })
	}
	t.Run("switch", func(t *testing.T) {
		t.Setenv("KIKO_SANDBOX_MODE", "process")
		testManagerRuntime(t, "switch")
	})
}

func TestManagerRuntimeChatEndToEnd(t *testing.T) {
	testManagerRuntime(t, "chat")
}

func TestManagerRuntimeTaskReportReminderEndToEnd(t *testing.T) { testManagerRuntime(t, "report") }

func TestManagerRuntimeEmployeePromptsEndToEnd(t *testing.T) {
	testManagerRuntime(t, "prompts")
}

func TestManagerRuntimeEventWebhook(t *testing.T) { testManagerRuntime(t, "events") }

func TestManagerRuntimeHumanRequestsEndToEnd(t *testing.T) {
	testManagerRuntime(t, "human")
}

func TestManagerRuntimeTaskCardConfirmationEndToEnd(t *testing.T) {
	t.Run("inline", func(t *testing.T) { testManagerRuntime(t, "card-human") })
	t.Run("background", func(t *testing.T) { testManagerRuntime(t, "card-human-background") })
}

func TestManagerRuntimeWorkItemsEndToEnd(t *testing.T) { testManagerRuntime(t, "work") }

func TestManagerRuntimeWorkAmendmentsEndToEnd(t *testing.T) { testManagerRuntime(t, "work-amendment") }

func TestManagerRuntimeCrashTakeover(t *testing.T) { testManagerRuntime(t, "crash") }

func testManagerRuntime(t *testing.T, mode string) {
	t.Helper()
	containerFault := mode == "container-loss" || mode == "container-unresponsive"
	crashMode := mode == "crash" || mode == "crash-to-process" || containerFault
	workMode := mode == "work" || mode == "work-amendment"
	editMode := mode == "handoff-image-edit"
	imageHandoff := mode == "handoff-images" || editMode
	imageMode := mode == "images" || imageHandoff
	videoGenMode := mode == "video-generation"
	cardBrowser := os.Getenv("KIKO_TEST_CARD_CONFIRMATION_BROWSER")
	if !strings.HasPrefix(mode, "card-human") {
		cardBrowser = ""
	}
	liveEventModel := mode == "events" && os.Getenv("KIKO_EVENT_MODEL_BASE_URL") != ""
	if os.Getenv("KIKO_RUNTIME_E2E") != "1" {
		t.Skip("set KIKO_RUNTIME_E2E=1 for actual Engine/Pi process acceptance")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, "agent-engine/node_modules/.bin/pi")); err != nil {
		t.Fatal("run npm ci in agent-engine")
	}
	var requestsMu sync.Mutex
	requests := 0
	var work workRuntimeFixture
	var amendments *workAmendmentRuntime
	var workMu sync.RWMutex
	askReady, releaseAsk := make(chan struct{}, 1), make(chan struct{})
	crashRequest := make(chan struct{}, 1)
	releaseSteer := make(chan struct{})
	taskBModelReady, resumeTaskBModel := make(chan struct{}), make(chan struct{})
	var pauseTaskBModel sync.Once
	var reportCalls reportReminderCalls
	var eventRepo eventTestRepo
	if mode == "events" {
		eventRepo = newEventTestRepo(t)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body runtimeRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if mode == "bash-completion" {
			bashCompletionReply(t, w, body)
			return
		}
		if videoGenMode {
			videoGenerationReply(t, w, body)
			return
		}
		if imageMode {
			if imageHandoff {
				handoffImageReply(t, w, body, editMode)
				return
			}
			imageRuntimeReply(t, w, body)
			return
		}
		if mode == "workspace-mcp" {
			workspaceMCPReply(t, w, body)
			return
		}
		if mode == "video" {
			videoEditingReply(t, w, body)
			return
		}
		if mode == "report" {
			reportCalls.capture(body)
			if reportCalls.deferredProbe(t, w, body) {
				return
			}
		}
		if mode == "prompts" && employeePromptModelReply(t, w, body) {
			return
		}
		if mode == "events" && eventModelReply(t, w, body, eventRepo.after) {
			return
		}
		if mode == "files" && (asyncAttachmentModelReply(t, w, body) || projectModelReply(t, w, body)) {
			return
		}
		if crashMode && len(body.Messages) > 0 && strings.Contains(fmt.Sprint(body.Messages[len(body.Messages)-1].Content), "crash-during-prompt") {
			select {
			case crashRequest <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		if crashMode {
			for i := len(body.Messages) - 1; i >= 0; i-- {
				if body.Messages[i].Role == "user" {
					text := fmt.Sprint(body.Messages[i].Content)
					if strings.Contains(text, "task-A") || strings.Contains(text, "task-read") {
						runtimeTaskReply(t, w, body)
						return
					}
					break
				}
			}
			humanTextStream(t, w, "fixture completed")
			return
		}
		if confirmationModelReply(t, w, body) || runtimeCapabilityReply(t, w, body) {
			return
		}
		if workMode {
			workMu.RLock()
			fixture := work
			amendmentFixture := amendments
			workMu.RUnlock()
			if amendmentFixture != nil && amendmentFixture.reply(t, w, r, body) {
				return
			}
			if fixture.reply(t, w, r, body) {
				return
			}
		}
		if strings.HasPrefix(mode, "card-human") && runtimeCardHumanReply(t, w, body) {
			return
		}
		if mode == "human" && runtimeHumanReply(t, w, body, func() bool {
			select {
			case askReady <- struct{}{}:
			case <-r.Context().Done():
				return false
			}
			select {
			case <-releaseAsk:
				return true
			case <-r.Context().Done():
				return false
			}
		}) {
			return
		}
		if mode == "chat" && len(body.Messages) > 0 {
			last := body.Messages[len(body.Messages)-1]
			if last.Role == "user" && strings.Contains(fmt.Sprint(last.Content), taskBFollowup) {
				// Keep the follow-up Turn active during Manager replay checks.
				pauseTaskBModel.Do(func() { close(taskBModelReady) })
				select {
				case <-resumeTaskBModel:
				case <-r.Context().Done():
					return
				}
			}
		}
		if mode == "debug" && debugRuntimeReply(t, w, body) {
			return
		}
		chat := len(body.Messages) > 0 && strings.Contains(fmt.Sprint(body.Messages[0].Content), manager.PlatformChatInstruction)
		for _, tool := range body.Tools {
			if !chat && strings.HasPrefix(tool.Function.Name, "mcp__builtin__") {
				runtimeTaskReply(t, w, body)
				return
			}
		}
		for _, tool := range body.Tools {
			// These fixture Chat inputs come from their Web private-conversation
			// owner. Manager allows the recipient-side confirmation
			// tools here and card-bound confirmation for an eligible Chat.
			switch tool.Function.Name {
			case "task_card_confirmation_list_candidates", "task_card_confirmation_request", "task_card_confirmation_replace", "task_card_list_eligible_employees", "task_card_handoff":
				if !chat || reportToolCatalog(body)["mcp__task_cards__task_card_create"] == "" {
					t.Errorf("card confirmation outside eligible chat: %s", tool.Function.Name)
				}
			case "mcp__task_cards__task_card_create", "mcp__task_cards__task_card_supplement", "mcp__task_cards__task_card_stop", "mcp__task_cards__task_card_get", "mcp__task_cards__task_card_list", "mcp__task_cards__file_materialize", "mcp__task_cards__task_card_submit_result", "mcp__task_progress__task_card_update_progress":
				if !chat || reportToolCatalog(body)["mcp__task_delegation__task_card_start_sub_session"] == "" {
					t.Errorf("card tool exposed outside eligible private chat: %s", tool.Function.Name)
				}
			case "mcp__employee_management__get_employee", "mcp__employee_management__list_employee_resources", "mcp__employee_management__update_employee", "mcp__group_history__group_history_get_query", "mcp__group_history__group_history_list_contexts", "mcp__group_history__group_history_read_messages", "mcp__artifacts__save_artifact_to_task_card", "mcp__input_attachments__file_materialize", "tool_search", "mcp__human_confirmation__task_card_confirmation_list", "mcp__human_confirmation__task_card_confirmation_answer", "mcp__human_confirmation__task_card_confirmation_receipt":
			default:
				if chat && strings.HasPrefix(tool.Function.Name, "mcp__builtin__") {
					continue
				}
				if !strings.HasPrefix(tool.Function.Name, "mcp__task_delegation__") {
					t.Errorf("chat exposed an unapproved tool: %s", tool.Function.Name)
				}
			}
		}
		if runtimeDelegationReply(t, r.Context(), w, body) {
			return
		}
		requestsMu.Lock()
		requests++
		requestsMu.Unlock()
		last := fmt.Sprint(body.Messages[len(body.Messages)-1].Content)
		if strings.Contains(last, "steer-base") {
			select {
			case <-releaseSteer:
			case <-r.Context().Done():
				return
			}
		}
		if strings.Contains(last, "slow-response") {
			<-r.Context().Done()
			return
		}
		userCount := 0
		remembered := false
		for _, v := range body.Messages {
			if v.Role == "user" {
				userCount++
				if strings.Contains(fmt.Sprint(v.Content), "amber") {
					remembered = true
				}
			}
		}
		text := fmt.Sprintf("reply:remembered=%v:users=%d", remembered, userCount)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, v := range []any{map[string]any{"id": "runtime", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]string{"role": "assistant", "content": text}, "finish_reason": nil}}}, map[string]any{"id": "runtime", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 4, "total_tokens": 16}}} {
			data, err := json.Marshal(v)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
		}
		if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil {
			return
		}
	}))
	defer provider.Close()
	db, models, workspace, actor := modelFixture(t)
	models.AllowLoopbackHTTP = true
	budget := 180 * time.Second
	if mode == "chat" {
		// This case runs the full conversation lifecycle, including Engine
		// restarts and the final channel round trip, under one budget.
		budget = 4 * time.Minute
	}
	if workMode || liveEventModel {
		budget = 5 * time.Minute
	}
	if imageMode || videoGenMode {
		budget = 12 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var phase string
	var phaseStart time.Time
	endPhase := func() {
		if phase != "" {
			t.Logf("runtime phase end: %s, elapsed=%v, remaining=%v", phase,
				time.Since(phaseStart).Round(time.Millisecond), time.Until(deadline).Round(time.Millisecond))
		}
	}
	markPhase := func(name string) {
		if mode != "chat" {
			return
		}
		endPhase()
		phase, phaseStart = name, time.Now()
		t.Logf("runtime phase start: %s, remaining=%v", phase, time.Until(deadline).Round(time.Millisecond))
	}
	defer endPhase()
	markPhase("setup and first chat reply")
	key := "fixture-key"
	modelConfig := service.ModelConfig{Name: "Runtime fixture", Protocol: "chat_completions", BaseURL: provider.URL + "/v1", ModelID: "fixture-model", APIKey: &key}
	if liveEventModel {
		u, e := url.Parse(os.Getenv("KIKO_EVENT_MODEL_BASE_URL"))
		if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || os.Getenv("KIKO_EVENT_MODEL_ID") == "" {
			t.Fatal("live event test needs a loopback test model and KIKO_EVENT_MODEL_ID")
		}
		modelConfig.BaseURL, modelConfig.ModelID = u.String(), os.Getenv("KIKO_EVENT_MODEL_ID")
	}
	probe, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: modelConfig})
	if err != nil {
		t.Fatal(err)
	}
	model, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: modelConfig, TestReceipt: probe.Receipt})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = models.Change(ctx, workspace, actor, model.ID, "set-default", model.Version, true); err != nil {
		t.Fatal(err)
	}
	agents := &service.AgentService{Store: NewAgentStore(db)}
	employeeInput := service.AgentCreate{Name: "Runtime", ModelProfileID: model.ID}
	if imageHandoff {
		employeeInput.Name = "KIKO 助手"
	}
	if workMode {
		cfg := modelConfig
		cfg.Name = "Original reviewer model"
		receipt, e := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: cfg})
		if e != nil {
			t.Fatal(e)
		}
		pinned, e := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: cfg, TestReceipt: receipt.Receipt})
		if e != nil {
			t.Fatal(e)
		}
		employeeInput.ModelProfileID = pinned.ID
	}
	if mode == "prompts" {
		employeeInput.Role = "Fixture reports"
		employeeInput.Instruction = "Fixture employee rules"
	}
	agent, err := agents.Create(ctx, workspace, actor, employeeInput)
	if err != nil {
		t.Fatal(err)
	}
	imageEmployee := agent
	if imageHandoff {
		reviewExec(t, db, "UPDATE platform_workspaces SET assistant_agent_id=$2 WHERE id=$1", workspace, agent.ID)
		imageEmployee, err = agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "电商设计师", ModelProfileID: model.ID})
		if err != nil {
			t.Fatal(err)
		}
	}
	if workMode {
		b, e := (&service.AgentService{Store: NewAgentStore(db)}).Create(ctx, workspace, actor, service.AgentCreate{Name: "Handoff B", ModelProfileID: model.ID})
		if e != nil {
			t.Fatal(e)
		}
		c, e := (&service.AgentService{Store: NewAgentStore(db)}).Create(ctx, workspace, actor, service.AgentCreate{Name: "Handoff C", ModelProfileID: model.ID})
		if e != nil {
			t.Fatal(e)
		}
		workMu.Lock()
		work = workRuntimeFixture{b: b.ID, c: c.ID, markUnknown: func() {
			_, err := db.ExecContext(ctx, `UPDATE manager_turns SET has_unknown_tool_results=true WHERE id IN (SELECT s.active_turn_id FROM manager_sessions s JOIN manager_work_assignments a ON a.session_id=s.id WHERE a.summary='WORK-UNKNOWN')`)
			if err != nil {
				t.Error(err)
			}
		}, firstResult: make(chan struct{}, 1), releaseResult: make(chan struct{})}
		if mode == "work-amendment" {
			amendments = newWorkAmendmentRuntime(b.ID)
		}
		workMu.Unlock()
	}

	token := "runtime-http-session"
	if _, err = db.ExecContext(ctx, `INSERT INTO platform_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, service.HashToken(token), actor, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	engineToken := strings.Repeat("e", 40)
	store := &managerrepo.Store{DB: db, SnapshotCapabilities: SnapshotCapabilities, TriggerSecret: []byte(strings.Repeat("t", 32))}
	temp := t.TempDir()
	t.Setenv("KIKO_CONTEXT_ROOT", filepath.Join(temp, "context"))
	// Runner sockets must work even when Engine's temp root alone exceeds the Unix socket limit.
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", filepath.Join(temp, strings.Repeat("long-runtime-", 9)))
	store.RuntimeRoot = filepath.Join(temp, "state")
	capabilities := runtimeCapabilityServicesAt(t, db, store.RuntimeRoot)
	var eventCommitTool string
	if mode == "events" {
		eventCommitTool = installEventTestPlugin(t, ctx, db, capabilities, workspace, actor, agent.ID, eventRepo)
	}
	if workMode || mode == "files" || mode == "video" || mode == "workspace-mcp" || mode == "bash-completion" {
		assets, e := skillasset.NewStore(ctx, skillasset.Config{LocalRoot: store.RuntimeRoot})
		if e != nil {
			t.Fatal(e)
		}
		store.WorkAssets = assets
		t.Cleanup(func() {
			if e := assets.Close(); e != nil {
				t.Error(e)
			}
		})
	}
	svc := &manager.Service{ProjectRoot: filepath.Join(temp, "state"), Store: store, CursorSecret: []byte(strings.Repeat("s", 32))}
	auth := &service.AuthService{Store: &AuthStore{DB: db}}
	mux := http.NewServeMux()
	backend := httptest.NewUnstartedServer(mux)
	podmanMode := os.Getenv("KIKO_SANDBOX_MODE") == "podman"
	if podmanMode || mode == "switch" {
		if err := backend.Listener.Close(); err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		backend.Listener = l
	}
	defer backend.Close()
	_, backendPort, err := net.SplitHostPort(backend.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + net.JoinHostPort("127.0.0.1", backendPort)
	if mode == "workspace-mcp" {
		mountWorkspaceMCPFixture(t, mux, db, auth, agents, models, capabilities, svc, origin, root)
	}
	if cardBrowser != "" {
		mux.Handle("/api/", (&platformcontroller.Server{Auth: auth, Workspaces: &service.WorkspaceService{Store: NewWorkspaceStore(db)}, Agents: agents, Models: models, Origin: origin}).Handler())
		dist := os.Getenv("KIKO_PROXY_WEB_DIST")
		if dist == "" {
			dist = filepath.Join(root, "web", "dist")
		}
		mux.Handle("/", http.FileServer(http.Dir(dist)))
	}
	videoFixture := videoRuntimeFixture{}
	if videoGenMode {
		videoFixture.setup(t, db, capabilities, store, mux, auth, actor, origin)
	}
	imageFixture := imageRuntimeFixture{edit: editMode}
	if imageMode {
		imageFixture.setup(t, db, capabilities, store, mux, auth, actor, origin)
	}
	mux.Handle("POST /api/v1/workspaces/{workspace_id}/agents/{agent_id}/capability-upgrades", (&platformcontroller.Server{Auth: auth, Packages: capabilities.Packages}).Handler())
	(&managercontroller.Server{Videos: videoFixture.service, Images: imageFixture.service, Runtime: capabilities, Service: svc, Engines: store, EngineToken: engineToken, Origin: origin, Authenticate: func(ctx context.Context, raw string) (string, error) { v, err := auth.Me(ctx, raw); return v.ID, err }, ResolveModelKey: func(ctx context.Context, w, a string, c manager.Configuration) (string, error) {
		return models.RuntimeModelKey(ctx, w, a, c.ModelProfileID, c.Protocol, c.BaseURL, c.ModelID)
	}}).Routes(mux)
	delegationHandler, err := delegation.Handler(&manager.Delegation{Manager: svc, Store: store, Secret: engineToken}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/mcp/task-delegation", delegationHandler)
	inputattachments.Register(mux, store, svc, engineToken)
	history, err := grouphistory.Handler(&manager.GroupHistoryRuntime{Store: store, Secret: engineToken}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/mcp/group-history", history)
	management := platformmcp.Tools{Directory: &EmployeeManagementStore{DB: db}, Agents: agents, Packages: capabilities.Packages}
	assistantmcp.MountPlatform(mux, store, engineToken, management.Server(true), management.Server(false))
	if err := humanconfirmation.Register(mux, store, engineToken); err != nil {
		t.Fatal(err)
	}
	if err := workitems.RegisterProgress(mux, store, engineToken); err != nil {
		t.Fatal(err)
	}
	if err := workitems.Register(mux, store, engineToken); err != nil {
		t.Fatal(err)
	}
	if workMode || mode == "events" || mode == "debug" || imageHandoff {
		if err := taskspacehistory.Register(mux, &manager.TaskSpaceHistory{Store: store, CursorSecret: svc.CursorSecret}, engineToken, nil); err != nil {
			t.Fatal(err)
		}
	}
	hubToken := strings.Repeat("h", 40)
	(&managercontroller.ChannelServer{Store: store, Manager: svc, Token: hubToken}).Routes(mux)
	backend.Start()
	backend.URL = origin
	if podmanMode || mode == "switch" {
		t.Setenv("KIKO_SANDBOX_BACKEND_URL", "http://"+net.JoinHostPort("host.containers.internal", backendPort))
	}
	dispatchCtx, stopDispatch := context.WithCancel(ctx)
	dispatchDone := make(chan struct{})
	go func() {
		defer close(dispatchDone)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			if err := errors.Join(
				store.ReconcileWorkItems(dispatchCtx),
				store.Dispatch(dispatchCtx),
				store.ReconcileWorkProgress(dispatchCtx),
				store.ReconcileProcessCompletions(dispatchCtx),
			); err != nil && dispatchCtx.Err() == nil {
				t.Error(err)
			}
			select {
			case <-dispatchCtx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	defer func() { stopDispatch(); <-dispatchDone }()
	client := &http.Client{Timeout: 5 * time.Second}
	if imageMode || videoGenMode {
		client.Timeout = 315 * time.Second
	}
	callFor := func(cookie, method, path string, value any, key string) map[string]any {
		t.Helper()
		var data []byte
		if value != nil {
			var err error
			data, err = json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
		}
		r, err := http.NewRequestWithContext(ctx, method, backend.URL+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Cookie", "kiko_session="+cookie)
		r.Header.Set("X-CSRF-Protection", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var out map[string]any
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			t.Fatalf("%s %s status=%d body=%v", method, path, res.StatusCode, out)
		}
		return out
	}
	call := func(method, path string, value any, key string) map[string]any {
		return callFor(token, method, path, value, key)
	}
	base := "/api/v1/workspaces/" + workspace
	var conversation, session, debugTask string
	if mode == "debug" {
		out := call("POST", base+"/agents/"+agent.ID+"/debug-tasks", map[string]any{"instruction": "  DEBUG-FIRST  ", "package_ids": []string{}}, "")
		debugTask = out["task_id"].(string)
		session = out["session_id"].(string)
	}
	if mode != "workspace-mcp" && mode != "debug" && mode != "events" && mode != "video" && !imageMode && !videoGenMode {
		conversationPath := base + "/conversations"
		if mode == "report" || mode == "bash-completion" || strings.HasPrefix(mode, "card-human") {
			conversationPath += "/web-direct"
			// Ordinary turns use the creator's default confirmation rule;
			// the report advertises the same schemas without that credential.
		}
		conversation = call("POST", conversationPath, map[string]any{"agent_id": agent.ID}, "")["id"].(string)
		session = call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "chat", "input": map[string]string{"text": "remember amber"}}, "first")["id"].(string)
	}
	sessionPath := base + "/sessions/" + session
	var schema string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(os.Getenv("BACKEND_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	q := dsn.Query()
	q.Set("search_path", schema)
	dsn.RawQuery = q.Encode()
	fixtureRoot := root
	if mode != "events" && mode != "video" && !imageMode && !videoGenMode {
		fixtureRoot = confirmationRuntimeRoot(t, root, temp)
	}
	var launchAudit string
	if mode == "report" {
		launchAudit = filepath.Join(temp, "pi-launches.log")
		launcherPath := filepath.Join(fixtureRoot, "agent-engine", "scripts", "pi.sh")
		script, e := os.ReadFile(launcherPath)
		if e != nil {
			t.Fatal(e)
		}
		audit := fmt.Sprintf("#!/bin/sh\nprintf '%%s %%s\\n' \"$$\" \"$*\" >> %s\n", strconv.Quote(launchAudit))
		if e = os.WriteFile(launcherPath, append([]byte(audit), script...), 0700); e != nil {
			t.Fatal(e)
		}
	}
	binary := os.Getenv("KIKO_TEST_ENGINE_BINARY")
	if binary == "" {
		binary = filepath.Join(temp, "agent-engine")
		build := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/agent-engine")
		build.Dir = filepath.Join(root, "agent-engine")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("Engine build: %v %s", err, output)
		}
	}
	stopSignal := os.Interrupt
	host := "runtime-test"
	idleTimeout := "2s"
	if mode == "report" || strings.HasPrefix(mode, "card-human") {
		// Keep the source chat warm while its separate task produces the report.
		idleTimeout = "30s"
	}
	startEngine := func() func() {
		t.Helper()
		logs, err := os.CreateTemp(temp, "engine-*.log")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, binary)
		cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn.String(), "KIKO_BACKEND_URL="+backend.URL, "KIKO_ENGINE_TOKEN="+engineToken, "KIKO_REPO_ROOT="+fixtureRoot, "KIKO_STORAGE_LOCAL_ROOT="+store.RuntimeRoot, "KIKO_ENGINE_HOST_ID="+host, "KIKO_ENGINE_IDLE_TIMEOUT="+idleTimeout)
		cmd.Stderr = logs
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		return func() {
			t.Helper()
			defer func() {
				if t.Failed() {
					data, e := os.ReadFile(logs.Name())
					if e == nil {
						t.Logf("Engine diagnostics: %s", data)
					}
				}
			}()
			if err := cmd.Process.Signal(stopSignal); err != nil {
				t.Log(err)
			}
			select {
			case err := <-done:
				if err != nil && stopSignal != os.Kill {
					content, readErr := os.ReadFile(logs.Name())
					if readErr != nil {
						t.Error(readErr)
					}
					t.Errorf("Engine exit: %v %s", err, content)
				}
			case <-time.After(45 * time.Second):
				_ = cmd.Process.Kill()
				if err := <-done; err != nil {
					t.Logf("forced Engine exit: %v", err)
				}
				t.Error("Engine shutdown timed out")
			}
			if err = logs.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	stopEngine := startEngine()
	defer func() {
		if stopEngine != nil {
			stopEngine()
		}
	}()
	wait := func(test func() bool) {
		t.Helper()
		until := deadline
		if mode != "chat" {
			timeout := 25 * time.Second
			if podmanMode || mode == "switch" || workMode || liveEventModel || mode == "video" || mode == "workspace-mcp" || mode == "human" || strings.HasPrefix(mode, "card-human") {
				timeout = 100 * time.Second
			}
			until = time.Now().Add(timeout)
		}
		for time.Now().Before(until) {
			if test() {
				return
			}
			select {
			case <-ctx.Done():
				if mode != "chat" {
					t.Fatal(ctx.Err())
				}
			case <-time.After(100 * time.Millisecond):
			}
		}
		// The test deadline should not also cut off its read-only diagnostics.
		diagnosticCtx := ctx
		if phase != "" {
			var stopDiagnostics context.CancelFunc
			diagnosticCtx, stopDiagnostics = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer stopDiagnostics()
		}
		var diagnostics []byte
		if e := db.QueryRowContext(diagnosticCtx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('status',status,'error',error)),'[]'::jsonb) FROM manager_turns WHERE session_id=$1`, session).Scan(&diagnostics); e == nil {
			t.Logf("Turn diagnostics: %s", diagnostics)
		}
		if e := db.QueryRowContext(diagnosticCtx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',s.id,'mode',s.mode,'background',s.background_process_count,'block',s.block_reason,'events',(SELECT jsonb_agg(event) FROM manager_session_events e WHERE e.session_id=s.id AND event->>'type'='agent.tool_result'))),'[]'::jsonb) FROM manager_sessions s`).Scan(&diagnostics); e == nil {
			t.Logf("Session/tool diagnostics: %s", diagnostics)
		}
		if phase != "" {
			if e := db.QueryRowContext(diagnosticCtx, `SELECT COALESCE(jsonb_agg(jsonb_build_object(
 'session_id',session_id,'seq',seq,'status',status,'context_state',context_state,'mode',delivery_mode,'turn_id',turn_id)
 ORDER BY created_at),'[]'::jsonb) FROM manager_inputs`).Scan(&diagnostics); e == nil {
				t.Logf("Input diagnostics: %s", diagnostics)
			}
			t.Fatalf("runtime phase %q did not converge after %v within the %v total budget: %v",
				phase, time.Since(phaseStart).Round(time.Millisecond), budget, context.DeadlineExceeded)
		}
		t.Fatal("runtime state did not converge")
	}
	waitStatus := func(status string) {
		t.Helper()
		wait(func() bool {
			turns := call("GET", sessionPath+"/turns", nil, "")["items"].([]any)
			return len(turns) > 0 && turns[len(turns)-1].(map[string]any)["status"] == status
		})
	}
	if videoGenMode {
		videoFixture.verify(t, call, backend.URL, token, workspace, actor, agent)
		return
	}
	if imageMode {
		imageFixture.verify(t, call, backend.URL, token, workspace, actor, imageEmployee, agent)
		return
	}
	if mode == "workspace-mcp" {
		verifyWorkspaceMCP(t, ctx, db, backend.URL, token, workspace, model.ID, wait)
		return
	}
	if mode == "video" {
		verifyVideoEditing(t, db, capabilities, workspace, actor, model.ID, base, backend.URL, token, call, wait)
		return
	}
	if mode == "events" {
		eventWebhookAcceptance(t, ctx, db, store, mux, workspace, actor, agent.ID, eventCommitTool, eventRepo, wait)
		return
	}
	waitStatus("completed")
	if mode == "bash-completion" {
		verifyRuntimeBashCompletion(t, db, session, sessionPath, base, conversation, call, waitStatus, wait)
		return
	}
	if mode == "switch" {
		verifyModeSwitch(t, ctx, db, store.RuntimeRoot, workspace, conversation, session, call, wait, func(mode string) {
			stopEngine()
			stopEngine = nil
			t.Setenv("KIKO_SANDBOX_MODE", mode)
			stopEngine = startEngine()
		})
		return
	}
	if mode == "debug" {
		detail := call("GET", base+"/tasks/"+debugTask, nil, "")
		if detail["task_space_id"] == nil || detail["conversation_id"] != nil {
			t.Fatal(detail)
		}
		replay := call("GET", base+"/trace-replay?kind=task&id="+debugTask, nil, "")
		raw, e := json.Marshal(replay)
		if e != nil || !strings.Contains(string(raw), "DEBUG-FIRST") || !strings.Contains(string(raw), "debug ordinary execution") {
			t.Fatal(string(raw), e)
		}
		return
	}
	if mode == "report" {
		verifyRuntimeReportReminder(t, ctx, db, session, sessionPath, call, wait, &reportCalls, launchAudit, filepath.Join(store.RuntimeRoot, "workspaces", workspace, "sessions", session, "pi", "sessions"), func() {
			name := "Fixture reconfigured employee"
			if _, e := agents.Update(ctx, workspace, actor, agent.ID, service.AgentPatch{Version: agent.Version, Name: &name}); e != nil {
				t.Fatal(e)
			}
		})
		return
	}
	if mode == "capabilities" {
		runtimeCapabilityAcceptance(t, ctx, db, capabilities, workspace, actor, agent.ID, temp, call, wait, func() { stopEngine(); stopEngine = startEngine() })
		return
	}
	if mode == "prompts" {
		testRuntimeEmployeePrompts(t, ctx, capabilities, agents, agent, workspace, actor, conversation, session, call, wait)
		return
	}
	if crashMode {
		var envID, oldContainer, oldEngine, backgroundTask, afterLossInput string
		if podmanMode {
			err = db.QueryRowContext(ctx, `SELECT id,provider_instance_id,manager_engine_id FROM manager_conversation_sandboxes
				WHERE conversation_id=$1 AND state='ready'`, conversation).Scan(&envID, &oldContainer, &oldEngine)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				// A failed crash simulation can leave this test's container alive.
				if t.Failed() {
					cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					if e := exec.CommandContext(cleanup, "podman", "rm", "--force", "--ignore", "--filter", "label=io.kikoteam.environment="+envID).Run(); e != nil {
						t.Errorf("remove test environment: %v", e)
					}
				}
			})
			verifyContainerMounts(t, ctx, oldContainer, store.RuntimeRoot, workspace, session)
			backgroundTask = call("POST", base+"/sessions", map[string]any{"conversation_id": conversation,
				"mode": "task", "input": map[string]string{"text": "task-A start background and write shared"}}, "background-before-loss")["id"].(string)
			wait(func() bool {
				execution := call("GET", base+"/sessions/"+backgroundTask, nil, "")["execution"].(map[string]any)
				return execution["active_turn_id"] == nil && execution["background_process_count"] == float64(1)
			})
		}
		task := call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "task", "input": map[string]string{"text": "crash-during-prompt"}}, "crash")["id"].(string)
		select {
		case <-crashRequest:
		case <-ctx.Done():
			t.Fatal("task did not reach the provider")
		}
		if containerFault {
			args := []string{"rm", "--force", "--time", "0", oldContainer}
			if mode == "container-unresponsive" {
				args = []string{"pause", oldContainer}
			}
			if out, err := exec.CommandContext(ctx, "podman", args...).CombinedOutput(); err != nil {
				if mode == "container-unresponsive" && strings.Contains(string(out), "cannot pause without using Cgroups") {
					if stopOut, stopErr := exec.CommandContext(ctx, "podman", "kill", "--signal", "SIGSTOP", oldContainer).CombinedOutput(); stopErr != nil {
						t.Fatalf("inject container fault: %v %s", stopErr, stopOut)
					}
				} else {
					t.Fatalf("inject container fault: %v %s", err, out)
				}
			}
		} else {
			stopSignal = os.Kill
			stopEngine()
			stopEngine = nil
			host, stopSignal = "replacement-host", os.Interrupt
			if mode == "crash-to-process" {
				t.Setenv("KIKO_SANDBOX_MODE", "process")
			}
			if podmanMode {
				afterLossInput = call("POST", base+"/sessions/"+backgroundTask+"/inputs", map[string]string{"text": "task-read the shared file"}, "after-background-loss")["id"].(string)
			}
			stopEngine = startEngine()
		}
		taskPath := base + "/sessions/" + task
		wait(func() bool {
			items := call("GET", taskPath+"/turns", nil, "")["items"].([]any)
			return len(items) == 1 && items[0].(map[string]any)["status"] == "interrupted"
		})
		call("POST", taskPath+"/inputs", map[string]string{"text": "continue after restart"}, "continue-after-crash")
		wait(func() bool {
			items := call("GET", taskPath+"/turns", nil, "")["items"].([]any)
			return len(items) == 2 && items[1].(map[string]any)["status"] == "completed"
		})
		if podmanMode {
			path := base + "/sessions/" + backgroundTask
			if containerFault {
				afterLossInput = call("POST", path+"/inputs", map[string]string{"text": "task-read the shared file"}, "after-background-loss")["id"].(string)
			}
			wait(func() bool {
				var turnID string
				if err := db.QueryRowContext(ctx, `SELECT id FROM manager_turns WHERE session_id=$1 AND input_id=$2 AND status='completed'`, backgroundTask, afterLossInput).Scan(&turnID); err != nil {
					return false
				}
				events := call("GET", path+"/events?type=agent.tool_result&turn_id="+turnID, nil, "")
				return strings.Contains(fmt.Sprint(events), "shared-value")
			})
			wait(func() bool {
				err := exec.CommandContext(ctx, "podman", "container", "exists", oldContainer).Run()
				var status *exec.ExitError
				return errors.As(err, &status) && status.ExitCode() == 1
			})
			var nextMode, replacement, nextEngine string
			err = db.QueryRowContext(ctx, `SELECT sandbox_mode,COALESCE(provider_instance_id,''),manager_engine_id FROM manager_conversation_sandboxes
				WHERE id=$1 AND instance_generation=2 AND state='ready'`, envID).Scan(&nextMode, &replacement, &nextEngine)
			if err != nil || (oldEngine == nextEngine) != containerFault || nextMode != os.Getenv("KIKO_SANDBOX_MODE") || replacement == oldContainer || (replacement == "") != (nextMode == "process") {
				t.Fatalf("container handoff: next mode=%s new=%s sameEngine=%v error=%v", nextMode, replacement, oldEngine == nextEngine, err)
			}
		}
		return
	}
	if mode == "files" {
		testRuntimeProjectFiles(t, ctx, db, base, workspace, agent.ID, svc.ProjectRoot, backend.URL, token, call, wait)
		testRuntimeAsyncAttachment(t, ctx, db, base, agent.ID, backend.URL, token, call, wait)
		return
	}
	if mode == "work" {
		testRuntimeWorkItems(t, ctx, db, store, base, workspace, actor, agent.ID, conversation, temp, call, wait, work)
		return
	}
	if mode == "work-amendment" {
		testRuntimeWorkAmendments(t, ctx, db, sessionPath, call, wait, amendments)
		return
	}
	if strings.HasPrefix(mode, "card-human") {
		testRuntimeCardHuman(t, db, store, base, workspace, actor, agent.ID, sessionPath, mode == "card-human-background", cardBrowser, origin, token, call, wait, func() { stopEngine(); stopEngine = nil }, func() { host = "card-confirm-replacement"; stopEngine = startEngine() })
		return
	}
	if mode == "human" {
		testRuntimeHumanRequests(t, ctx, db, base, workspace, agent.ID, temp, call, callFor, wait, askReady, releaseAsk)
		return
	}
	markPhase("warm and cold confirmation")
	testRuntimeConfirmations(t, ctx, db, base, agent.ID, call, wait, func() { stopEngine(); stopEngine = startEngine() })
	markPhase("native chat history across restart")
	call("POST", sessionPath+"/inputs", map[string]string{"text": "what did I say?"}, "second")
	wait(func() bool {
		turns := call("GET", sessionPath+"/turns", nil, "")["items"].([]any)
		return len(turns) == 2 && turns[1].(map[string]any)["status"] == "completed"
	})
	stopEngine()
	stopEngine = nil
	// A new Session creates no receipt directory. Leave a stale active pointer
	// beside the native history to exercise resuming a pre-upgrade Session.
	legacy := filepath.Join(store.RuntimeRoot, "workspaces", workspace, "sessions", session, "pi", "input-receipts")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(legacy, "active.json")
	if err := os.WriteFile(marker, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	stopEngine = startEngine()
	call("POST", sessionPath+"/inputs", map[string]string{"text": "after restart"}, "third")
	wait(func() bool {
		turns := call("GET", sessionPath+"/turns", nil, "")["items"].([]any)
		return len(turns) == 3 && turns[2].(map[string]any)["status"] == "completed"
	})
	if data, err := os.ReadFile(marker); err != nil || string(data) != "stale" {
		t.Fatalf("legacy input receipt changed on resume: %v", err)
	}
	markPhase("stop and resume chat")
	call("POST", sessionPath+"/inputs", map[string]string{"text": "slow-response"}, "slow")
	waitStatus("running")
	call("POST", sessionPath+"/stop", map[string]any{}, "")
	waitStatus("canceled")
	call("POST", sessionPath+"/inputs", map[string]string{"text": "continue"}, "continue")
	wait(func() bool {
		turns := call("GET", sessionPath+"/turns", nil, "")["items"].([]any)
		return len(turns) == 5 && turns[4].(map[string]any)["status"] == "completed"
	})
	events := call("GET", sessionPath+"/events?type=agent.message", nil, "")
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "reply:remembered=true:users=3") {
		t.Fatalf("native history not retained: %s", encoded)
	}
	markPhase("reliable input history and SSE")
	turns := call("GET", sessionPath+"/turns", nil, "")["items"].([]any)
	firstTurn := turns[0].(map[string]any)["id"].(string)
	inputs := call("GET", sessionPath+"/events?type=input.updated&turn_id="+firstTurn, nil, "")["items"].([]any)
	if len(inputs) == 0 {
		t.Fatal("turn-filtered input history empty")
	}
	for _, raw := range inputs {
		event := raw.(map[string]any)
		content, ok := event["content"].([]any)
		if !ok || len(content) == 0 || !strings.Contains(content[0].(map[string]any)["text"].(string), "amber") {
			t.Fatal("turn-filtered input snapshot lost original content", event)
		}
	}
	streamCtx, closeStream := context.WithCancel(ctx)
	request, err := http.NewRequestWithContext(streamCtx, "GET", backend.URL+sessionPath+"/events/stream?type=agent.message", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Cookie", "kiko_session="+token)
	stream, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stream.Body)
	found := false
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), "data:") {
			found = true
			break
		}
	}
	closeStream()
	_ = stream.Body.Close()
	if !found {
		t.Fatal("no reliable SSE message")
	}
	markPhase("steering, queue and conversation archive")
	// Identical text has distinct input IDs. The steer joins the active Turn
	// only when consumed, while the queued input waits for another Turn.
	rootInput := call("POST", sessionPath+"/inputs", map[string]string{"text": "steer-base"}, "steer-base")["id"].(string)
	waitStatus("running")
	steerInput := call("POST", sessionPath+"/inputs", map[string]string{"text": "steer-base"}, "steer-new")["id"].(string)
	queuedInput := call("POST", sessionPath+"/inputs", map[string]string{"text": "queue-new", "delivery_mode": "queue"}, "queue-new")["id"].(string)
	wait(func() bool {
		var awaiting bool
		e := db.QueryRowContext(ctx, `SELECT a.context_state='committed' AND b.status='started' AND b.context_state='pending' FROM manager_inputs a,manager_inputs b WHERE a.id=$1 AND b.id=$2`, rootInput, steerInput).Scan(&awaiting)
		return e == nil && awaiting
	})
	close(releaseSteer)
	wait(func() bool {
		var finished bool
		e := db.QueryRowContext(ctx, `SELECT count(*)=3 FROM manager_inputs WHERE id IN ($1,$2,$3) AND status='processed'`, rootInput, steerInput, queuedInput).Scan(&finished)
		return e == nil && finished
	})
	var joined bool
	if e := db.QueryRowContext(ctx, `SELECT a.turn_id=b.turn_id AND a.turn_id<>c.turn_id AND b.context_state='committed' FROM manager_inputs a,manager_inputs b,manager_inputs c WHERE a.id=$1 AND b.id=$2 AND c.id=$3`, rootInput, steerInput, queuedInput).Scan(&joined); e != nil || !joined {
		t.Fatal("steer did not join current Turn or queue ran early", joined, e)
	}
	waitConversationQuiescent(t, ctx, db, conversation, wait)
	call("POST", base+"/conversations/"+conversation+"/archive", map[string]any{}, "")
	wait(func() bool {
		v := call("GET", sessionPath, nil, "")
		return v["lifecycle"] == "archived" && v["execution"].(map[string]any)["state"] == "idle"
	})
	requestsMu.Lock()
	count := requests
	requestsMu.Unlock()
	if count < 4 {
		t.Fatal("missing actual model protocol requests")
	}
	markPhase("concurrent tasks and independent stop")
	// A second Conversation exercises the Environment lifecycle: two
	// independent native contexts, a shared project and per-Session processes.
	conversation = call("POST", base+"/conversations", map[string]any{"agent_id": agent.ID}, "")["id"].(string)
	createTask := func(text, key string) string {
		t.Helper()
		id := call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "task", "input": map[string]string{"text": text}}, key)["id"].(string)
		return base + "/sessions/" + id
	}
	a := createTask("task-A secret-amber start background and write shared", "task-a")
	b := createTask("task-B start background", "task-b")
	background := func(path string) float64 {
		t.Helper()
		v := call("GET", path, nil, "")["execution"].(map[string]any)
		if n, ok := v["background_process_count"].(float64); ok {
			return n
		}
		return -1
	}
	wait(func() bool { return background(a) == 1 && background(b) == 1 })
	time.Sleep(2500 * time.Millisecond)
	if background(a) != 1 || background(b) != 1 {
		t.Fatal("idle release terminated a Session with live background commands")
	}
	project := filepath.Join(temp, "state", "workspaces", workspace, "projects", "conv-"+conversation)
	data, err := os.ReadFile(filepath.Join(project, "shared.txt"))
	if err != nil || string(data) != "shared-value" {
		t.Fatalf("shared project file %q %v", data, err)
	}
	// Task A's Bash command reports its own binding directory; B uses a separate one.
	bindingDir, err := os.ReadFile(filepath.Join(project, "task-a-tmpdir.txt"))
	if err != nil {
		t.Fatal(err)
	}
	aSocket := filepath.Join(string(bindingDir), "m.sock")
	var envID, container string
	err = db.QueryRowContext(ctx, `SELECT id,COALESCE(provider_instance_id,'') FROM manager_conversation_sandboxes
		WHERE conversation_id=$1`, conversation).Scan(&envID, &container)
	if err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(store.RuntimeRoot, "workspaces", workspace, "environments", envID)
	assertRunnerSocket(t, ctx, aSocket, container, true)
	chatPeer := call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "chat", "input": map[string]string{"text": "slow-response while tasks run"}}, "chat-peer")["id"].(string)
	wait(func() bool {
		var ready bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_turns t JOIN manager_sessions s ON s.id=t.session_id
 JOIN manager_conversation_sandboxes b ON b.conversation_id=s.conversation_id
 WHERE s.id=$1 AND t.status='running' AND s.native_host_id=b.host_id)`, chatPeer).Scan(&ready)
		return err == nil && ready
	})
	call("POST", base+"/sessions/"+chatPeer+"/stop", map[string]any{}, "")
	wait(func() bool {
		turns := call("GET", base+"/sessions/"+chatPeer+"/turns", nil, "")["items"].([]any)
		return len(turns) == 1 && turns[0].(map[string]any)["status"] == "canceled"
	})
	if background(a) != 1 || background(b) != 1 {
		t.Fatal("stopping the chat affected a task's background command")
	}
	call("POST", a+"/stop", map[string]any{}, "")
	wait(func() bool { return background(a) == 0 })
	if background(b) != 1 {
		t.Fatal("stopping task A also stopped task B")
	}
	markPhase("idle release, context and progress")
	// Idle release must close only A's MCP listener as well as its Pi. A new
	// Input rebuilds both against the same native context, ledger and token.
	wait(func() bool {
		var engine *string
		err := db.QueryRowContext(ctx, `SELECT engine_id FROM manager_sessions WHERE id=$1`, filepath.Base(a)).Scan(&engine)
		return err == nil && engine == nil
	})
	assertRunnerSocket(t, ctx, aSocket, container, false)
	stateDir := filepath.Join(stateRoot, "sessions", filepath.Base(a), "runner")
	if _, err := os.Stat(filepath.Join(stateDir, "launch.json")); !os.IsNotExist(err) {
		t.Fatal("private launch configuration persisted", err)
	}
	tokenBefore, err := os.ReadFile(filepath.Join(stateDir, "token"))
	if err != nil {
		t.Fatal(err)
	}
	call("POST", a+"/inputs", map[string]string{"text": "task-read after idle release"}, "a-after-idle")
	wait(func() bool {
		v := call("GET", a+"/turns", nil, "")["items"].([]any)
		return len(v) == 2 && v[1].(map[string]any)["status"] == "completed"
	})
	tokenAfter, err := os.ReadFile(filepath.Join(stateDir, "token"))
	if err != nil || !bytes.Equal(tokenBefore, tokenAfter) {
		t.Fatal("idle MCP release rotated the fixed token")
	}
	func() {
		defer close(resumeTaskBModel)
		input := call("POST", b+"/inputs", map[string]string{"text": taskBFollowup}, "read-shared")["id"].(string)
		wait(func() bool {
			select {
			case <-taskBModelReady:
				return true
			default:
				return false
			}
		})
		assertTaskBRejectsOldProgressToken(t, ctx, db, mux, engineToken, filepath.Base(b), input)
	}()
	var followupTurn string
	wait(func() bool {
		v := call("GET", b+"/turns", nil, "")["items"].([]any)
		if len(v) != 2 || v[1].(map[string]any)["status"] != "completed" {
			return false
		}
		followupTurn = v[1].(map[string]any)["id"].(string)
		return true
	})
	events = call("GET", b+"/events?type=agent.message", nil, "")
	encoded, err = json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "shared=true;secret=false") {
		t.Fatalf("shared files or independent context failed: %s", encoded)
	}
	if background(b) != 1 {
		t.Fatal("Task B lost its live background command during the follow-up")
	}
	assertTaskBBackgroundAndProgressTool(t, followupTurn, call("GET", b+"/events?type=agent.tool_result", nil, ""))
	var progressCount int
	var progressSummary string
	if err := db.QueryRowContext(ctx, `SELECT count(*),COALESCE(max(event->>'summary'),'') FROM manager_session_events
 WHERE session_id=$1 AND event->>'type'='task.progress_updated' AND event->>'source'='agent'`, filepath.Base(b)).
		Scan(&progressCount, &progressSummary); err != nil || progressCount != 1 || progressSummary != taskBProgressSummary {
		t.Fatalf("expected only the active Input's progress: count=%d summary=%q error=%v", progressCount, progressSummary, err)
	}
	markPhase("background task across Engine restart")
	// Normal shutdown stops live groups and permits same-host Engine transfer.
	stopEngine()
	stopEngine = nil
	tokenPath := filepath.Join(stateRoot, "sessions", filepath.Base(b), "runner", "token")
	before, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	stopEngine = startEngine()
	restartInput := call("POST", b+"/inputs", map[string]string{"text": "task-read after restart"}, "task-restart")["id"]
	wait(func() bool {
		// A durable completion can resume the same session after Engine transfer.
		// Look for the explicit restart request rather than counting all turns.
		var done bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_turns WHERE input_id=$1 AND status='completed')`, restartInput).Scan(&done)
		return err == nil && done
	})
	after, err := os.ReadFile(tokenPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("Sandbox-lifetime token changed across restart")
	}
	waitConversationQuiescent(t, ctx, db, conversation, wait)
	call("POST", base+"/conversations/"+conversation+"/archive", map[string]any{}, "")
	wait(func() bool {
		var state string
		if err := db.QueryRowContext(ctx, `SELECT state FROM manager_conversation_sandboxes WHERE conversation_id=$1`, conversation).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state == "stopped"
	})
	if _, err = os.Stat(filepath.Join(project, "shared.txt")); err != nil {
		t.Fatal("archive removed project files", err)
	}
	markPhase("delegate task and deliver its report")
	// Use a trusted private Web entry point: the generic conversation can
	// discover task-card schemas but cannot obtain their invocation grant.
	conversation = call("POST", base+"/conversations/web-direct", map[string]string{"agent_id": agent.ID}, "")["id"].(string)
	chat := call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "chat", "input": map[string]string{"text": "delegate-clarify 处理项目，不回滚"}}, "delegate-clarify")["id"].(string)
	chatPath := base + "/sessions/" + chat
	wait(func() bool {
		v := call("GET", chatPath+"/turns", nil, "")["items"].([]any)
		return len(v) == 1 && v[0].(map[string]any)["status"] == "completed"
	})
	var taskCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM manager_tasks WHERE source_chat_session_id=$1`, chat).Scan(&taskCount); err != nil || taskCount != 0 {
		t.Fatal("clarification created a task", taskCount, err)
	}
	answer := map[string]string{"text": "delegate-create 是启智", "delivery_mode": "queue"}
	first := call("POST", chatPath+"/inputs", answer, "clarification-answer")
	if replay := call("POST", chatPath+"/inputs", answer, "clarification-answer"); replay["id"] != first["id"] {
		t.Fatal("clarification replay admitted twice")
	}
	wait(func() bool {
		var done bool
		err := db.QueryRowContext(ctx, `SELECT status='processed' FROM manager_inputs WHERE id=$1`, first["id"]).Scan(&done)
		return err == nil && done
	})
	var delegated string
	if err = db.QueryRowContext(ctx, `SELECT s.id FROM manager_sessions s JOIN manager_tasks t ON t.id=s.task_id JOIN manager_inputs i ON i.id=s.initial_input_id WHERE t.source_chat_session_id=$1 AND i.text LIKE '%不回滚%'`, chat).Scan(&delegated); err != nil {
		t.Fatal("MCP did not atomically create delegated task", err)
	}
	wait(func() bool {
		v := call("GET", base+"/sessions/"+delegated+"/turns", nil, "")["items"].([]any)
		return len(v) == 1 && v[0].(map[string]any)["status"] == "completed"
	})
	// Actual Engine HTTP callback admits and executes a source-labelled report.
	wait(func() bool {
		var reported bool
		e := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM manager_task_reports r JOIN manager_inputs i ON i.id=r.target_input_id WHERE r.target_session_id=$1 AND i.status='processed' AND i.context_state='committed' AND i.source_kind='task_report')`, chat).Scan(&reported)
		return e == nil && reported
	})
	markPhase("query, update and stop delegated task")
	for _, text := range []string{"delegate-list", "delegate-query", "delegate-send 启智改蓝色", "delegate-stop"} {
		call("POST", chatPath+"/inputs", map[string]string{"text": text, "delivery_mode": "queue"}, strings.Fields(text)[0])
		wait(func() bool {
			var complete bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_turns t ON t.id=i.turn_id WHERE i.session_id=$1 AND i.text=$2 AND i.status='processed' AND t.status='completed')`, chat, text).Scan(&complete)
			return err == nil && complete
		})
	}
	var amendedAndStopped bool
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM manager_tasks WHERE source_chat_session_id=$1)=1 AND EXISTS(
 SELECT FROM manager_inputs i JOIN manager_task_card_inputs b ON b.input_id=i.id
 JOIN manager_tasks k ON k.id=b.task_id AND k.card_edition=b.edition
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 WHERE k.source_chat_session_id=$1 AND i.session_id=$2 AND strpos(i.text,$3)>0 AND strpos(e.requirements,$3)>0
 AND strpos(e.requirements,'不回滚')>0 AND e.state='stopped')`, chat, delegated, runtimeDelegationChange).
		Scan(&amendedAndStopped); err != nil || !amendedAndStopped {
		t.Fatal("the original task card was not amended and stopped with its initial restriction intact", err)
	}
	events = call("GET", chatPath+"/events?type=agent.tool_result", nil, "")
	var stopped, busyStops int
	for _, raw := range events["items"].([]any) {
		event := raw.(map[string]any)
		for _, field := range []string{"tool_use_id", "call_no", "name", "title", "source", "status", "input", "output", "input_state", "output_state", "summary", "error", "started_at", "finished_at"} {
			if _, ok := event[field]; !ok {
				t.Fatalf("tool result snapshot missing %s: %v", field, event)
			}
		}
		isStop := event["name"] == "task_card_stop" || event["name"] == runtimeDelegationStopTool
		if event["status"] == "failed" {
			if !isStop || !runtimeDelegationCardBusy(event["output"]) {
				t.Fatalf("delegation tool failed: %v", event)
			}
			busyStops++
		}
		if isStop && event["status"] == "completed" {
			stopped++
		}
	}
	if stopped != 1 || busyStops > runtimeDelegationMaxRetries {
		t.Fatalf("expected one successful stop within retry budget: completed=%d busy=%d", stopped, busyStops)
	}
	uses := call("GET", chatPath+"/events?type=agent.tool_use", nil, "")["items"].([]any)
	for _, raw := range uses {
		status := raw.(map[string]any)["status"]
		if status != "pending" && status != "running" {
			t.Fatal("terminal status emitted as tool_use", status)
		}
	}
	waitConversationQuiescent(t, ctx, db, conversation, wait)
	call("POST", base+"/conversations/"+conversation+"/archive", map[string]any{}, "")
	wait(func() bool {
		var state string
		err := db.QueryRowContext(ctx, `SELECT state FROM manager_conversation_sandboxes WHERE conversation_id=$1`, conversation).Scan(&state)
		return err == nil && state == "stopped"
	})
	markPhase("channel ingress and delivery")
	runtimeChannelAcceptance(t, ctx, db, store, svc, workspace, agent.ID, backend.URL, hubToken, wait)
	markPhase("engine teardown")
}

// The follow-up must see the same builtin process, not just another running
// process; it also needs valid progress MCP credentials for the current Input.
func assertTaskBBackgroundAndProgressTool(t *testing.T, followupTurn string, events map[string]any) {
	t.Helper()
	data, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	type command struct {
		ID    string `json:"process_id"`
		State string `json:"state"`
	}
	var history struct {
		Items []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			TurnID string `json:"turn_id"`
			Output struct {
				Wrapped struct {
					Result struct {
						command
						Items []command `json:"items"`
					} `json:"structuredContent"`
				} `json:"structuredContent"`
			} `json:"output"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &history); err != nil {
		t.Fatal(err)
	}
	var started string
	var running []command
	var progressAuthorized bool
	for _, event := range history.Items {
		if event.Status != "completed" {
			continue
		}
		switch event.Name {
		case "bash_start":
			if event.TurnID != followupTurn {
				started = event.Output.Wrapped.Result.ID
			}
		case "bash_list":
			if event.TurnID == followupTurn {
				running = event.Output.Wrapped.Result.Items
			}
		case "mcp__task_progress__task_card_update_progress", "task_card_update_progress":
			progressAuthorized = progressAuthorized || event.TurnID == followupTurn
		}
	}
	if !progressAuthorized {
		t.Fatal("Task B follow-up did not successfully use the current Input's progress MCP tool")
	}
	for _, entry := range running {
		if started != "" && entry.ID == started && entry.State == "running" {
			return
		}
	}
	t.Fatal("Task B follow-up did not see its original background process still running")
}

// A still-valid signature for the preceding Input cannot update progress
// in the active Turn, whether the preceding or the current ID is sent.
func assertTaskBRejectsOldProgressToken(t *testing.T, ctx context.Context, db *sql.DB, handler http.Handler, secret, session, currentInput string) {
	t.Helper()
	id := manager.DelegationIdentity{SessionID: session}
	var oldInput string
	if err := db.QueryRowContext(ctx, `SELECT s.engine_id,t.assignment_id,t.generation,t.input_id
FROM manager_turns t JOIN manager_sessions s ON s.id=t.session_id
JOIN manager_turns active ON active.id=s.active_turn_id
WHERE s.id=$1 AND active.input_id=$2 AND active.status='running' AND t.turn_no=1
  AND t.assignment_id=active.assignment_id AND t.generation=active.generation`, session, currentInput).
		Scan(&id.EngineID, &id.AssignmentID, &id.Generation, &oldInput); err != nil {
		t.Fatal("Task B did not retain the prior assignment during its follow-up:", err)
	}
	token, err := manager.SignWorkTool(secret, manager.ProgressAudience, oldInput, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{oldInput, currentInput} {
		request := httptest.NewRequest(http.MethodPost, "/mcp/task-progress?profile=task", strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_update_progress","arguments":{"base_plan_version":"0","summary":"旧轮不可更新进度"}}}`))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set(manager.ProgressInputHeader, input)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("MCP-Protocol-Version", "2025-11-25")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if input == currentInput {
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("old progress token bound to a new Input: HTTP %d", response.Code)
			}
			continue
		}
		var rpc struct {
			Result struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				} `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &rpc); err != nil || response.Code != http.StatusOK ||
			!rpc.Result.IsError || rpc.Result.StructuredContent.Error.Code != "work_tool_forbidden" {
			t.Fatalf("preceding Input's exact progress credential must be rejected by active-Turn authorization: HTTP %d, error %t, code %q, parse %v",
				response.Code, rpc.Result.IsError, rpc.Result.StructuredContent.Error.Code, err)
		}
	}
}
