package runtime

import (
	"context"
	"errors"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type Worker struct {
	Store              *repository.Store
	Backend            *integration.Backend
	Sandboxes          *Sandboxes
	Root, Pi, Launcher string
	Idle               time.Duration
	Log                *slog.Logger
	CodexMCP           *codexlab.MCPBridge
}

func (w *Worker) Run(ctx context.Context, a repository.Assignment, wake <-chan struct{}) {
	var client harnessClient
	var priorModel string
	var runner *integration.Runner
	var warmup *chatRunnerWarmup
	var bridge *chatToolBridge
	var verifiedQuiet bool
	relay := processCompletionRelay{backend: w.Backend, log: w.Log}
	harnessID := NewID()
	var current repository.Work
	lastWork := time.Now()
	defer func() {
		if bridge != nil {
			bridge.close()
		}
		if warmup != nil {
			warmup.cancel()
			// The warming operation owns no execution window, but it might
			// already have opened a Runner binding that must be released.
			<-warmup.done
			if runner == nil {
				runner = warmup.runner
			}
		}
		w.cleanupSession(ctx, current, client, runner)
	}()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		value, err := w.Store.Refresh(ctx, a)
		if errors.Is(err, repository.ErrStale) {
			return
		}
		if err != nil {
			w.Log.Warn("Session state temporarily unavailable", "event", "session.read_failed", "session_id", a.SessionID)
			if !wait(ctx, ticker) {
				return
			}
			continue
		}
		current = value
		if w.reconcilePreviousTurn(ctx, current) {
			wait(ctx, ticker)
			continue
		}
		client, err = closeUnresolvedPi(current, client)
		if err != nil {
			w.Log.Error("Pi close unresolved after remote call", "event", "session.cleanup_failed", "session_id", a.SessionID)
			return
		}
		lazy := mayWarmChat(current)
		if bridge == nil {
			bridge, err = newChatToolBridge()
			lazy = lazy && err == nil
		}
		if warmup != nil && runner == nil {
			select {
			case <-warmup.done:
				if warmup.err == nil {
					runner = warmup.runner
				}
			default:
				if !lazy {
					readyRunner, waitErr := warmup.wait(ctx)
					if waitErr == nil {
						runner = readyRunner
					} else if ctx.Err() != nil {
						return
					}
				}
			}
		}
		if lazy && runner == nil && current.PendingInput && (warmup == nil || warmup.finishedWithError()) {
			warmup = w.warmChatRunner(ctx, current)
		}
		if !lazy && runner == nil && current.Lifecycle == "active" && current.ParentLifecycle == "active" {
			runner, err = w.prepareRunner(ctx, current)
			// A pre-upgrade chat may still be assigned off its Conversation host.
			// Release only a verified idle assignment for regular dispatch.
			if canReassignChat(current, err) {
				return
			}
			if err != nil {
				runner = nil
				w.Log.Warn("Sandbox preparation pending", "event", "sandbox.prepare_pending", "session_id", a.SessionID)
				if e := w.recordActivity(ctx, current, integration.Activity{}, err); e != nil {
					w.Log.Warn("Sandbox activity report pending", "event", "session.activity_pending", "session_id", a.SessionID)
				}
				if !wait(ctx, ticker) {
					return
				}
				continue
			}
		}
		if current.StopRevision > current.AppliedStopRevision && current.ActiveTurnID == nil {
			if runner != nil {
				if err = w.stopRunner(ctx, current, runner); err != nil {
					if !wait(ctx, ticker) {
						return
					}
					continue
				}
			}
			if err = w.Store.AppliedStop(ctx, current, current.StopRevision); err != nil {
				w.Log.Warn("Stop confirmation pending", "event", "session.stop_pending", "session_id", a.SessionID)
			}
			continue
		}
		if current.Lifecycle == "archived" || current.ParentLifecycle == "archived" {
			return
		}
		// Refresh is a lock-free hint; Claim still revalidates identity and
		// eligibility in its transaction. Don't take those locks on an empty queue.
		// A proven quiet chat may proceed without waiting for speculative
		// sandbox preparation. Actual admission still occurs at tools/call.
		if lazy && runner == nil {
			verifiedQuiet = true
		} else if !w.refreshRunnerState(ctx, &current, runner, &verifiedQuiet, &relay) {
			wait(ctx, ticker)
			continue
		}
		if !canAttemptClaim(current) {
			if idleReleasable(current, lastWork, w.Idle, verifiedQuiet) {
				return
			}
			if !waitForWork(ctx, wake, verifiedQuiet) {
				return
			}
			continue
		}
		turn, err := w.Store.Claim(ctx, current, NewID())
		if err != nil {
			if errors.Is(err, repository.ErrStale) {
				return
			}
			w.Log.Warn("Input claim temporarily unavailable", "event", "input.claim_failed", "session_id", a.SessionID)
			if !wait(ctx, ticker) {
				return
			}
			continue
		}
		if turn == nil {
			if idleReleasable(current, lastWork, w.Idle, verifiedQuiet) {
				return
			}
			if !waitForWork(ctx, wake, verifiedQuiet) {
				return
			}
			continue
		}
		verifiedQuiet = false // Tool execution may now add work to the Runner.
		w.logInputClaim(current, *turn, turn.Input, "turn")
		lastWork = time.Now()
		var ok bool
		client, priorModel, harnessID, ok = w.execute(ctx, current, *turn, client, priorModel, harnessID, runner, bridge, warmup)
		if !ok {
			return
		}
	}
}

