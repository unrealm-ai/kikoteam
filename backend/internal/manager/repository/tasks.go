package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

// Keep execution filtering identical to scanSession, including unknown local
// activity and outstanding stop acknowledgements.
const taskExecutionSQL = `CASE WHEN ` + publicBlockReason + ` IS NOT NULL OR s.background_process_count IS NULL THEN 'blocked' WHEN s.stop_revision>s.applied_stop_revision THEN 'stopping' WHEN s.active_turn_id IS NOT NULL THEN 'running' WHEN EXISTS(SELECT 1 FROM manager_inputs q WHERE q.session_id=s.id AND q.status='queued') THEN 'queued' ELSE 'idle' END`
const taskOwner = ` FROM manager_tasks k JOIN manager_sessions s ON s.id=COALESCE((SELECT ex.id FROM manager_sessions ex WHERE ex.task_id=k.id AND ex.card_released_at IS NULL),CASE WHEN k.card_title IS NOT NULL THEN k.source_chat_session_id END)` + sessionJoins
const cardExecution = `CASE WHEN hb.reason IS NOT NULL THEN 'blocked' WHEN s.mode='chat' THEN CASE WHEN lt.value->>'status'='running' THEN 'running' WHEN li.value->>'status'='queued' THEN 'queued' ELSE 'idle' END ELSE ` + taskExecutionSQL + ` END`

var taskFrom = taskOwner + ` LEFT JOIN manager_task_card_editions ed ON (ed.task_id,ed.edition)=(k.id,k.card_edition)
 LEFT JOIN LATERAL (SELECT to_jsonb(i)-'text' AS value FROM manager_inputs i WHERE i.session_id=s.id AND (s.mode<>'chat' OR EXISTS(SELECT FROM manager_task_card_inputs ci WHERE ci.input_id=i.id AND ci.task_id=k.id AND ci.edition=k.card_edition)) ORDER BY seq DESC LIMIT 1) li ON true
 LEFT JOIN LATERAL (SELECT (to_jsonb(t)-'result_summary'-'error'-'usage')||jsonb_build_object('turn_no',t.turn_no::text) AS value FROM manager_turns t WHERE t.session_id=s.id AND (s.mode<>'chat' OR EXISTS(SELECT FROM manager_task_card_inputs ci WHERE ci.input_id=t.input_id AND ci.task_id=k.id AND ci.edition=k.card_edition)) ORDER BY turn_no DESC LIMIT 1) lt ON true ` + taskHandoffBlock("s", "k", "ed")

// The task's trigger owns a business Space. A recipient Session may use a
// different internal group, which is never a card's advertised association.
const businessCardSpace = `CASE WHEN k.trigger_id IS NOT NULL AND k.card_title IS NOT NULL THEN k.task_space_id END`
const taskColumns = publicSessionColumns + `,k.id,k.created_at,a.name,a.avatar,k.source_chat_session_id,k.source_chat_input_id,li.value,lt.value,
 (SELECT e.event FROM manager_session_events e WHERE e.session_id=s.id AND e.event->>'type'='task.progress_updated'
 AND e.event->>'turn_id'=COALESCE(s.active_turn_id::text,lt.value->>'id') ORDER BY e.seq DESC LIMIT 1),
 (SELECT g.status FROM platform_video_generations g WHERE g.task_id=k.id AND g.stop_revision=s.stop_revision
 AND g.status IN ('submitting','queued','in_progress','saving','pending_review') ORDER BY g.started_at DESC,g.id DESC LIMIT 1),
 CASE WHEN ed.task_id IS NOT NULL THEN jsonb_build_object('title',k.card_title,'goal',k.card_goal,'related_task_id',k.related_task_id,'edition',ed.edition,'version',k.card_version::text,'requirements',ed.requirements,'handoffs',` + cardHandoffHistory + `,'required_files',ed.required_files,'needs_acceptance',ed.needs_acceptance,'state',ed.state,'waiting_confirmation',EXISTS(SELECT FROM manager_human_requests r WHERE r.card_task_id=k.id AND r.card_gate_released_at IS NULL AND r.state IN ('preparing','pending','blocked','revised')),'result',ed.result,'progress',ed.progress-'request_digest'-'metric_key'-'supporting_files'-'supporting_facts',
 'supporting_facts',COALESCE((SELECT jsonb_agg(entry-'turn_id') FROM jsonb_array_elements(COALESCE(ed.progress->'supporting_facts','[]')) entry),'[]'),
 'supporting_materials',COALESCE((SELECT jsonb_agg(entry-'digest'-'session_id') FROM jsonb_array_elements(COALESCE(ed.progress->'supporting_files','[]')) entry),'[]'),
 'files',COALESCE((SELECT jsonb_agg(` + fileFields + `||jsonb_build_object('edition',ca.edition) ORDER BY ca.edition DESC,f.created_at,f.id)
 FROM manager_task_card_artifacts ca JOIN manager_task_artifacts f ON f.id=ca.artifact_id JOIN manager_turns ft ON ft.id=f.turn_id WHERE ca.task_id=k.id),'[]'::jsonb)) END, (` + businessCardSpace + `), (k.trigger_id IS NOT NULL),hb.reason`
