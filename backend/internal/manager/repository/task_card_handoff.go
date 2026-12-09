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
	id, task, session, turn, input, authority, sender, receiver, workspace, facts string
	edition                                                                       int
	epoch, stop                                                                   int64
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
 WHERE a.workspace_id=$1 AND a.id<>$2 AND manager_work_receiver_allows(a.id,$2) AND `+cardHandoffReceiverReady("$4", "$5", "$6")+`
 AND ($3='' OR strpos(lower(a.name||' '||a.role),lower($3))>0) ORDER BY a.name,a.id LIMIT 50`, src.workspace, src.agent, strings.TrimSpace(args.Query), platform.HarnessProtocols("pi"), src.session, platform.HarnessProtocols("codex"))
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
	var epoch int64
	err = tx.QueryRowContext(ctx, `SELECT a.admission_epoch FROM platform_agents a WHERE a.id=$1 AND a.workspace_id=$2
 AND a.id<>$3 AND manager_work_receiver_allows(a.id,$3) AND `+cardHandoffReceiverReady("$4", "$5", "$6")+` FOR SHARE OF a`, args.TargetEmployeeID, src.workspace, src.agent, platform.HarnessProtocols("pi"), src.session, platform.HarnessProtocols("codex")).Scan(&epoch)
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
	changed, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_handoffs(id,task_id,edition,source_session_id,source_turn_id,source_input_id,authority_input_id,
 source_agent_id,target_agent_id,target_epoch,source_stop_revision,operation_id,facts)
 SELECT $1,$2,$3,$4,$5,$6,COALESCE(p.authority_input_id,$7),$8,$9,$10,$11,$12,$13
 FROM manager_inputs i LEFT JOIN manager_task_card_handoffs p ON p.id=i.card_handoff_id WHERE i.id=$7
 ON CONFLICT DO NOTHING`, id, card.ID, card.Edition, src.session, src.turn, src.input, src.authority, src.agent, args.TargetEmployeeID, epoch, src.stopRev, args.OperationID, args.Summary)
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

// A configured local Codex employee is an eligible recipient regardless of
// the sender's harness. Handoff does not probe the recipient's App Server:
// if execution cannot start afterwards the same card stays with that owner.
// Keep the existing API Codex rollout rule and the legacy work-item rule.
func cardHandoffReceiverReady(piProtocols, source, codexProtocols string) string {
	return `((` + workReceiverReady(piProtocols) + `) OR
 (a.enabled AND a.harness='codex' AND (
 EXISTS(SELECT FROM platform_model_profiles p WHERE p.id=a.model_profile_id AND p.workspace_id=a.workspace_id AND p.enabled AND p.validated AND p.harness='codex' AND p.protocol='codex_local')
 OR (EXISTS(SELECT FROM manager_sessions origin WHERE origin.id=` + source + ` AND origin.configuration->>'harness'='codex') AND (
 EXISTS(SELECT FROM platform_model_profiles p WHERE p.id=a.model_profile_id AND p.workspace_id=a.workspace_id AND p.enabled AND p.validated AND p.harness='codex' AND p.protocol=ANY(` + codexProtocols + `::text[]))
 OR EXISTS(SELECT FROM platform_proxy_models p JOIN platform_agent_model_keys k ON k.agent_id=a.id WHERE p.id=a.platform_model_id AND p.enabled AND p.validated AND p.harness='codex' AND p.protocol='openai_responses')
 )))))`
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
	err = tx.QueryRowContext(ctx, `SELECT h.id,h.task_id,h.edition,h.source_session_id,h.source_turn_id,h.source_input_id,
 h.authority_input_id,h.source_agent_id,h.target_agent_id,h.target_epoch,h.source_stop_revision,k.workspace_id,h.facts
 FROM manager_task_card_handoffs h JOIN manager_tasks k ON k.id=h.task_id
 WHERE h.state='safe' ORDER BY h.created_at,h.id FOR UPDATE OF h SKIP LOCKED LIMIT 1`).Scan(&h.id, &h.task, &h.edition, &h.session, &h.turn, &h.input, &h.authority, &h.sender, &h.receiver, &h.epoch, &h.stop, &h.workspace, &h.facts)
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
	var okay bool
	err := tx.QueryRowContext(ctx, `SELECT s.mode,k.card_title,COALESCE(k.task_space_id::text,''),COALESCE(k.handoff_task_space_id::text,''),
 COALESCE(s.created_by,(SELECT m.user_id FROM platform_members m WHERE m.workspace_id=s.workspace_id AND m.role='owner' AND m.status='active' LIMIT 1))::text,
 s.lifecycle='active' AND s.card_released_at IS NULL AND s.stop_revision=$5 AND s.applied_stop_revision=s.stop_revision
 AND s.background_process_count=0 AND s.block_reason IS NULL AND t.status='interrupted' AND t.error->>'code'='awaiting_work_commit'
 AND NOT t.has_unknown_tool_results AND e.state IN ('working','awaiting_files') AND a.admission_epoch=$6
 AND NOT EXISTS(SELECT FROM manager_capability_calls active WHERE active.turn_id=t.id AND active.status='authorized')
 AND manager_input_actor_allowed(authority_input.id) AND manager_work_receiver_allows(a.id,s.agent_id) AND `+cardHandoffReceiverReady("$9", "$1", "$10")+`
 FROM manager_sessions s JOIN manager_turns t ON t.id=$2 AND t.session_id=s.id
 JOIN manager_inputs authority_input ON authority_input.id=$3 AND authority_input.session_id=s.id
 JOIN manager_tasks k ON k.id=$4 AND k.card_title IS NOT NULL JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 JOIN platform_agents a ON a.id=$7 AND a.workspace_id=k.workspace_id
 WHERE s.id=$1 AND k.card_edition=$8
 AND (s.task_id=k.id OR (s.id=k.source_chat_session_id AND NOT EXISTS(SELECT FROM manager_sessions ex WHERE ex.task_id=k.id AND ex.card_released_at IS NULL)))
 FOR UPDATE OF s,k FOR SHARE OF a`, h.session, h.turn, h.input, h.task, h.stop, h.epoch, h.receiver, h.edition, platform.HarnessProtocols("pi"), platform.HarnessProtocols("codex")).Scan(&mode, &title, &originSpace, &handoffSpace, &creator, &okay)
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
	cfg, err := st.Configuration("task")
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
		newInput, h.workspace, newSession, brief, h.epoch, h.id, h.task, originalActor != nil); err != nil {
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