func (w *Worker) reconcilePreviousTurn(ctx context.Context, current repository.Work) bool {
	if current.ActiveTurnID == nil {
		return false
	}
	interrupted, err := w.Store.InterruptPreviousTurn(ctx, current)
	if err != nil {
		w.Log.Warn("Interrupted Turn reconciliation pending", "event", "turn.recovery_pending", "session_id", current.SessionID)
		return true
	}
	if interrupted && current.ReportToChat != nil {
		if err := w.Backend.ReportTask(ctx, *current.ActiveTurnID); err != nil {
			w.Log.Warn("Task report awaits Hub reconciliation", "event", "task.report_pending", "turn_id", *current.ActiveTurnID)
		}
	}
	return interrupted
}

func canReassignChat(current repository.Work, err error) bool {
	return errors.Is(err, errSandboxNotAssigned) && current.Mode == "chat" &&
		current.BackgroundCount != nil && *current.BackgroundCount == 0 && current.BlockReason == nil
}

func (w *Worker) prepareRunner(ctx context.Context, current repository.Work) (*integration.Runner, error) {
	start := time.Now()
	runner, prep, err := w.Sandboxes.forWork(ctx, current)
	readyAt := time.Now()
	if err == nil && current.Generation > 1 {
		// Open the persistent activity ledger before observing the state of a
		// replacement Runner, whose in-memory bindings start empty.
		_, err = runner.Prepare(ctx, current.SessionID)
	}
	w.Log.Info("Sandbox preparation measured", "event", "sandbox.prepare_timing", "session_id", current.SessionID,
		"assignment_id", current.AssignmentID, "path", prep.path, "lookup_ms", prep.lookup.Milliseconds(),
		"runner_ms", readyAt.Sub(start).Milliseconds(), "restore_ms", time.Since(readyAt).Milliseconds(), "ready", err == nil)
	return runner, err
}

func (w *Worker) refreshRunnerState(ctx context.Context, current *repository.Work, runner *integration.Runner, verifiedQuiet *bool, relay *processCompletionRelay) bool {
	if runner == nil || (!current.PendingInput && *verifiedQuiet && sessionLocallyQuiet(*current)) {
		return true
	}
	state, err := runner.State(ctx, current.SessionID)
	// Transport of terminal evidence is independent of activity certainty or
	// permission to execute another model turn (e.g. an unknown exit).
	settled := err == nil && state.Verified && relay.flush(ctx, *current, runner, state.Completions)
	if !w.ready(ctx, current, state, err) {
		return false
	}
	*verifiedQuiet = sessionLocallyQuiet(*current) && settled
	return true
}

func canAttemptClaim(current repository.Work) bool {
	return current.PendingInput && current.BlockReason == nil && current.BackgroundCount != nil
}

func idleReleasable(current repository.Work, lastWork time.Time, idle time.Duration, verifiedQuiet bool) bool {
	return time.Since(lastWork) > idle && verifiedQuiet && sessionLocallyQuiet(current) && !current.PendingInput
}

func sessionLocallyQuiet(work repository.Work) bool {
	return work.BlockReason == nil && work.BackgroundCount != nil && *work.BackgroundCount == 0
}

func waitForWork(ctx context.Context, wake <-chan struct{}, quiet bool) bool {
	delay := 250 * time.Millisecond
	if quiet {
		delay = time.Second
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return true
	case <-timer.C:
		return true
	}
}

func closeUnresolvedPi(work repository.Work, client harnessClient) (harnessClient, error) {
	if client == nil || work.BlockReason == nil || *work.BlockReason != "remote_tool_outcome_unknown" {
		return client, nil
	}
	if err := client.Close(); err != nil {
		return client, err
	}
	return nil, nil
}

func (w *Worker) ready(ctx context.Context, current *repository.Work, state integration.Activity, err error) bool {
	if !activityAlreadyRecorded(*current, state, err) {
		if reportErr := w.recordActivity(ctx, *current, state, err); reportErr != nil {
			return false
		}
	}
	if !activityKnown(state, err) {
		return false
	}
	count := state.Active
	current.BackgroundCount = &count
	return current.BlockReason == nil
}

func activityKnown(state integration.Activity, err error) bool {
	return err == nil && state.Verified && state.Unknown == 0 && (state.Active > 0 || state.PendingWrites == 0)
}

// Call this only with a fresh Refresh snapshot. Teardown and Turn completion
// deliberately report through the fenced write; their snapshots may be older.
func activityAlreadyRecorded(work repository.Work, state integration.Activity, err error) bool {
	if !activityKnown(state, err) {
		return work.BackgroundCount == nil && work.BlockReason != nil && *work.BlockReason == "sandbox_activity_unknown"
	}
	return work.BackgroundCount != nil && *work.BackgroundCount == state.Active && work.BlockReason == nil
}