const fileFields = `jsonb_build_object('artifact_id',f.id,'name',f.name,'version',f.version,'size_bytes',f.size_bytes,'media_type',f.media_type,'session_id',ft.session_id)`

// scanSession remains the single implementation of execution/admission reads.
type appendedScanner struct {
	scanner
	extra []any
}

func (r appendedScanner) Scan(dest ...any) error { return r.scanner.Scan(append(dest, r.extra...)...) }
func scanTask(row scanner) (service.Task, error) {
	var out service.Task
	var input, turn, progress, card []byte
	var businessSpace, handoffBlockReason *string
	var fromTrigger bool
	r := appendedScanner{scanner: row, extra: []any{&out.TaskID, &out.CreatedAt, &out.Agent.Name, &out.Agent.Avatar, &out.Source.ChatSessionID, &out.Source.ChatInputID, &input, &turn, &progress, &out.VideoGenerationStatus, &card, &businessSpace, &fromTrigger, &handoffBlockReason, &out.WorkItemID}}
	st, err := scanSession(r)
	if err != nil {
		return out, err
	}
	v := st.Session
	out.PlanningState = v.PlanningState
	out.PlanningVersion = v.PlanningVersion
	out.SessionID = v.ID
	out.ConversationID = v.ConversationID
	out.TaskSpaceID = v.TaskSpaceID
	out.Title = v.Title
	out.Agent.ID = v.AgentID
	out.Lifecycle = v.Lifecycle
	out.Execution = v.Execution
	if out.Execution.State == "idle" && handoffBlockReason != nil {
		out.Execution.State, out.Execution.BlockReason = "blocked", handoffBlockReason
	}
	out.Revision = v.Revision
	out.AcceptsInput = v.AcceptsInput
	out.InputBlockReason = v.InputBlockReason
	out.Source.Kind = "unspecified"
	if out.Source.ChatSessionID != nil {
		out.Source.Kind = "chat_delegation"
	}
	if len(input) > 0 {
		if err = json.Unmarshal(input, &out.LatestInput); err != nil {
			return out, err
		}
	}
	if len(turn) > 0 {
		if err = json.Unmarshal(turn, &out.LatestTurn); err != nil {
			return out, err
		}
	}
	if len(progress) > 0 {
		if err = json.Unmarshal(progress, &out.ReportedProgress); err != nil {
			return out, err
		}
	}
	mutable := v.Lifecycle == "active"
	archive := mutable && v.Execution.ActiveTurnID == nil && v.Execution.QueuedInputCount == 0 && v.Execution.BackgroundProcessCount != nil && *v.Execution.BackgroundProcessCount == 0 && (v.Execution.BlockReason == nil || *v.Execution.BlockReason == "remote_tool_outcome_unknown") && st.StopRevision == st.AppliedStopRevision
	archiveReason := "session_busy"
	if !mutable {
		archiveReason = "session_archived"
	}
	rename := mutable
	renameReason := "session_archived"
	if v.TaskSpaceID != nil && !v.AcceptsInput {
		rename = false
		renameReason = "task_space_access_revoked"
	}
	stopReason := "session_archived"
	canStop := mutable && v.PlanningState == "started"
	if v.PlanningState != "started" {
		stopReason = "task_not_started"
	}
	if mutable && service.TaskDetailWaiting(st) {
		canStop, archive = false, false
		stopReason, archiveReason = "task_waiting_for_action", "task_waiting_for_action"
	}
	out.Actions = map[string]service.TaskAction{"rename": taskAction(rename, renameReason), "stop": taskAction(canStop, stopReason), "archive": taskAction(archive, archiveReason)}
	if len(card) > 0 {
		if err = json.Unmarshal(card, &out.Card); err != nil {
			return out, err
		}
		out.Title = &out.Card.Title
		out.TaskSpaceID = businessSpace
		if fromTrigger {
			out.Source.Kind = "trigger"
		}
		out.ReportedProgress = out.Card.Progress
		out.Inline = v.Mode == "chat"
		if out.Inline {
			out.Source.Kind = "chat"
			out.SessionID = ""
			out.PlanningState = "started"
			out.PlanningVersion = 1
			out.Execution = service.Execution{State: "idle", RequiredActions: []service.RequiredAction{}}
			for _, action := range v.Execution.RequiredActions {
				if out.LatestTurn != nil && action.TurnID == out.LatestTurn.ID {
					out.Execution.RequiredActions = append(out.Execution.RequiredActions, action)
				}
			}
			if out.LatestTurn != nil && out.LatestTurn.Status == "running" {
				out.Execution.State = "running"
				out.Execution.ActiveTurnID = &out.LatestTurn.ID
			} else if out.LatestInput != nil && out.LatestInput.Status == "queued" {
				out.Execution.State = "queued"
			}
			for _, op := range []string{"rename", "stop", "archive"} {
				out.Actions[op] = taskAction(false, "inline_task")
			}
		}
	}
	return out, nil
}
func taskAction(allowed bool, reason string) service.TaskAction {
	v := service.TaskAction{Allowed: allowed}
	if !allowed {
		v.Reason = &reason
	}
	return v
}

