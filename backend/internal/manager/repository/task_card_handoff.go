package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type cardHandoff struct {
	id, task, session, sender, receiver, workspace, facts string
	edition                                               int
	capabilities                                          []byte
}

func cardHandoffText(v string, max int) bool {
	return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= max && !strings.ContainsRune(v, 0)
}

func cardHandoffConflict() error {
	return service.Fail("card_handoff_unavailable", 409, "当前任务卡不能交接，或接手员工已不可用")
}

func (s *Store) CardHandoffTool(ctx context.Context, hs service.HumanRuntimeScope, op string, args service.WorkArguments) (any, error) {
	if args.Files != nil {
		if op != "card_handoff_prepare" || len(args.FilePaths)+len(args.FileIDs) != 0 {
			return nil, service.Fail("invalid_file_ref", 400, "不要同时使用新旧交接文件字段")
		}
		ids, paths, err := service.SplitInputFiles(args.Files)
		if err != nil {
			return nil, err
		}
		if len(ids) != 0 {
			return nil, service.Fail("invalid_file_ref", 400, "跨员工交接仅接受本项目路径；请先取到项目")
		}
		args.FilePaths, args.Files = paths, nil
	}

	if op != "card_handoff_prepare" || len(args.FilePaths) == 0 {
		return s.cardHandoffTool(ctx, hs, op, args, nil, false)
	}
	if err := validateCardHandoffPaths(args.FilePaths); err != nil {
		return nil, err
	}
	probe, err := s.cardHandoffTool(ctx, hs, op, args, nil, true)
	if err != nil {
		return nil, err
	}
	source, snapshot := probe.(cardHandoffFileSource)
	if !snapshot {
		return probe, nil // An identical request already reserved the handoff.
	}
	files, err := s.snapshotCardHandoffFiles(ctx, source, args.FilePaths)
	if err != nil {
		return nil, err
	}
	return s.cardHandoffTool(ctx, hs, op, args, files, false)
}