func (w *Worker) cleanupSession(ctx context.Context, current repository.Work, client harnessClient, runner *integration.Runner) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if client != nil {
		if err := client.Close(); err != nil {
			w.Log.Error("Pi cleanup failed", "event", "session.cleanup_failed", "session_id", current.SessionID)
			return
		}
	}
	if current.SessionID == "" {
		return
	}
	if runner != nil {
		before, readErr := runner.State(cleanup, current.SessionID)
		state, releaseErr := runner.Release(cleanup, current.SessionID)
		if err := w.recordActivity(cleanup, current, state, releaseErr); err != nil || releaseErr != nil || !state.Quiet() {
			w.Log.Error("Session tool cleanup unresolved", "event", "session.cleanup_failed", "session_id", current.SessionID)
			return
		}
		// A shutdown may stop an active command or interrupt an undelivered
		// receipt. Keep its existing lease recoverable until the next Engine
		// restores the ledger, rather than dropping the session's wake source.
		if current.Lifecycle == "active" && current.ParentLifecycle == "active" &&
			(readErr != nil || !before.Quiet() || len(before.Completions) != 0) {
			return
		}
	}
	latest, err := w.Store.Refresh(cleanup, current.Assignment)
	if err != nil {
		return
	}
	if latest.StopRevision > latest.AppliedStopRevision {
		if err = w.Store.AppliedStop(cleanup, latest, latest.StopRevision); err != nil {
			w.Log.Warn("Stop confirmation pending", "event", "session.stop_pending", "session_id", current.SessionID)
			return
		}
	}
	for _, kind := range []string{"temp", "context"} {
		dir, err := sessionNodePath(kind, current.SessionID)
		if err == nil {
			err = os.RemoveAll(dir)
		}
		if err != nil {
			w.Log.Warn("Session directory cleanup failed", "kind", kind, "session_id", current.SessionID, "error", err)
		}
	}
	if err := w.Backend.Release(cleanup, current); err != nil {
		w.Log.Warn("Assignment release awaits reconciliation", "event", "session.release_pending", "session_id", current.SessionID)
	}
}

func prepareTurnEndpoint(ctx context.Context, runner *integration.Runner, session string, cfg *integration.HarnessConfig, turn repository.Turn) (integration.Endpoint, error) {
	if runner == nil || !cfg.EmployeeResourcesAllowed() || turn.Input.CorrectionOnly {
		return integration.Endpoint{}, nil
	}
	endpoint, err := runner.Prepare(ctx, session)
	if err != nil && cfg.Mode == "chat" && ctx.Err() == nil {
		// No window has opened for this Turn. Keep its conversation tools available.
		if !cfg.FixedChatCatalog {
			cfg.ChatExecution = false
			cfg.Resources = integration.Resources{}
		}
		message := prompts.Text("turn/chat-project-unavailable")
		if cfg.ChatTurnInstruction != nil {
			message = *cfg.ChatTurnInstruction + "\n" + message
		}
		cfg.ChatTurnInstruction = &message
		return integration.Endpoint{}, nil
	}
	return endpoint, err
}

func codexTurnInstructions(prepared pi.Config, servers map[string]codexlab.MCPServer) string {
	instruction := prepared.Instruction
	if !prepared.Chat || !prepared.ChatPromptManaged {
		instruction += "\n\n" + prompts.Text("session/input-source")
	}
	runnerGuidance := ""
	if _, runnerAvailable := servers["kiko_runner"]; runnerAvailable {
		runnerGuidance = "\n" + prompts.Text("session/runner-tool-boundary")
	}
	instruction += "\n\n" + prompts.Fill("session/kiko-tool-boundary", map[string]string{"runner_guidance": runnerGuidance})
	if reminder := renderChatSystemReminder(prepared.HumanTools.ChatClock, prepared.HumanTools.ChatTurnInstruction); reminder != "" {
		instruction += "\n\n" + reminder
	}
	return instruction
}