// A task can participate in several handoffs. Navigation exposes only items whose root is readable.
const relatedWork = ` FROM manager_work_items w WHERE w.workspace_id=s.workspace_id
 AND (w.root_session_id=s.id OR EXISTS(SELECT 1 FROM manager_work_assignments wa WHERE wa.work_item_id=w.id AND wa.session_id=s.id))
 AND ` + boardVisible
const taskReadColumns = taskColumns + `,(SELECT w.id` + relatedWork + ` ORDER BY w.created_at DESC,w.id DESC LIMIT 1)`

func taskSelection(ctx context.Context, actor string, webCards bool) string {
	access := sessionRead(ctx, actor)
	if webCards {
		access = "(" + access + " OR (k.card_title IS NOT NULL AND $5='' AND ($8='' OR (" + businessCardSpace + ")::text=$8) AND $9='' AND " + webCardAccess + "))"
	}
	return taskFrom + ` WHERE s.workspace_id=$1 AND ` + access + `
 AND p.debug_package_ids IS NULL AND ($3='' OR position(lower($3) in lower(COALESCE(k.card_title,s.title,'')))>0 OR k.id::text=lower($3))
 AND ($4='' OR s.agent_id::text=$4) AND ($5='' OR s.conversation_id::text=$5)
 AND ($6='' OR lt.value->>'status'=$6) AND ($7='' OR s.lifecycle=$7) AND ($8='' OR (CASE WHEN k.card_title IS NULL THEN s.task_space_id ELSE (` + businessCardSpace + `) END)::text=$8)
 AND ($9='' OR EXISTS(SELECT 1` + relatedWork + ` AND w.id=NULLIF($9,'')::uuid)) AND (NOT $10 OR k.card_title IS NOT NULL)`
}
func taskArgs(w, actor string, f service.TaskFilter) []any {
	return []any{w, actor, f.Q, f.Agent, f.Conversation, f.LatestTurnStatus, f.Lifecycle, f.TaskSpace, f.WorkItem, f.CardsOnly}
}
func (s *Store) TaskCounts(ctx context.Context, w, actor string, f service.TaskFilter) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cardExecution+`, count(*)`+taskSelection(ctx, actor, webCardsScope(ctx, f.CardsOnly))+` GROUP BY 1`, taskArgs(w, actor, f)...)
	return readStatusCounts(rows, err)
}
func readStatusCounts(rows *sql.Rows, err error) (map[string]int, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Iteration reports errors.
	counts := map[string]int{}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		counts[state] = n
	}
	return counts, rows.Err()
}
func (s *Store) Tasks(ctx context.Context, w, actor string, f service.TaskFilter) ([]service.Task, error) {
	args := append(taskArgs(w, actor, f), f.ExecutionState, f.BeforeID, f.BeforeTime, f.Limit)
	withCardView := webCardsScope(ctx, f.CardsOnly)
	columns := taskReadColumns
	if withCardView {
		columns += ", COALESCE((" + sessionRead(ctx, actor) + "),false), (" + webCardAdmin + " AND NOT manager_web_task_card_can_comment(k.id,$2))"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+taskSelection(ctx, actor, webCardsScope(ctx, f.CardsOnly))+`
 AND ($11='' OR (`+cardExecution+`)=$11) AND ($12='' OR (k.created_at,k.id)<($13::timestamptz,NULLIF($12,'')::uuid))
 ORDER BY k.created_at DESC,k.id DESC LIMIT $14`, args...)
	if err != nil {
		return nil, err
	}
	if !withCardView {
		return scanTasks(rows)
	}
	defer rows.Close() //nolint:errcheck
	out := []service.Task{}
	for rows.Next() {
		var private, admin bool
		v, e := scanTask(appendedScanner{scanner: rows, extra: []any{&private, &admin}})
		if e != nil {
			return nil, e
		}
		if !private || admin {
			v = webCardFacts(v)
		}
		v.AdminCardRead = admin
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanTasks(rows *sql.Rows) ([]service.Task, error) {
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration errors checked below.
	items := []service.Task{}
	for rows.Next() {
		v, e := scanTask(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func (s *Store) Task(ctx context.Context, w, actor, id string) (service.TaskDetail, error) {
	var out service.TaskDetail
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var workSpace, preparing, stopped, adminOnly bool
	adminSQL := "false"
	if webCardsScope(ctx, true) {
		adminSQL = "k.card_title IS NOT NULL AND " + webCardAdmin + " AND NOT manager_web_task_card_can_comment(k.id,$2)"
	}
	row := tx.QueryRowContext(ctx, `SELECT `+taskReadColumns+`,EXISTS(SELECT 1 FROM manager_work_items wi WHERE wi.task_space_id=s.task_space_id),
 `+taskPreparingEnvironment+`,COALESCE(`+taskSettledStop+`,false),(`+adminSQL+`)`+taskFrom+` WHERE s.workspace_id=$1 AND `+sessionRead(ctx, actor)+` AND k.id=$3`, w, actor, id)
	v, err := scanTask(appendedScanner{scanner: row, extra: []any{&workSpace, &preparing, &stopped, &adminOnly}})
	var notFound *service.Error
	if errors.As(err, &notFound) && notFound.Code == "resource_not_found" && webCardsScope(ctx, true) {
		var admin bool
		shared := tx.QueryRowContext(ctx, `SELECT `+taskReadColumns+`, (`+webCardAdmin+` AND NOT manager_web_task_card_can_comment(k.id,$2))`+taskFrom+`
   WHERE s.workspace_id=$1 AND k.id=$3 AND k.card_title IS NOT NULL AND `+webCardAccess, w, actor, id)
		v, err = scanTask(appendedScanner{scanner: shared, extra: []any{&admin}})
		v.AdminCardRead = admin
		if err != nil {
			return out, visibleError(err)
		}
		out.Task = webCardFacts(v)
		return out, tx.Commit()
	}

	if err != nil {
		return out, err
	}
	if adminOnly {
		v.AdminCardRead = true
		out.Task = webCardFacts(v)
		return out, tx.Commit()
	}
	if v.Inline {
		out.Task = v
		out.Actions["supplement"] = taskAction(v.AcceptsInput, "session_archived")
		return out, tx.Commit()
	}
	if out.Progress, err = authenticatedTaskProgress(ctx, tx, w, actor, v, preparing, stopped); err != nil {
		return out, err
	}
	artifacts, err := taskDetailArtifactRows(ctx, tx, v.SessionID, "", true)
	if err != nil {
		return out, err
	}
	out.Artifacts = make([]service.TaskDetailArtifact, 0, len(artifacts))
	for _, a := range artifacts {
		if a.MediaType == "image/png" && len(out.Images) < 20 {
			out.Images = append(out.Images, service.TaskImage{ID: a.ID, Name: a.Name})
		}
		if a.MediaType == "video/mp4" && len(out.Videos) < 20 {
			out.Videos = append(out.Videos, service.TaskImage{ID: a.ID, Name: a.Name})
		}
		out.Artifacts = append(out.Artifacts, service.TaskDetailArtifact{ID: a.ID, Name: a.Name, Size: a.Size})
	}
	if out.VideoGenerations, err = taskVideoStatuses(ctx, tx, id); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Task = v
	out.Actions["supplement"] = service.TaskAction{Allowed: v.AcceptsInput, Reason: v.InputBlockReason}
	if v.AcceptsInput && workSpace {
		out.Actions["supplement"] = taskAction(false, "system_managed_input")
	}
	// All subsequent reads recheck the same Session visibility.
	session, err := s.Session(ctx, w, actor, v.SessionID)
	if err != nil {
		return out, err
	}
	if session.InitialInputID != nil {
		i, e := s.Input(ctx, w, actor, v.SessionID, *session.InitialInputID)
		if e != nil {
			return out, e
		}
		out.InitialInput = &i
	}
	if v.LatestTurn != nil {
		t, e := s.Turn(ctx, w, actor, v.SessionID, v.LatestTurn.ID)
		if e != nil {
			return out, e
		}
		text := ""
		if t.ResultSummary != nil {
			text = *t.ResultSummary
		}
		out.LatestResult = taskResultPreview(t.ID, text)
	}
	return out, nil
}

func taskResultPreview(turn, text string) *service.TaskResultPreview {
	runes := []rune(text)
	truncated := len(runes) > 1600
	if truncated {
		text = string(runes[:1600])
	}
	return &service.TaskResultPreview{TurnID: turn, Text: text, Truncated: truncated}
}

func (s *Store) TaskReports(ctx context.Context, w, actor, id string, f service.ReportFilter) ([]service.TaskReportEntry, error) {
	// An empty list must still distinguish an inaccessible Task from no reports.
	var session string
	err := s.DB.QueryRowContext(ctx, `SELECT CASE WHEN s.mode='task' THEN s.id::text ELSE '' END`+taskOwner+` WHERE s.workspace_id=$1 AND `+sessionRead(ctx, actor)+` AND k.id=$3`, w, actor, id).Scan(&session)
	if err != nil {
		return nil, visibleError(err)
	}
	if session == "" {
		return []service.TaskReportEntry{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id,i.id,i.seq,t.id,CASE WHEN t.error->>'code'='awaiting_confirmation' THEN 'awaiting_confirmation' ELSE COALESCE(t.status,i.status) END,
 CASE WHEN r.status='received' THEN 'pending' WHEN r.id IS NOT NULL THEN r.status WHEN k.source_chat_session_id IS NULL THEN 'not_applicable' WHEN NOT i.report_enabled THEN 'not_enabled' ELSE 'pending' END,
 r.reason,
 CASE WHEN target.id IS NOT NULL AND EXISTS(SELECT 1 `+sessionFrom+` WHERE s.id=r.target_session_id AND s.workspace_id=$1 AND `+sessionRead(ctx, actor)+`) THEN jsonb_build_object('session_id',r.target_session_id,'input_id',target.id,'input_status',target.status,'context_state',target.context_state,'turn_id',target.turn_id,'turn_status',target_turn.status) ELSE NULL END,
 r.created_at, `+turnSupplementJSON+`
 FROM manager_inputs i JOIN manager_sessions origin ON origin.id=i.session_id JOIN manager_tasks k ON k.id=origin.task_id
 LEFT JOIN manager_turns t ON t.input_id=i.id LEFT JOIN manager_task_reports r ON r.source_input_id=i.id
 LEFT JOIN manager_inputs target ON target.id=r.target_input_id LEFT JOIN manager_turns target_turn ON target_turn.id=target.turn_id
 WHERE i.session_id=$3 AND i.workspace_id=$1
 AND EXISTS(SELECT 1 `+sessionFrom+` WHERE s.id=i.session_id AND s.workspace_id=i.workspace_id AND `+sessionRead(ctx, actor)+`)
 AND ((t.status IN ('completed','failed','interrupted','canceled')) OR (i.turn_id IS NULL AND i.status IN ('canceled','rejected')))
 AND ($4='' OR t.id::text=$4) AND ($5='' OR i.id::text=$5) AND ($6::bigint=0 OR i.seq<$6)
 ORDER BY i.seq DESC LIMIT $7`, w, actor, session, f.Turn, f.Input, f.Before, f.Limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration errors checked below.
	items := []service.TaskReportEntry{}
	for rows.Next() {
		var v service.TaskReportEntry
		var target, supplements []byte
		var created *time.Time
		if err = rows.Scan(&v.ReportID, &v.SourceInputID, &v.SourceInputSeq, &v.SourceTurnID, &v.Outcome, &v.Status, &v.Reason, &target, &created, &supplements); err != nil {
			return nil, err
		}
		v.TurnSupplements, err = parseTurnSupplements(supplements)
		if err != nil {
			return nil, err
		}
		v.Target = target
		v.CreatedAt = created
		items = append(items, v)
	}
	return items, rows.Err()
}

func (s *Store) TaskArtifactDownload(ctx context.Context, w, actor, taskID, artifactID string) (service.Artifact, []byte, error) {
	// A task-card result belongs to the original card, not the assignee's
	// private session. Match only published card versions; do not expose other
	// sandbox artifacts or substitute the broad facts-only administrator view.
	if webCardsScope(ctx, true) {
		a, bytes, found, err := s.webCardArtifact(ctx, w, actor, taskID, artifactID)
		if found || err != nil {
			return a, bytes, err
		}
	}
	if machine, ok := platform.WorkspaceMCPFrom(ctx); ok && machine.ID == actor {
		query := `SELECT f.id,f.version,f.name,f.media_type,f.size_bytes` + sessionFrom + `
 JOIN manager_task_artifacts f ON f.id=$4
 WHERE s.workspace_id=$1 AND s.mode='chat' AND c.workspace_mcp AND c.web_user_id=$2 AND ` + workspaceMCPInlineCardArtifact(true)
		a, data, err := s.readPublishedArtifact(ctx, w, query, actor, taskID, artifactID)
		var missing *service.Error
		if !errors.As(err, &missing) || missing.Code != "resource_not_found" {
			return a, data, err
		}
		// A real background publication still uses the existing task access path.
	}
	readSession := func() (string, error) {
		var sessionID string
		err := s.DB.QueryRowContext(ctx, `SELECT s.id`+sessionFrom+` JOIN manager_tasks k ON k.id=s.task_id WHERE s.workspace_id=$1 AND `+sessionRead(ctx, actor)+` AND k.id=$3`, w, actor, taskID).Scan(&sessionID)
		if err != nil {
			return "", visibleError(err)
		}
		return sessionID, nil
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return service.Artifact{}, nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Preserve the operational error.
	var sessionID string
	err = tx.QueryRowContext(ctx, `SELECT s.id`+sessionFrom+` JOIN manager_tasks k ON k.id=s.task_id WHERE s.workspace_id=$1 AND `+sessionRead(ctx, actor)+` AND k.id=$3`, w, actor, taskID).Scan(&sessionID)
	if err != nil {
		return service.Artifact{}, nil, visibleError(err)
	}
	rows, err := taskDetailArtifactRows(ctx, tx, sessionID, artifactID, true)
	if err != nil || len(rows) != 1 {
		if err == nil {
			err = service.Fail("resource_not_found", 404, "产物不存在")
		}
		return service.Artifact{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return service.Artifact{}, nil, err
	}
	if s.WorkAssets == nil {
		return service.Artifact{}, nil, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
	}
	a := rows[0]
	data, err := s.WorkAssets.GetWorkFile(ctx, w, a.Version, a.Size)
	if err != nil {
		return service.Artifact{}, nil, err
	}
	if _, err = readSession(); err != nil {
		return service.Artifact{}, nil, err
	}
	return a, data, nil
}

func (s *Store) webCardArtifact(ctx context.Context, w, actor, taskID, artifactID string) (service.Artifact, []byte, bool, error) {
	var f service.Artifact
	read := func() error {
		return s.DB.QueryRowContext(ctx, `SELECT a.id,a.version,a.name,a.media_type,a.size_bytes
 FROM manager_tasks k JOIN manager_task_card_artifacts f ON f.task_id=k.id JOIN manager_task_artifacts a ON a.id=f.artifact_id
 WHERE k.workspace_id=$1 AND k.id=$3 AND a.id=$4 AND k.card_title IS NOT NULL
 AND manager_web_task_card_can_comment(k.id,$2)
 UNION ALL
 SELECT (item#>>'{file,id}')::uuid,item->>'digest',item->>'name','application/octet-stream',(item->>'size_bytes')::bigint
 FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.progress->'supporting_files','[]')) item
 WHERE k.workspace_id=$1 AND k.id=$3 AND k.card_title IS NOT NULL AND (item#>>'{file,id}')::uuid=$4
 AND manager_web_task_card_can_comment(k.id,$2) LIMIT 1`, w, actor, taskID, artifactID).Scan(&f.ID, &f.Version, &f.Name, &f.MediaType, &f.Size)
	}
	if err := read(); errors.Is(err, sql.ErrNoRows) {
		return f, nil, false, nil
	} else if err != nil {
		return f, nil, false, err
	}
	if s.WorkAssets == nil {
		return f, nil, true, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
	}
	data, err := s.WorkAssets.GetWorkFile(ctx, w, f.Version, f.Size)
	if err != nil {
		return f, nil, true, err
	}
	if err = read(); err != nil {
		return service.Artifact{}, nil, true, visibleError(err)
	}
	return f, data, true, nil
}