func (s *Store) cardHandoffTool(ctx context.Context, hs service.HumanRuntimeScope, op string, args service.WorkArguments, files []cardHandoffFile, preflight bool) (any, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	src, err := lockWorkSource(ctx, tx, service.WorkScope{Identity: hs.Identity, InputID: hs.InputID})
	if err != nil {
		return nil, err
	}
	if src.role != "chat" && src.role != "ordinary" {
		return nil, cardHandoffConflict()
	}
	if hs.CardBoundaryProfile != "" {
		profile := "task"
		if src.role == "chat" {
			profile = "chat"
		}
		var correcting, confirming bool
		if err = tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT FROM manager_human_requests r WHERE r.resume_input_id=$1 AND r.session_id=$2 AND r.state='revised'),
 EXISTS(SELECT FROM manager_human_requests r WHERE r.turn_id=$3 AND r.replaces_request_id IS NULL)`,
			src.input, src.session, src.turn).Scan(&correcting, &confirming); err != nil {
			return nil, err
		}
		if hs.CardBoundaryProfile != profile || correcting || op == "card_handoff_prepare" && confirming {
			return nil, cardHandoffConflict()
		}
	}
	if op == "card_handoff_fenced" {
		var fenced bool
		if !service.ValidID(args.BoundaryID) {
			return nil, cardHandoffConflict()
		}
		err = tx.QueryRowContext(ctx, `SELECT fenced_at IS NOT NULL FROM manager_task_card_handoffs WHERE id=$1 AND source_session_id=$2 AND source_turn_id=$3`, args.BoundaryID, src.session, src.turn).Scan(&fenced)
		return map[string]bool{"fenced": fenced}, visibleError(err)
	}
	if src.role != "chat" {
		taskID, err := currentCardTaskID(ctx, tx, src.session)
		if err != nil {
			return nil, err
		}
		if taskID == "" || args.TaskID != "" && args.TaskID != taskID {
			return nil, cardHandoffConflict()
		}
		args.TaskID = taskID
	}
	if !service.ValidID(args.TaskID) {
		return nil, service.Fail("invalid_card", 400, "请提供任务卡 ID")
	}
	var id string
	if op == "card_handoff_prepare" {
		var existingTask, target, key, facts, state string
		err = tx.QueryRowContext(ctx, `SELECT id,task_id,target_agent_id,operation_id,facts,state FROM manager_task_card_handoffs WHERE source_turn_id=$1`, src.turn).Scan(&id, &existingTask, &target, &key, &facts, &state)
		if err == nil {
			if existingTask != args.TaskID || target != args.TargetEmployeeID || key != args.OperationID || facts != args.Summary || state != "preparing" {
				return nil, cardHandoffConflict()
			}
			paths, e := cardHandoffFilePaths(ctx, tx, id)
			if e != nil {
				return nil, e
			}
			if !slices.Equal(paths, args.FilePaths) {
				return nil, cardHandoffConflict()
			}
			return map[string]string{"id": id, "task_id": existingTask, "state": state}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if err = ensureTurnToolCallsOpen(ctx, tx, src.turn); err != nil {
		return nil, err
	}
	card, err := boundCard(ctx, tx, src, args.TaskID)
	if err != nil {
		return nil, err
	}
	if err = ensureCardNotWaiting(ctx, tx, card.ID); err != nil {
		return nil, err
	}
	if op == "card_handoff_candidates" {
		if utf8.RuneCountInString(args.Query) > 100 {
			return nil, service.Fail("invalid_argument", 400, "员工查询过长")
		}
		rows, e := tx.QueryContext(ctx, `SELECT a.id,a.name,a.role FROM platform_agents a
 WHERE a.workspace_id=$1 AND a.id<>$2 AND manager_work_receiver_allows(a.id,$2) AND `+cardHandoffReceiverReady("$4", "$5")+`
 AND ($3='' OR strpos(lower(a.name||' '||a.role),lower($3))>0) ORDER BY a.name,a.id LIMIT 50`, src.workspace, src.agent, strings.TrimSpace(args.Query), platform.HarnessProtocols("pi"), platform.HarnessProtocols("codex"))
		if e != nil {
			return nil, e
		}
		defer func() { _ = rows.Close() }()
		items := []map[string]string{}
		for rows.Next() {
			var id, name, role string
			if e = rows.Scan(&id, &name, &role); e != nil {
				return nil, e
			}
			items = append(items, map[string]string{"id": id, "name": name, "description": role})
		}
		return map[string]any{"items": items}, rows.Err()
	}
	if !service.ValidID(args.TargetEmployeeID) || !cardHandoffText(args.Summary, 4000) || !cardHandoffText(args.OperationID, 160) {
		return nil, service.Fail("invalid_argument", 400, "请选择接手员工并填写已发生的事实")
	}
	var epoch, sourceLifecycle, targetLifecycle int64
	err = tx.QueryRowContext(ctx, `SELECT a.admission_epoch,sender.chat_lifecycle_epoch,a.chat_lifecycle_epoch
 FROM platform_agents a JOIN platform_agents sender ON sender.id=$3 AND sender.workspace_id=$2
 WHERE a.id=$1 AND a.workspace_id=$2 AND sender.enabled AND a.id<>sender.id
 AND manager_work_receiver_allows(a.id,sender.id) AND `+cardHandoffReceiverReady("$4", "$5")+` FOR SHARE OF a,sender`,
		args.TargetEmployeeID, src.workspace, src.agent, platform.HarnessProtocols("pi"), platform.HarnessProtocols("codex")).Scan(&epoch, &sourceLifecycle, &targetLifecycle)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, cardHandoffConflict()
	}
	if err != nil {
		return nil, err
	}
	if preflight {
		scope, e := loadWorkProjectScope(ctx, tx, src.session)
		return cardHandoffFileSource{source: src, project: scope}, e
	}
	id = service.NewID()
	caps, err := s.snapshotCardHandoffCapabilities(ctx, tx, id, src, args.TargetEmployeeID)
	if err != nil {
		return nil, err
	}
	changed, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_handoffs(id,task_id,edition,source_session_id,source_turn_id,source_input_id,authority_input_id,
 source_agent_id,target_agent_id,target_epoch,source_stop_revision,operation_id,facts,source_lifecycle_epoch,target_lifecycle_epoch,target_capabilities)
 SELECT $1,$2,$3,$4,$5,$6,COALESCE(p.authority_input_id,$7),$8,$9,$10,$11,$12,$13,$14,$15,$16
 FROM manager_inputs i LEFT JOIN manager_task_card_handoffs p ON p.id=i.card_handoff_id WHERE i.id=$7
 ON CONFLICT DO NOTHING`, id, card.ID, card.Edition, src.session, src.turn, src.input, src.authority, src.agent, args.TargetEmployeeID, epoch, src.stopRev, args.OperationID, args.Summary, sourceLifecycle, targetLifecycle, caps)
	if err != nil {
		return nil, err
	}
	n, err := changed.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, cardHandoffConflict()
	}
	if err = insertCardHandoffFiles(ctx, tx, id, files); err != nil {
		return nil, err
	}
	if err = cardVersion(ctx, tx, card); err != nil {
		return nil, err
	}
	return map[string]string{"id": id, "task_id": card.ID, "state": "preparing"}, tx.Commit()
}