func (w *Worker) execute(ctx context.Context, current repository.Work, turn repository.Turn, client harnessClient, prior string, harness string, runner *integration.Runner, bridge *chatToolBridge, warmup *chatRunnerWarmup) (nextClient harnessClient, nextSignature, nextHarness string, keep bool) {
	setupStage := "harness_config"
	setupStart := time.Now()
	cfg, err := w.Backend.Config(ctx, current, turn.Input.ID)
	configMS := time.Since(setupStart).Milliseconds()
	var temporaryDir string
	restricted := err == nil && restrictedChatConfirmation(cfg)
	lane := groupNativeLane{}
	if err == nil {
		lane = groupLane(current, cfg, turn.Input)
	}
	if restricted || lane.isolated && !lane.persistent {
		// A restricted confirmation, group report, or unscoped group input
		// must not use the main journal or any persistent group shard.
		mainClient, mainPrior, mainHarness := client, prior, harness
		client, prior, harness = nil, "", ""
		defer func() {
			if client != nil {
				if closeErr := client.Close(); closeErr != nil {
					w.Log.Warn("Isolated harness close failed", "session_id", current.SessionID)
					// Let session cleanup retry this close, rather than
					// restoring a warm client while the other is still live.
					if mainClient != nil {
						_ = mainClient.Close()
					}
					nextClient, nextSignature, nextHarness, keep = client, "", "", false
					return
				}
			}
			if temporaryDir != "" {
				if cleanupErr := os.RemoveAll(temporaryDir); cleanupErr != nil {
					w.Log.Warn("Isolated runtime directory cleanup failed", "session_id", current.SessionID)
				}
			}
			nextClient, nextSignature, nextHarness = mainClient, mainPrior, mainHarness
		}()
	}
	var runnerMS, localMS, piMS, credentialsMS, nativeCommitMS, runnerOpenMS, piCloseMS int64
	var startup pi.StartupTimings
	isCodex := cfg.Configuration.Harness == "codex"
	var endpoint integration.Endpoint
	var phase *chatToolPhase
	if err == nil {
		setupStage = "runner_prepare"
		at := time.Now()
		if bridge != nil && (cfg.FixedChatCatalog || !isCodex && current.Mode == "task" && runner != nil) && cfg.EmployeeResourcesAllowed() && !turn.Input.CorrectionOnly {
			phase = w.newChatToolPhase(ctx, current, turn, runner, warmup)
			defer phase.cancel()
			endpoint = integration.Endpoint{URL: bridge.url, Token: phase.bearer, LocalCatalog: true}
			if isCodex {
				endpoint.URL += "/" // The round-scoped MCP reverse proxy pins this exact path.
				phase.codex = true
				if w.Log != nil {
					phase.onFailure = func(err error) {
						w.Log.Warn("Codex Runner tool failed", "event", "codex.runner_tool_failed", "session_id", current.SessionID, "turn_id", turn.ID, "error", err)
					}
				}
			}
		} else if isCodex || bridge == nil || !cfg.FixedChatCatalog {
			if runner == nil && warmup != nil {
				runner, err = warmup.wait(ctx)
			}
			if err == nil {
				endpoint, err = prepareTurnEndpoint(ctx, runner, current.SessionID, &cfg, turn)
			}
		}
		runnerMS = time.Since(at).Milliseconds()
	}
	var prepared pi.Config
	var signature string
	var servers map[string]codexlab.MCPServer
	var instruction string
	if err == nil {
		switch cfg.Configuration.Harness {
		case "codex":
			if cfg.Configuration.Protocol != "codex_local" && cfg.Configuration.Protocol != "openai_responses" {
				err = errors.New("model protocol incompatible with Codex")
			}
		case "", "pi": // The empty value is compatible with legacy Pi configuration.
			if cfg.Configuration.Protocol == "codex_local" {
				err = errors.New("local Codex model cannot execute in Pi")
			}
		default:
			err = errors.New("unsupported harness")
		}
	}
	if err == nil {
		setupStage = "local_config"
		at := time.Now()
		prepared, signature, err = w.prepareConfiguration(ctx, current, turn, cfg, endpoint)
		localMS = time.Since(at).Milliseconds()
		prepared.HumanTools.ChatClock = chatScheduleClock(current, cfg, time.Now())
		if err == nil && current.Mode == "chat" && !cfg.ReportOnly && !cfg.ConfirmationOnly && turn.Input.HasImageReference {
			appendChatReminder(&prepared, prompts.Text("turn/chat-image-reference-only"))
		}
		if err == nil && (restricted || lane.isolated && !lane.persistent && !isCodex) {
			temporaryDir = filepath.Dir(prepared.RuntimeDirectory)
		}
	}
	if err == nil && isCodex {
		if cfg.WorkRole == "assignee" || cfg.WorkRole == "review" || turn.Input.CorrectionOnly && cfg.CardBoundaryMCPToken == "" {
			err = errors.New("Codex does not support this execution scope")
		} else {
			if !cfg.EmployeeResourcesAllowed() {
				endpoint = integration.Endpoint{}
			}
			servers = labServers(prepared, endpoint, w.Backend.URL, current.Mode == "chat" && cfg.SubSessions && cfg.CardToken != "" && !cfg.ReportOnly)
			if turn.Input.CorrectionOnly {
				// Deliberately empty before mounting the restricted approval lane.
				servers = map[string]codexlab.MCPServer{}
			}
			configureCodexBoundaries(servers, cfg, turn, w.Backend.URL)
			instruction = codexTurnInstructions(prepared, servers)
			var skillPrompt string
			skillPrompt, err = projectCodexResources(w.Root, w.Backend.URL, current, turn, cfg, servers)
			if err == nil && current.CardHandoffExecution && !turn.Input.CorrectionOnly {
				err = requireCodexHandoffCardTools(servers)
			}
			if err == nil {
				if skillPrompt != "" {
					instruction += "\n" + skillPrompt
				}
				signature = labSignature(cfg.Configuration.Protocol+"\x00"+cfg.Configuration.BaseURL+"\x00"+cfg.Configuration.ModelID+"\x00"+cfg.APIKey+"\x00"+cfg.ReasoningEffort, instruction, servers)
				if lane.persistent {
					signature = digest([]byte(signature + "\x00" + lane.key))
				}
			}
		}
	}
	starting := err == nil && (client == nil || !client.Alive() || prior != signature)
	if starting {
		setupStage = "pi_start"
		if client != nil {
			at := time.Now()
			err = client.Close()
			piCloseMS = time.Since(at).Milliseconds()
			client = nil
		}
		if err == nil && !isCodex {
			at := time.Now()
			err = prepared.PrepareHumanTools()
			credentialsMS = time.Since(at).Milliseconds()
		}
		if err == nil {
			harness = NewID()
			nativeID := ""
			if !restricted && !lane.isolated && current.NativeSessionID != nil {
				nativeID = *current.NativeSessionID
			}
			if !isCodex && lane.persistent {
				nativeID, err = groupNativeRecord(prepared.Directory, "")
			}
			at := time.Now()
			if err == nil && isCodex {
				// App Server lists tools before turn/start. The shared local
				// catalogue needs no Runner; only a tool call opens its window.
				if phase != nil {
					phase.harness = harness
					bridge.configure(phase)
					defer bridge.configure(nil)
				}
				client, err = w.startCodex(ctx, current, turn.Input, cfg, instruction, nativeID, servers)
			} else if err == nil {
				var nativeClient *pi.Client
				nativeClient, err = pi.StartObserved(ctx, prepared, nativeID, &startup)
				if err == nil {
					client = nativeClient
				}
			}
			piMS = time.Since(at).Milliseconds()
			if err == nil {
				prior = signature
			}
			if err == nil && lane.persistent && isCodex {
				at := time.Now()
				cx := client.(*bridgedCodex) // startCodex returns this concrete client on success.
				err = writeCodexSessionRecord(cx.recordDirectory, cx.SessionID(), cx.protocol)
				nativeCommitMS = time.Since(at).Milliseconds()
			}
			if err == nil && !restricted && !lane.isolated {
				at := time.Now()
				err = w.Store.SetNative(ctx, current, client.SessionID())
				nativeCommitMS = time.Since(at).Milliseconds()
				if err != nil {
					reason := "native_identity_uncommitted"
					if e := w.Store.Activity(ctx, current, nil, &reason); e != nil {
						w.Log.Error("Native identity commit unresolved", "event", "session.native_unresolved", "session_id", current.SessionID)
					}
				} else if cx, ok := client.(*bridgedCodex); ok {
					if e := writeCodexSessionRecord(cx.recordDirectory, cx.SessionID(), cx.protocol); e != nil && w.Log != nil {
						w.Log.Warn("Codex Session record unavailable", "event", "codex.session_record_failed", "session_id", current.SessionID)
					}
				}
			}
		}
	}
	status, code, summary := "failed", "configuration_unusable", ""
	if errors.Is(err, codexlab.ErrTaskCardMCPUnavailable) {
		code = "task_card_mcp_unavailable"
	}
	if err != nil && isCodex && w.Log != nil {
		w.Log.Warn("Codex lab setup refused", "event", "codex.lab_setup_failed", "session_id", current.SessionID, "error", err)
	}
	if err == nil && phase != nil && !isCodex {
		phase.harness = harness
		bridge.configure(phase)
		defer bridge.configure(nil)
	}
	if err == nil && endpoint.URL != "" && phase == nil {
		setupStage = "runner_open_window"
		at := time.Now()
		err = runner.Open(ctx, current, turn.ID, harness)
		runnerOpenMS = time.Since(at).Milliseconds()
	}
	if err == nil && !starting && !isCodex {
		// Publish the next credentials only after the previous prompt settled
		// and Runner admitted this Turn in the same harness.
		setupStage = "pi_turn_credentials"
		at := time.Now()
		err = prepared.PrepareHumanTools()
		credentialsMS = time.Since(at).Milliseconds()
	}
	if w.Log != nil {
		w.Log.InfoContext(ctx, "Turn setup timings", "event", "turn.setup_stages", "session_id", current.SessionID,
			"input_id", turn.Input.ID, "turn_id", turn.ID, "stage", setupStage,
			"pi_started", starting, "ready", err == nil, "harness_config_ms", configMS, "runner_prepare_ms", runnerMS,
			"local_config_ms", localMS, "pi_start_ms", piMS, "elapsed_ms", time.Since(setupStart).Milliseconds(),
			"pi_close_ms", piCloseMS, "credentials_prepare_ms", credentialsMS, "native_session_commit_ms", nativeCommitMS, "runner_open_window_ms", runnerOpenMS,
			"pi_config_files_ms", startup.Config.Milliseconds(), "pi_history_prepare_ms", startup.History.Milliseconds(),
			"pi_spawn_ms", startup.Spawn.Milliseconds(), "pi_rpc_get_state_ms", startup.RPCState.Milliseconds(),
			"pi_session_metadata_ms", startup.SessionMetadata.Milliseconds())
	}
	if err != nil {
		w.logPromptFailure(ctx, current, turn, promptFailure(setupStage, err), nil)
	}
	if err == nil {
		status, code, summary = w.prompt(ctx, current, turn, client, runner, phase, prepared.RuntimeDirectory, renderPromptInput(current, cfg, turn.Input), (!isCodex && (prepared.HumanTools.Token != "" || prepared.HumanTools.CardConfirmationToken != "")) || (isCodex && cfg.CardBoundaryMCPToken != ""), (!isCodex && (prepared.HumanTools.WorkToken != "" || prepared.HumanTools.CardConfirmationToken != "")) || (isCodex && cfg.CardBoundaryMCPToken != "" && !turn.Input.CorrectionOnly), cfg.ConfirmationOnly,
			isCodex && cfg.EmployeeResourcesAllowed() && (turn.Input.PrincipalType == "web" || turn.Input.PrincipalType == "channel"))
	}
	// The bridge is bound to this turn's tool routes, not a lease
	// that a later Turn or an idle native thread can reuse.
	if isCodex && w.CodexMCP != nil && client != nil {
		if e := client.Close(); e != nil {
			w.Log.Warn("Codex connection close failed", "event", "codex.close_failed", "session_id", current.SessionID)
		}
		client = nil
	}
	if ctx.Err() != nil {
		status = "interrupted"
		code = "engine_shutdown"
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if phase != nil {
		runner = phase.seal()
	}
	if phase != nil && runner != nil || phase == nil && endpoint.URL != "" && current.Mode == "chat" {
		if e := runner.CloseWindow(finish, current.SessionID, turn.ID); e != nil {
			w.Log.Error("Execution window close unresolved", "session_id", current.SessionID, "error", e)
			return client, prior, harness, false
		}
	}
	if runner != nil {
		state, e := runner.State(finish, current.SessionID)
		if e = w.recordActivity(finish, current, state, e); e != nil {
			w.Log.Warn("Activity report pending", "event", "session.activity_pending", "session_id", current.SessionID)
		}
	}
	if err != nil && turn.Input.NeedsContextReceipt {
		if err = w.Store.ContextReceipt(finish, current, turn.Input.ID, "absent"); err != nil {
			w.Log.Error("Context receipt commit failed", "event", "input.context_pending", "session_id", current.SessionID)
			return client, prior, harness, false
		}
	}
	if err = w.Store.Complete(finish, current, turn, status, code, summary); err != nil {
		var sqlFailure interface{ SQLState() string }
		state := ""
		if errors.As(err, &sqlFailure) {
			state = sqlFailure.SQLState()
		}
		w.Log.Error("Turn result commit failed", "event", "turn.commit_failed", "session_id", current.SessionID, "turn_id", turn.ID, "sqlstate", state)
		return client, prior, harness, false
	}
	w.Log.Info("Turn finished", "event", "turn.finished", "session_id", current.SessionID, "turn_id", turn.ID, "input_id", turn.Input.ID, "status", status, "error_code", code)
	if current.Mode == "task" && current.ReportToChat != nil && code != "awaiting_work_commit" && code != "work_boundary_unresolved" {
		if err = w.Backend.ReportTask(finish, turn.ID); err != nil {
			w.Log.Warn("Task report awaits Hub reconciliation", "event", "task.report_pending", "session_id", current.SessionID, "turn_id", turn.ID)
		}
	}
	return client, prior, harness, true
}

func (w *Worker) recordActivity(ctx context.Context, work repository.Work, state integration.Activity, err error) error {
	if !activityKnown(state, err) {
		reason := "sandbox_activity_unknown"
		return w.Store.Activity(ctx, work, nil, &reason)
	}
	return w.Store.Activity(ctx, work, &state.Active, nil)
}
func (w *Worker) stopRunner(ctx context.Context, work repository.Work, runner *integration.Runner) error {
	state, err := runner.Stop(ctx, work.SessionID)
	if e := w.recordActivity(ctx, work, state, err); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	if !state.Quiet() {
		return errors.New("runner cleanup is not quiet")
	}
	return nil
}
func wait(ctx context.Context, t *time.Ticker) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (w *Worker) prompt(ctx context.Context, work repository.Work, turn repository.Turn, client harnessClient, runner *integration.Runner, phase *chatToolPhase, runtimeDirectory, inputText string, humanEnabled, workEnabled, confirmationOnly, allowNativeCommentary bool) (string, string, string) {
	entered := time.Now()
	latest, err := w.Store.Refresh(ctx, work.Assignment)
	refresh := time.Since(entered)
	if err != nil {
		return "failed", "execution_state_unavailable", ""
	}
	if promptStopped(latest, turn) {
		return "canceled", "", ""
	}
	promptCtx, cancel := context.WithCancelCause(ctx)
	executionDeadline := time.Now().Add(executionBudget(work.Mode, confirmationOnly || turn.Input.CorrectionOnly || turn.Input.WorkSubmissionID != nil))
	defer cancel(nil)
	steeringState := &steering{}
	root := turn.Input
	root.Text = inputText
	steeringState.pending.Store(&root)
	writer := &eventWriter{ctx: ctx, store: w.Store, work: work, turn: turn, tools: map[string]*toolState{}, allowNativeCommentary: allowNativeCommentary}
	done := make(chan error, 1)
	requests := make(chan pi.Update)
	pending := make(map[string]nativeConfirmation)
	parked := false
	var confirmErr error
	var boundary executionBoundary
	go func() {
		done <- w.readPrompt(ctx, promptCtx, cancel, writer, client, runtimeDirectory, inputText, requests, steeringState, entered, refresh)
	}()
	check := time.NewTicker(250 * time.Millisecond)
	defer check.Stop()
	stopped := false
	for {
		select {
		case update := <-requests:
			request, e := openConfirmation(promptCtx, w.Store, work, turn.ID, update)
			if e != nil {
				confirmErr = e
				cancel(promptFailure("confirmation_open", e))
				continue
			}
			pending[request.action.RequestID] = request
		case err := <-done:
			if cx, ok := client.(*bridgedCodex); ok {
				sealCtx, sealCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				receipt, uncertain, gateErr := cx.gate.Seal(sealCtx)
				sealCancel()
				writer.humanRequest, writer.workBoundary = "", ""
				switch receipt.Kind {
				case "human":
					writer.humanRequest = receipt.ID
				case "handoff":
					writer.workBoundary = receipt.ID
				}
				writer.humanUnresolved = uncertain == "human"
				writer.workUnresolved = uncertain == "handoff"
				if gateErr != nil {
					// No durable boundary can be released while any call from
					// this native turn could still complete on the other side.
					err = errors.Join(err, gateErr)
					confirmErr = errors.Join(confirmErr, gateErr)
				}
			}
			if phase != nil {
				// A cached runner from an earlier turn does not prove this
				// phase opened a window. seal returns its actual admission.
				runner = phase.seal()
			}
			w.logChatMCPReadiness(ctx, work, turn, runtimeDirectory)
			// After the runtime finishes naturally, settle durable card
			// intents. No assignee starts while the original turn is active.
			if !stopped && boundary.name == "" && confirmErr == nil && (humanEnabled || workEnabled) {
				settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				boundary, confirmErr = w.fenceBoundary(settleCtx, work, turn, client, steeringState, humanEnabled, workEnabled)
				settleCancel()
			}
			// A steer can race the native terminal batch: Pi may append
			// its user event then hit the local provider abort guard before
			// inference. The reader requeued that input instead of committing it.
			if steeringState.lateTerminalSteer && errors.Is(err, pi.ErrPromptAborted) &&
				(writer.humanRequest != "" || writer.workBoundary != "") && context.Cause(promptCtx) == nil {
				err = nil
			}
			switch boundary.kind(writer, stopped) {
			case workBoundaryKind:
				return w.finishWorkBoundary(ctx, writer, client, runner, boundary.id, boundaryError(err, confirmErr))
			case humanBoundaryKind:
				return w.finishHumanRequest(ctx, writer, client, runner, boundary.id, boundaryError(err, confirmErr))
			}
			status, code, summary := w.finishPrompt(ctx, writer, client, steeringState, len(pending) > 0, parked, stopped, err, confirmErr)
			if status == "failed" {
				w.logPromptFailure(ctx, work, turn, context.Cause(promptCtx), errors.Join(err, confirmErr, writer.err))
			}
			if turn.Input.CorrectionOnly && status == "completed" {
				return "failed", "human_reapproval_required", summary
			}
			return status, code, summary
		case <-check.C:
			latest, err := w.Store.Refresh(ctx, work.Assignment)
			if err != nil {
				cancel(promptFailure("assignment_refresh", err))
				if errors.Is(err, repository.ErrStale) {
					stopped = true
				}
				continue
			}
			if promptStopped(latest, turn) {
				stopped = true
				cancel(nil)
			}
			if stopped || promptCtx.Err() != nil {
				continue
			}
			switch {
			case len(pending) > 0:
				if phase != nil {
					runner = phase.usedRunner()
				}
				var retire bool
				retire, confirmErr = w.checkConfirmations(promptCtx, latest, turn, client, runner, pending)
				if confirmErr != nil {
					cancel(promptFailure("confirmation_poll", confirmErr))
					continue
				}
				executionDeadline = time.Now().Add(chatExecutionBudget)
				if retire {
					// Clear explicitly unconsumed steers before closing the native queue.
					confirmErr = w.finishSteering(promptCtx, work, turn, client, steeringState, false)
					if confirmErr == nil {
						confirmErr = client.Close()
					}
					parked = confirmErr == nil
					cancel(promptFailure("confirmation_park", confirmErr))
				}
			default:
				// A confirmation tool grant does not change how an ordinary turn
				// receives input. ClaimSteering isolates the confirmation-only
				// channel scope and separately prioritizes native popup answers.
				if steerErr := w.steerOrExpire(promptCtx, latest, turn, client, steeringState, executionDeadline); steerErr != nil {
					cancel(steerErr)
				}
			}
		case <-ctx.Done():
			cancel(nil)
		}
	}
}
func promptStopped(work repository.Work, turn repository.Turn) bool {
	return work.ParentLifecycle == "archived" || work.Lifecycle == "archived" ||
		(work.StopRevision > work.AppliedStopRevision && turn.Input.Seq <= work.StopSeq)
}

func (w *Worker) finishPrompt(ctx context.Context, writer *eventWriter, client harnessClient, steeringState *steering, pending, parked, stopped bool, err, confirmErr error) (string, string, string) {
	if pending && !client.Alive() && !stopped && confirmErr == nil {
		// EOF alone is insufficient evidence that the old process is gone.
		confirmErr = client.Close()
		parked = confirmErr == nil
	}
	if parked && !stopped {
		writer.flush("interrupted")
		writer.finish()
		if writer.err != nil {
			return "failed", "event_persistence_failed", ""
		}
		return "interrupted", "awaiting_confirmation", writer.answer
	}
	err = errors.Join(err, confirmErr)
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	steerErr := w.finishSteering(finishCtx, writer.work, writer.turn, client, steeringState, stopped)
	finishCancel()
	if steerErr != nil {
		if err == nil {
			w.logPromptFailure(ctx, writer.work, writer.turn, promptFailure("steering_cleanup", steerErr), nil)
		}
		err = errors.Join(err, steerErr)
	}
	status, code := "completed", ""
	var setupFailure promptSetupError
	if stopped {
		status = "canceled"
	} else if errors.As(err, &setupFailure) {
		status, code = "failed", string(setupFailure)
	} else if err != nil || writer.err != nil {
		status = "failed"
		code = "execution_failed"
	}
	messageStatus := "completed"
	if status != "completed" {
		messageStatus = "interrupted"
	}
	writer.flush(messageStatus)
	writer.finish()
	if writer.err != nil {
		status = "failed"
		code = "event_persistence_failed"
	}
	return status, code, writer.answer
}

type promptSetupError string

func (e promptSetupError) Error() string { return "[kiko_" + string(e) + "]" }

func promptSetupFailure(u pi.Update) error {
	if u["type"] != "extension_error" || u["event"] != "before_agent_start" {
		return nil
	}
	for _, err := range [...]promptSetupError{"work_mcp_unavailable", "assistant_mcp_unavailable", "human_mcp_unavailable", "task_space_history_mcp_unavailable"} {
		if u["error"] == err.Error() {
			return err
		}
	}
	return nil
}

func (w *Worker) readPrompt(ctx, promptCtx context.Context, cancel context.CancelCauseFunc, writer *eventWriter, client harnessClient, runtimeDirectory, promptText string, requests chan<- pi.Update, state *steering, entered time.Time, refresh time.Duration) error {
	var setupErr error
	submitted := time.Now()
	var accepted, firstOutput time.Time
	defer func() {
		w.logPiPromptTiming(ctx, writer.work, writer.turn, runtimeDirectory, entered, submitted, accepted, firstOutput, refresh)
	}()
	recordRoot := func(status string) {
		if writer.turn.Input.NeedsContextReceipt {
			if e := w.Store.ContextReceipt(ctx, writer.work, writer.turn.Input.ID, status); e != nil {
				setupErr = e
				cancel(promptFailure("input_delivery", e))
			}
		}
	}
	_, err := client.Prompt(promptCtx, promptText, func() {
		accepted = time.Now()
		recordRoot("committed")
	}, func(u pi.Update) {
		if u["type"] == pi.QueueRemovalUpdate {
			removed, _ := u["steering"].([]string)
			state.recordCancelRemoval(writer.turn, removed)
			return
		}
		if firstOutput.IsZero() && firstPiOutput(u) {
			firstOutput = time.Now()
		}
		if u["type"] == "agent_settled" {
			state.settled.Store(true)
		}
		if e := promptSetupFailure(u); e != nil {
			setupErr = errors.Join(setupErr, e)
		}
		if u["type"] == "extension_ui_request" && u["method"] == "confirm" {
			select {
			case requests <- u:
			case <-promptCtx.Done():
			}
			return
		}
		if u["type"] == "tool_execution_start" && nativeTerminalTool(writer.work.Mode, u) {
			state.terminal.Store(true)
			if queued := state.pending.Load(); queued != nil && queued.ID != writer.turn.Input.ID {
				drainCtx, drainCancel := context.WithTimeout(promptCtx, 3*time.Second)
				e := w.finishSteering(drainCtx, writer.work, writer.turn, client, state, false)
				drainCancel()
				if e != nil {
					setupErr = errors.Join(setupErr, e)
					cancel(promptFailure("steering_cleanup", e))
				}
			}
		}
		if input := state.matchingUser(u); input != nil {
			if input.ID != writer.turn.Input.ID {
				var e error
				if state.terminal.Load() && (writer.humanRequest != "" || writer.workBoundary != "") || writer.humanUnresolved || writer.workUnresolved {
					// A hard terminal receipt closes Pi's provider gate. A later
					// native user event is not evidence of any model processing.
					e = w.Store.ReturnSteering(ctx, writer.work, writer.turn, input.ID)
					state.lateTerminalSteer = e == nil
				} else {
					e = w.Store.ContextReceipt(ctx, writer.work, input.ID, "committed")
				}
				if e != nil {
					setupErr = errors.Join(setupErr, e)
					cancel(promptFailure("input_delivery", e))
					return
				}
			}
			state.pending.CompareAndSwap(input, nil)
		}
		writer.update(u)
		if u["type"] == "tool_execution_end" && nativeTerminalTool(writer.work.Mode, u) && writer.humanRequest == "" &&
			writer.workBoundary == "" && !writer.humanUnresolved && !writer.workUnresolved {
			state.terminal.Store(false) // A definite rejection keeps this turn live.
		}
		if writer.err != nil {
			cancel(promptFailure("event_persistence", writer.err))
		}
	})
	if errors.Is(err, pi.ErrCommandRejected) {
		recordRoot("absent")
	}
	return errors.Join(err, setupErr)
}