func (s *Store) snapshotCardHandoffCapabilities(ctx context.Context, tx *sql.Tx, id string, src workSource, receiver string) ([]byte, error) {
	caps := platform.ExecutionCapabilities{ID: service.NewID(), Packages: []platform.CapabilityPackage{}, Accounts: []platform.RuntimeAccountPin{}}
	if s.SnapshotCapabilities != nil {
		var err error
		scope := platform.WithWorkExecution(ctx, platform.WorkExecution{AssignmentID: id, SourceAgentID: src.agent})
		caps, err = s.SnapshotCapabilities(scope, tx, src.workspace, "", receiver)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(caps)
}

// Receiver readiness follows the recipient's engine and model, not the sender's
// engine. There is no App Server probe here: a startup failure after dispatch
// leaves the same card with the new owner. Legacy work items keep their own rule.
func cardHandoffReceiverReady(piProtocols, codexProtocols string) string {
	return `((` + workReceiverReady(piProtocols) + `) OR
 (a.enabled AND a.harness='codex' AND (
 EXISTS(SELECT FROM platform_model_profiles p WHERE p.id=a.model_profile_id AND p.workspace_id=a.workspace_id AND p.enabled AND p.validated AND p.protocol=ANY(` + codexProtocols + `::text[])
 AND (p.protocol<>'codex_local' OR COALESCE((SELECT enabled FROM platform_developer_mode_settings WHERE singleton),false)))
 OR EXISTS(SELECT FROM platform_proxy_models p JOIN platform_agent_model_keys k ON k.agent_id=a.id WHERE p.id=a.platform_model_id AND p.enabled AND p.validated AND p.protocol<>'codex_local' AND p.protocol=ANY(` + codexProtocols + `::text[]))
 )))`
}

func (s *Store) ReconcileCardHandoffs(ctx context.Context) error {
	for range 20 {
		processed, err := s.commitNextCardHandoff(ctx)
		if err != nil || !processed {
			return err
		}
	}
	return nil
}

func (s *Store) commitNextCardHandoff(ctx context.Context) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var h cardHandoff
	err = tx.QueryRowContext(ctx, `SELECT h.id,h.task_id,h.edition,h.source_session_id,h.source_agent_id,h.target_agent_id,k.workspace_id,h.facts,h.target_capabilities
 FROM manager_task_card_handoffs h JOIN manager_tasks k ON k.id=h.task_id
 WHERE h.state='safe' ORDER BY h.created_at,h.id FOR UPDATE OF h SKIP LOCKED LIMIT 1`).Scan(&h.id, &h.task, &h.edition, &h.session, &h.sender, &h.receiver, &h.workspace, &h.facts, &h.capabilities)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `SAVEPOINT card_handoff_dispatch`); err != nil {
		return false, err
	}
	if err = s.dispatchCardHandoff(ctx, tx, h); err != nil {
		var denied *service.Error
		var deniedPlatform *platform.Error
		if !errors.As(err, &denied) && !errors.As(err, &deniedPlatform) && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT card_handoff_dispatch`); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE manager_task_card_handoffs SET state='blocked',error_code='card_handoff_unavailable' WHERE id=$1`, h.id); err != nil {
			return false, err
		}
		if err = cardVersion(ctx, tx, cardBinding{ID: h.task}); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (s *Store) dispatchCardHandoff(ctx context.Context, tx *sql.Tx, h cardHandoff) error {
	var mode, title, originSpace, handoffSpace, creator string
	var receiverEpoch int64
	var okay bool
	err := tx.QueryRowContext(ctx, `SELECT s.mode,k.card_title,COALESCE(k.task_space_id::text,''),COALESCE(k.handoff_task_space_id::text,''),
 COALESCE(s.created_by,(SELECT m.user_id FROM platform_members m WHERE m.workspace_id=s.workspace_id AND m.role='owner' AND m.status='active' LIMIT 1))::text,
 a.admission_epoch,s.lifecycle='active' AND COALESCE(cv.lifecycle,space.lifecycle)='active' AND s.card_released_at IS NULL AND s.stop_revision=h.source_stop_revision AND s.applied_stop_revision=s.stop_revision
 AND s.background_process_count=0 AND s.block_reason IS NULL AND t.status='interrupted' AND t.error->>'code'='awaiting_work_commit'
 AND NOT t.has_unknown_tool_results AND e.state IN ('working','awaiting_files')
 AND NOT EXISTS(SELECT FROM manager_capability_calls active WHERE active.turn_id=t.id AND active.status='authorized')
 AND CASE WHEN h.target_lifecycle_epoch IS NOT NULL THEN
   a.enabled AND a.chat_lifecycle_epoch=h.target_lifecycle_epoch
   AND sender.enabled AND sender.chat_lifecycle_epoch=h.source_lifecycle_epoch
   AND COALESCE(manager_admitted_chat_input_live(source.id),manager_ordinary_task_from_admitted_chat(source.id),true)
   AND (k.trigger_id IS NULL OR manager_trigger_handoff_version_live(k.trigger_id,k.workspace_id,k.agent_id,k.trigger_version))
 ELSE a.admission_epoch=h.target_epoch AND manager_input_actor_allowed(source.id) AND manager_work_receiver_allows(a.id,s.agent_id) AND `+cardHandoffReceiverReady("$2", "$3")+` END
 FROM manager_task_card_handoffs h
 JOIN manager_sessions s ON s.id=h.source_session_id AND s.agent_id=h.source_agent_id
 LEFT JOIN manager_conversations cv ON cv.id=s.conversation_id AND cv.workspace_id=s.workspace_id
 LEFT JOIN manager_task_spaces space ON space.id=s.task_space_id AND space.workspace_id=s.workspace_id
 JOIN manager_turns t ON t.id=h.source_turn_id AND t.session_id=s.id AND t.workspace_id=s.workspace_id
 JOIN manager_inputs source ON source.id=h.source_input_id AND source.id=t.input_id AND source.session_id=s.id
 JOIN manager_tasks k ON k.id=h.task_id AND k.workspace_id=s.workspace_id AND k.card_title IS NOT NULL
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 JOIN platform_agents a ON a.id=h.target_agent_id AND a.workspace_id=k.workspace_id
 JOIN platform_agents sender ON sender.id=h.source_agent_id AND sender.workspace_id=k.workspace_id
 WHERE h.id=$1 AND h.state='safe' AND h.fenced_at IS NOT NULL AND k.card_edition=h.edition
 AND (s.task_id=k.id OR (s.id=k.source_chat_session_id AND NOT EXISTS(SELECT FROM manager_sessions ex WHERE ex.task_id=k.id AND ex.card_released_at IS NULL)))
 FOR UPDATE OF s,k FOR SHARE OF a,sender`, h.id, platform.HarnessProtocols("pi"), platform.HarnessProtocols("codex")).Scan(&mode, &title, &originSpace, &handoffSpace, &creator, &receiverEpoch, &okay)
	if err != nil {
		return err
	}
	if !okay {
		return cardHandoffConflict()
	}
	if err = ensureCardNoConfirmation(ctx, tx, h.task); err != nil {
		return err
	}
	newSession, newInput := service.NewID(), service.NewID()
	space := originSpace
	if space == "" {
		space = handoffSpace
		if space == "" {
			space = service.NewID()
			// The locked card owns this private grouping. Never resolve it
			// through a caller-controlled business key.
			if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_spaces(id,workspace_id,created_by) VALUES($1,$2,$3)`, space, h.workspace, creator); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE manager_tasks SET handoff_task_space_id=$2 WHERE id=$1`, h.task, space); err != nil {
				return err
			}
		}
	}
	st := sessionTx{ctx: platform.WithWorkExecution(ctx, platform.WorkExecution{AssignmentID: h.id, SourceAgentID: h.sender}), tx: tx, store: s,
		target: service.Target{Workspace: h.workspace, Session: newSession, AgentID: h.receiver, TaskSpaceID: space}}
	st.state.AgentID = h.receiver
	cfg, err := cardHandoffConfiguration(&st, h.capabilities)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	// Release only this card's previous background execution. Never touch a
	// main chat's lifecycle or block its queue for the handoff.
	if mode == "task" {
		if _, err = tx.ExecContext(ctx, `UPDATE manager_sessions SET card_released_at=now() WHERE id=$1`, h.session); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_sessions(id,workspace_id,agent_id,task_id,task_space_id,task_space_agent_epoch,
 created_by,mode,title,configuration,last_input_seq,card_handoff_execution)
 VALUES($1,$2,$3,$4,$5,1,
 $6,'task',$7,$8,1,true)`, newSession, h.workspace, h.receiver, h.task, space, creator, title, raw); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_task_card_handoffs SET state='committed',destination_session_id=$2 WHERE id=$1`, h.id, newSession); err != nil {
		return err
	}
	var originalActor any
	if err = tx.QueryRowContext(ctx, `SELECT source_chat_session_id FROM manager_tasks WHERE id=$1`, h.task).Scan(&originalActor); err != nil {
		return err
	}
	attachments, err := cardHandoffFileRefs(ctx, tx, h.id)
	if err != nil {
		return err
	}
	// The authorized task card snapshot supplies the requirements. Keep
	// the handoff input focused on the handoff facts and selected files.
	body, err := json.Marshal(struct {
		Facts       string           `json:"handoff_facts"`
		TaskID      string           `json:"task_id"`
		Attachments []cardHandoffRef `json:"handoff_attachments,omitempty"`
	}{h.facts, h.task, attachments})
	if err != nil {
		return err
	}
	brief := prompts.Fill("input/task-card-handoff", map[string]string{"payload_json": string(body)})
	if len(attachments) != 0 {
		brief += "\n" + prompts.Text("input/task-card-handoff-attachments")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,seq,text,source_kind,delivery_mode,admission_epoch,
 card_handoff_id,focus_task_id,report_enabled) VALUES($1,$2,$3,1,$4,'system','queue',$5,$6,$7,$8)`,
		newInput, h.workspace, newSession, brief, receiverEpoch, h.id, h.task, originalActor != nil); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3)`, newInput, h.task, h.edition); err != nil {
		return err
	}
	if err = st.SetInitialInput(newInput); err != nil {
		return err
	}
	if err = st.Event("session.created", nil, nil, map[string]any{"session_id": newSession, "task_id": h.task}); err != nil {
		return err
	}
	if err = workInputEvent(&st, newInput); err != nil {
		return err
	}
	return cardVersion(ctx, tx, cardBinding{ID: h.task})
}

// Fresh model availability is a resource check, not a re-admission of the
// recipient's accepted ability package. Pre-migration handoffs retain their
// existing dispatch semantics.
func cardHandoffConfiguration(st *sessionTx, frozen []byte) (service.Configuration, error) {
	if len(frozen) == 0 {
		return st.Configuration("task")
	}
	cfg, err := st.modelConfiguration("task")
	if err != nil {
		return cfg, err
	}
	var caps platform.ExecutionCapabilities
	if err := json.Unmarshal(frozen, &caps); err != nil {
		return cfg, err
	}
	cfg.Capabilities = &caps
	for _, pack := range caps.Packages {
		for _, pin := range pack.Skills {
			if !slices.Contains(cfg.Skills, pin.SkillID) {
				cfg.Skills = append(cfg.Skills, pin.SkillID)
			}
		}
		for _, pin := range pack.Plugins {
			if !slices.Contains(cfg.Plugins, pin.PluginID) {
				cfg.Plugins = append(cfg.Plugins, pin.PluginID)
			}
		}
	}
	return cfg, nil
}
