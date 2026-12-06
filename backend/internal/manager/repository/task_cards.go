package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type cardBinding struct {
	ID      string
	Edition int
}

func (s *Store) SessionArtifact(ctx context.Context, w, actor, session, id string) (service.Artifact, []byte, error) {
	var a service.Artifact
	query := `SELECT f.id,f.version,f.name,f.media_type,f.size_bytes` + sessionFrom + ` JOIN manager_turns ft ON ft.session_id=s.id JOIN manager_task_artifacts f ON f.turn_id=ft.id WHERE s.workspace_id=$1 AND ` + sessionRead(ctx, actor) + ` AND s.id=$3 AND f.id=$4 AND manager_web_chat_allowed(c,$2) AND (s.mode='chat' OR EXISTS(SELECT FROM manager_task_card_artifacts ca WHERE ca.artifact_id=f.id AND ca.task_id=s.task_id))`
	read := func() error {
		return visibleError(s.DB.QueryRowContext(ctx, query, w, actor, session, id).Scan(&a.ID, &a.Version, &a.Name, &a.MediaType, &a.Size))
	}
	if err := read(); err != nil {
		return a, nil, err
	}
	if s.WorkAssets == nil {
		return a, nil, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
	}
	data, err := s.WorkAssets.GetWorkFile(ctx, w, a.Version, a.Size)
	if err == nil {
		err = read()
	}
	return a, data, err
}

func (s *Store) DecideCard(ctx context.Context, w, actor, id string, edition int, decision string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // The committed transaction is already closed.
	var state string
	var inline bool
	var currentEdition int
	if err = tx.QueryRowContext(ctx, `SELECT e.state,s.mode='chat',e.edition`+taskOwner+` JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) WHERE s.workspace_id=$1 AND `+sessionRead(ctx, actor)+` AND manager_web_chat_allowed(c,$2) AND s.lifecycle='active' AND c.lifecycle='active' AND platform_agent_web_allowed(s.workspace_id,s.agent_id,$2) AND k.id=$3 FOR UPDATE OF k,e`, w, actor, id).Scan(&state, &inline, &currentEdition); err != nil {
		return visibleError(err)
	}
	if currentEdition != edition {
		return cardConflict()
	}
	if state == decision {
		return nil
	}
	accept := decision == "delivered" && state == "review"
	cancel := decision == "stopped" && inline && (state == "working" || state == "awaiting_files" || state == "review")
	if !accept && !cancel {
		return cardConflict()
	}
	if _, err = tx.ExecContext(ctx, "UPDATE manager_task_card_editions SET state=$3 WHERE task_id=$1 AND edition=$2", id, edition, decision); err != nil {
		return err
	}
	if err = cardVersion(ctx, tx, cardBinding{ID: id}); err != nil {
		return err
	}
	return tx.Commit()
}

func cardConflict() error {
	return service.Fail("card_changed", 409, "任务已交接、停止或修订，请读取当前任务后继续")
}

// Chat writes name their target explicitly. Preserve an older binding to fence
// stale writers, and never infer an edition or a task from recency.
func bindCurrentChatCard(ctx context.Context, tx *sql.Tx, src workSource, id string) error {
	if src.role != "chat" || id == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition)
 SELECT i.id,k.id,k.card_edition FROM manager_inputs i JOIN manager_tasks k ON k.source_chat_session_id=i.session_id
 JOIN manager_task_card_editions e ON (k.id,k.card_edition)=(e.task_id,e.edition)
 WHERE i.id=$1 AND i.session_id=$2 AND k.id=$3 AND i.source_kind='user'
 AND (i.focus_task_id IS NULL OR i.focus_task_id=k.id OR i.focus_task_id=k.related_task_id)
 AND e.state IN ('working','awaiting_files') AND NOT EXISTS(SELECT FROM manager_sessions ex WHERE ex.task_id=k.id)
 AND NOT EXISTS(SELECT FROM manager_task_card_inputs b WHERE b.input_id=i.id AND b.task_id=k.id)
 FOR UPDATE OF k ON CONFLICT DO NOTHING`, src.input, src.session, id)
	return err
}

// An Input may own several independent goals. Resolve against its durable bindings
// while the caller holds the executing Session lock. Never infer from recency.
func boundCard(ctx context.Context, tx *sql.Tx, src workSource, selected string) (cardBinding, error) {
	var b cardBinding
	if selected != "" && !service.ValidID(selected) {
		return b, service.Fail("invalid_card", 400, "任务标识无效")
	}
	if err := bindCurrentChatCard(ctx, tx, src, selected); err != nil {
		return b, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT k.id,b.edition,k.card_edition=b.edition AND e.state IN ('working','awaiting_files')
 AND COALESCE(ex.id,k.source_chat_session_id)=$2 FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(b.task_id,b.edition)
 LEFT JOIN manager_sessions ex ON ex.task_id=k.id
 WHERE b.input_id=$1 AND ($3='' OR k.id::text=$3) ORDER BY k.id LIMIT 2 FOR UPDATE OF k`, src.input, src.session, selected)
	if err != nil {
		return b, err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors checked below.
	writable := true
	for rows.Next() {
		if b.ID != "" {
			return b, service.Fail("card_required", 409, "本轮包含多个任务，请指定 task_id")
		}
		if err = rows.Scan(&b.ID, &b.Edition, &writable); err != nil {
			return b, err
		}
	}
	if err = rows.Err(); err != nil {
		return b, err
	}
	if !writable || selected != "" && b.ID == "" {
		return b, cardConflict()
	}
	return b, nil
}

func (t *sessionTx) bindCardInput(v service.Input) error {
	if f := t.target.Focus; f != nil {
		var valid bool
		if err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT FROM manager_tasks k JOIN manager_sessions s ON s.id=k.source_chat_session_id JOIN manager_conversations c ON c.id=s.conversation_id WHERE k.id=NULLIF($1,'')::uuid AND s.id=$2 AND manager_web_chat_allowed(c,$3) AND k.card_title IS NOT NULL AND (NULLIF($4,'') IS NULL OR EXISTS(SELECT FROM manager_task_card_artifacts ca WHERE ca.task_id=k.id AND ca.artifact_id=NULLIF($4,'')::uuid)))
 OR ($1='' AND EXISTS(SELECT FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id JOIN manager_turns ft ON ft.session_id=s.id JOIN manager_task_artifacts f ON f.turn_id=ft.id WHERE s.id=$2 AND s.mode='chat' AND manager_web_chat_allowed(c,$3) AND f.id=NULLIF($4,'')::uuid AND NOT EXISTS(SELECT FROM manager_task_card_artifacts ca WHERE ca.artifact_id=f.id)))`, f.TaskID, v.SessionID, v.SubmittedBy, f.ArtifactID).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return service.Fail("resource_not_found", 404, "引用的任务或文件不可见")
		}
		_, err := t.tx.ExecContext(t.ctx, "UPDATE manager_inputs SET focus_task_id=NULLIF($2,'')::uuid,focus_artifact_id=NULLIF($3,'')::uuid WHERE id=$1", v.ID, f.TaskID, f.ArtifactID)
		return err
	}
	if t.state.Session.TaskID == nil {
		return nil
	}
	var ed int
	id := *t.state.Session.TaskID
	err := t.tx.QueryRowContext(t.ctx, "SELECT card_edition FROM manager_tasks WHERE id=$1 AND card_title IS NOT NULL FOR UPDATE", id).Scan(&ed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if v.SourceKind == "user" && v.ConfirmationRequestID == nil && t.target.AdoptTaskID == "" {
		ed, err = startCardEdition(t.ctx, t.tx, id, ed, service.WorkArguments{Goal: v.Text}, false)
		if err != nil {
			return err
		}
	}
	_, err = t.tx.ExecContext(t.ctx, "INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3)", v.ID, id, ed)
	if err != nil {
		return err
	}
	return cardVersion(t.ctx, t.tx, cardBinding{ID: id})
}

func cardVersion(ctx context.Context, tx *sql.Tx, b cardBinding) error {
	_, err := advanceCardVersion(ctx, tx, b.ID)
	return err
}

func advanceCardVersion(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var version, workspace, chat string
	err := tx.QueryRowContext(ctx, `UPDATE manager_tasks SET card_version=card_version+1 WHERE id=$1 RETURNING card_version::text,workspace_id,source_chat_session_id`, id).Scan(&version, &workspace, &chat)
	if err != nil {
		return "", err
	}
	// The chat may already be taking ownership while a worker holds the task.
	// A contended chat recovers from its next snapshot without blocking either writer.
	var locked string
	err = tx.QueryRowContext(ctx, "SELECT id FROM manager_sessions WHERE id=$1 AND lifecycle='active' FOR UPDATE SKIP LOCKED", chat).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return version, nil
	}
	if err != nil {
		return "", err
	}
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: workspace, Session: chat}}
	return version, st.Event("task.card_updated", nil, nil, map[string]any{"task_id": id, "card_version": version})
}

func (s *Store) cardOperation(ctx context.Context, tx *sql.Tx, src workSource, op string, arg service.WorkArguments) (any, error) {
	if op == "read_task_artifact" {
		return s.materializeCardFile(ctx, tx, src, arg)
	}
	if op == "finish_task" {
		if !service.ValidID(arg.TaskID) || strings.TrimSpace(arg.Result) == "" || len([]rune(arg.Result)) > 4000 {
			return nil, service.Fail("invalid_card", 400, "请指定任务和交付结果")
		}
		if err := bindCurrentChatCard(ctx, tx, src, arg.TaskID); err != nil {
			return nil, err
		}
		return finishCard(ctx, tx, src, arg)
	}
	var conversation string
	err := tx.QueryRowContext(ctx, `SELECT c.id FROM manager_conversations c JOIN manager_sessions s ON s.conversation_id=c.id
 JOIN manager_inputs i ON i.session_id=s.id WHERE s.id=$1 AND s.mode='chat' AND manager_web_chat_allowed(c,i.submitted_by) AND i.id=$2 AND i.source_kind='user'`, src.session, src.input).Scan(&conversation)
	if err != nil {
		return nil, visibleError(err)
	}
	if op == "list_task_cards" {
		if arg.TaskID != "" {
			if !service.ValidID(arg.TaskID) {
				return nil, service.Fail("invalid_card", 400, "任务标识无效")
			}
			var own bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM manager_tasks WHERE id=$1 AND source_chat_session_id=$2 AND card_title IS NOT NULL)", arg.TaskID, src.session).Scan(&own); err != nil {
				return nil, err
			}
			if !own {
				return nil, cardConflict()
			}
			return readCardReceipt(ctx, tx, arg.TaskID)
		}
		return listChatCards(ctx, tx, src, arg)
	}
	if err = arg.ValidateCard(); err != nil {
		return nil, err
	}
	return beginCard(ctx, tx, src, conversation, arg, op)
}

func (s *Store) materializeCardFile(ctx context.Context, tx *sql.Tx, src workSource, a service.WorkArguments) (any, error) {
	if a.TaskID != "" && !service.ValidID(a.TaskID) || !service.ValidID(a.FileID) {
		return nil, service.Fail("invalid_card", 400, "需要任务和产物编号")
	}
	var f service.Artifact
	var conv string
	var err error
	if a.TaskID == "" {
		err = tx.QueryRowContext(ctx, `SELECT f.id,f.name,f.version,f.size_bytes,f.media_type,s.conversation_id FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_turns ft ON ft.session_id=s.id JOIN manager_task_artifacts f ON f.turn_id=ft.id AND f.id=i.focus_artifact_id WHERE i.id=$1 AND f.id=$2 AND i.focus_task_id IS NULL AND s.mode='chat'`, src.input, a.FileID).Scan(&f.ID, &f.Name, &f.Version, &f.Size, &f.MediaType, &conv)
	} else {
		b, e := boundCard(ctx, tx, src, a.TaskID)
		if e != nil {
			return nil, e
		}
		err = tx.QueryRowContext(ctx, `SELECT f.id,f.name,f.version,f.size_bytes,f.media_type,k.conversation_id FROM manager_tasks k JOIN manager_task_card_artifacts ca ON ca.task_id=k.id JOIN manager_task_artifacts f ON f.id=ca.artifact_id WHERE k.id=$1 AND f.id=$2`, b.ID, a.FileID).Scan(&f.ID, &f.Name, &f.Version, &f.Size, &f.MediaType, &conv)
	}
	if err != nil {
		return nil, visibleError(err)
	}
	if s.WorkAssets == nil {
		return nil, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
	}
	data, err := s.WorkAssets.GetWorkFile(ctx, src.workspace, f.Version, f.Size)
	if err != nil {
		return nil, err
	}
	path, err := service.MaterializeTaskArtifact(s.RuntimeRoot, src.workspace, src.agent, conv, f.ID, f.Name, data)
	return map[string]string{"artifact_id": f.ID, "version": f.Version, "path": path}, err
}

func beginCard(ctx context.Context, tx *sql.Tx, src workSource, conversation string, arg service.WorkArguments, op string) (any, error) {
	var focused, actor string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(focus_task_id::text,''),submitted_by FROM manager_inputs WHERE id=$1`, src.input).Scan(&focused, &actor); err != nil {
		return nil, err
	}
	if focused != "" && arg.TaskID != focused && arg.RelatedTaskID != focused {
		return nil, service.Fail("focus_mismatch", 409, "请对用户选中的任务续办")
	}
	id := arg.TaskID
	fresh := false
	if id == "" {
		if arg.RelatedTaskID != "" {
			var allowed bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM manager_tasks WHERE id=$1 AND source_chat_session_id=$2)", arg.RelatedTaskID, src.session).Scan(&allowed); err != nil {
				return nil, err
			}
			if !allowed {
				return nil, service.Fail("resource_not_found", 404, "关联任务不可见")
			}
		}
		body, err := json.Marshal(arg)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(body)
		digest := hex.EncodeToString(hash[:])
		err = tx.QueryRowContext(ctx, `INSERT INTO manager_tasks(id,workspace_id,agent_id,conversation_id,source_chat_session_id,source_chat_input_id,card_title,card_goal,card_key,card_request_digest,related_task_id)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid) ON CONFLICT (source_chat_input_id,card_key) WHERE card_key IS NOT NULL DO NOTHING RETURNING id`,
			src.workspace, src.agent, conversation, src.session, src.input, arg.Title, arg.Goal, arg.RequestKey, digest, arg.RelatedTaskID).Scan(&id)
		fresh = err == nil
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, `SELECT id FROM manager_tasks WHERE source_chat_input_id=$1 AND card_key=$2 AND card_request_digest=$3`, src.input, arg.RequestKey, digest).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, service.Fail("idempotency_conflict", 409, "创建键已用于其他任务")
			}
		}
		if err != nil {
			return nil, err
		}
		if !fresh {
			return readCardReceipt(ctx, tx, id)
		}
	}
	var edition int
	if err := tx.QueryRowContext(ctx, `SELECT card_edition FROM manager_tasks k WHERE id=$1 AND source_chat_session_id=$2 AND card_title IS NOT NULL AND NOT EXISTS(SELECT FROM manager_sessions ex WHERE ex.task_id=k.id) FOR UPDATE`, id, src.session).Scan(&edition); err != nil {
		return nil, visibleError(err)
	}
	var boundEdition int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT edition FROM manager_task_card_inputs WHERE input_id=$1 AND task_id=$2),0)`, src.input, id).Scan(&boundEdition); err != nil {
		return nil, err
	}
	if boundEdition != 0 && boundEdition != edition {
		return nil, cardConflict()
	}
	replay := boundEdition != 0
	if op == "revise_task" {
		var err error
		replay, err = revisionReplay(ctx, tx, src, actor, arg)
		if err != nil {
			return nil, err
		}
	}
	if !replay {
		var err error
		previous := edition
		edition, err = startCardEdition(ctx, tx, id, edition, arg, fresh)
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3) ON CONFLICT (input_id,task_id) DO UPDATE SET edition=EXCLUDED.edition`, src.input, id, edition); err != nil {
			return nil, err
		}
		if fresh {
			writer := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Session: src.session}}
			if err = writer.Event("task.card_created", &src.input, &src.turn, map[string]any{"task_id": id, "title": arg.Title}); err != nil {
				return nil, err
			}
		}
		binding := cardBinding{id, edition}
		if op == "create_task" || op == "revise_task" && previous != edition {
			plan := progressRecord{ReportedProgress: service.ReportedProgress{TurnID: src.turn, PlanVersion: "1", Summary: "已建立执行计划", Steps: arg.InitialSteps()}}
			err = saveCardProgress(ctx, tx, binding, &plan)
		} else {
			err = cardVersion(ctx, tx, binding)
		}
		if err != nil {
			return nil, err
		}
	}
	return readCardReceipt(ctx, tx, id)
}

// Publishing or reporting progress may have bound this input before the first
// revision. Only the revision receipt proves the requested change was applied.
func revisionReplay(ctx context.Context, tx *sql.Tx, src workSource, actor string, arg service.WorkArguments) (bool, error) {
	body, err := json.Marshal(arg)
	if err != nil {
		return false, err
	}
	digest := sha256.Sum256(body)
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Actor: actor}}
	request := service.Dedup{Kind: "revise_task", Target: arg.TaskID, Key: src.input, Fingerprint: hex.EncodeToString(digest[:]), SessionID: src.session, InputID: src.input}
	found, err := st.FindDedup(request)
	if err != nil {
		return false, err
	}
	if found == nil {
		return false, st.RecordDedup(request)
	}
	if found.Fingerprint != request.Fingerprint {
		return false, service.Fail("idempotency_conflict", 409, "本条输入已提交不同的修订要求")
	}
	return true, nil
}

func startCardEdition(ctx context.Context, tx *sql.Tx, id string, edition int, arg service.WorkArguments, fresh bool) (int, error) {
	files := arg.RequiredFiles
	if !fresh {
		var state string
		var previous []byte
		var review bool
		if err := tx.QueryRowContext(ctx, `SELECT state,to_json(required_files),needs_acceptance FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2`, id, edition).Scan(&state, &previous, &review); err != nil {
			return 0, err
		}
		if !arg.NewEdition && (state == "working" || state == "awaiting_files") {
			_, err := tx.ExecContext(ctx, `UPDATE manager_task_card_editions SET requirements=CASE WHEN $3='' OR requirements=$3 THEN requirements ELSE requirements||chr(10)||$3 END,
 required_files=ARRAY(SELECT file FROM (SELECT file,row_number() OVER (PARTITION BY file) FROM unnest(required_files) file
 UNION SELECT file,row_number() OVER (PARTITION BY file) FROM unnest($4::text[]) file) merged ORDER BY file),
 needs_acceptance=needs_acceptance OR $5 WHERE task_id=$1 AND edition=$2`, id, edition, arg.Goal, arg.RequiredFiles, arg.NeedsAcceptance)
			if err != nil {
				return 0, err
			}
			return edition, nil
		}
		if files == nil {
			if err := json.Unmarshal(previous, &files); err != nil {
				return 0, err
			}
		}
		arg.NeedsAcceptance = arg.NeedsAcceptance || review
		edition++
		if _, err := tx.ExecContext(ctx, `UPDATE manager_tasks SET card_edition=$2 WHERE id=$1`, id, edition); err != nil {
			return 0, err
		}
	}
	if files == nil {
		files = []string{}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_editions(task_id,edition,requirements,required_files,needs_acceptance) VALUES($1,$2,$3,$4,$5)`, id, edition, arg.Goal, files, arg.NeedsAcceptance)
	return edition, err
}

func readCardReceipt(ctx context.Context, tx *sql.Tx, id string) (any, error) {
	var data json.RawMessage
	err := tx.QueryRowContext(ctx, `SELECT jsonb_build_object('task_id',k.id,'title',k.card_title,'edition',e.edition,'state',e.state,'requirements',e.requirements,'required_files',e.required_files,'result',e.result,'sub_session_id',(SELECT ex.id FROM manager_sessions ex WHERE ex.task_id=k.id),'background',EXISTS(SELECT FROM manager_sessions ex WHERE ex.task_id=k.id),'progress',e.progress-'request_digest','files',COALESCE((SELECT jsonb_agg(jsonb_build_object('artifact_id',a.id,'edition',ca.edition,'name',a.name)) FROM manager_task_card_artifacts ca JOIN manager_task_artifacts a ON a.id=ca.artifact_id WHERE ca.task_id=k.id),'[]'))
 FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) WHERE k.id=$1`, id).Scan(&data)
	return data, err
}

// The input scope is authenticated by HarnessConfig before this lookup.
func (s *Store) cardContext(ctx context.Context, c *service.HarnessConfig) error {
	return s.DB.QueryRowContext(ctx, `SELECT COALESCE((SELECT jsonb_build_object('task_id',k.id,'sub_session_id',ex.id,'background',ex.id IS NOT NULL,'edition',e.edition,'title',k.card_title,'requirements',e.requirements,'required_files',e.required_files,'state',e.state,'progress',e.progress-'request_digest','selected_artifact',f.name,'selected_artifact_id',f.id,'files',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',a.id,'name',a.name,'edition',ca.edition,'path',a.path)) FROM manager_task_card_artifacts ca JOIN manager_task_artifacts a ON a.id=ca.artifact_id WHERE ca.task_id=k.id),'[]'::jsonb),'video_requests',COALESCE((SELECT jsonb_agg(jsonb_build_object('generation_id',g.id,'state',g.status)) FROM platform_video_generations g WHERE (g.card_task_id,g.card_edition)=(e.task_id,e.edition)),'[]'::jsonb))::text
 FROM manager_inputs i JOIN manager_sessions owner ON owner.id=i.session_id JOIN manager_tasks k ON k.id=COALESCE(i.focus_task_id,owner.task_id)
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) LEFT JOIN manager_inputs original ON original.id=i.delegated_from_input_id AND original.focus_task_id=k.id LEFT JOIN manager_task_artifacts f ON f.id=COALESCE(i.focus_artifact_id,original.focus_artifact_id) LEFT JOIN manager_sessions ex ON ex.task_id=k.id WHERE i.id=$1),(SELECT jsonb_build_object('selected_artifact_id',f.id,'selected_artifact',f.name)::text FROM manager_inputs i JOIN manager_task_artifacts f ON f.id=i.focus_artifact_id WHERE i.id=$1 AND i.focus_task_id IS NULL),'')`, c.InputID).Scan(&c.CardContext)
}

func listChatCards(ctx context.Context, tx *sql.Tx, src workSource, arg service.WorkArguments) (any, error) {
	rows, err := tx.QueryContext(ctx, `SELECT k.id,k.card_title,e.edition,e.state,e.result,ex.id IS NOT NULL
 FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) LEFT JOIN manager_sessions ex ON ex.task_id=k.id
 WHERE k.source_chat_session_id=$1 AND ($2='' OR k.id::text=$2) AND position(lower($3) in lower(k.card_title))>0 ORDER BY k.created_at DESC,k.id DESC LIMIT 20`, src.session, arg.TaskID, arg.Query)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors checked below.
	items := []map[string]any{}
	for rows.Next() {
		var id, title, state, result string
		var edition int
		var background bool
		if err = rows.Scan(&id, &title, &edition, &state, &result, &background); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"task_id": id, "title": title, "edition": edition, "state": state, "result": result, "background": background})
	}
	return map[string]any{"items": items}, rows.Err()
}

// Reserve named deliveries first. Another version of the same published path
// cannot fulfill a second deliverable.
const filesReady = `(WITH required AS (
 SELECT selector,count(*) AS needed FROM unnest(e.required_files) selector GROUP BY selector
), files AS (
 SELECT DISTINCT ON (f.path) f.path,f.name,f.media_type FROM manager_task_card_artifacts ca
 JOIN manager_task_artifacts f ON f.id=ca.artifact_id WHERE (ca.task_id,ca.edition)=(e.task_id,e.edition) ORDER BY f.path,f.id
), ranked AS (
 SELECT files.*,row_number() OVER (PARTITION BY name ORDER BY path) AS position,COALESCE(r.needed,0) AS reserved
 FROM files LEFT JOIN required r ON r.selector=files.name
) SELECT NOT EXISTS(SELECT FROM required r WHERE needed > (SELECT count(*) FROM ranked f
 WHERE f.name=r.selector OR (f.media_type=r.selector AND f.position>f.reserved))))`

func finishCard(ctx context.Context, tx *sql.Tx, src workSource, arg service.WorkArguments) (any, error) {
	// A lost reply can be retried by the same authorized input after delivery.
	var state, previous string
	err := tx.QueryRowContext(ctx, `SELECT e.state,e.result FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) LEFT JOIN manager_sessions ex ON ex.task_id=k.id
 WHERE b.input_id=$1 AND b.task_id=$2 AND b.edition=e.edition AND COALESCE(ex.id,k.source_chat_session_id)=$3 FOR UPDATE OF k`, src.input, arg.TaskID, src.session).Scan(&state, &previous)
	if err != nil {
		return nil, visibleError(err)
	}
	if state != "working" && state != "awaiting_files" {
		if state != "stopped" && previous == arg.Result {
			return readCardReceipt(ctx, tx, arg.TaskID)
		}
		return nil, cardConflict()
	}
	var next string
	err = tx.QueryRowContext(ctx, `UPDATE manager_task_card_editions e SET result=$3,state=CASE WHEN `+filesReady+` THEN CASE WHEN needs_acceptance THEN 'review' ELSE 'delivered' END ELSE 'awaiting_files' END
 FROM manager_task_card_inputs b WHERE b.input_id=$1 AND b.task_id=$2 AND (e.task_id,e.edition)=(b.task_id,b.edition)
 AND (`+filesReady+` OR EXISTS(SELECT FROM platform_video_generations g WHERE (g.card_task_id,g.card_edition)=(e.task_id,e.edition) AND g.status IN ('queued','in_progress','submitting','saving')))
 RETURNING e.state`, src.input, arg.TaskID, arg.Result).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.Fail("artifacts_missing", 409, "请先发布本版要求的文件")
	}
	if err != nil {
		return nil, err
	}
	if err = cardVersion(ctx, tx, cardBinding{ID: arg.TaskID}); err != nil {
		return nil, err
	}
	return readCardReceipt(ctx, tx, arg.TaskID)
}

func attachCardArtifact(ctx context.Context, tx *sql.Tx, b cardBinding, file string) error {
	if b.ID == "" {
		return nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_artifacts(task_id,edition,artifact_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, b.ID, b.Edition, file)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_task_card_editions e SET state=CASE WHEN needs_acceptance THEN 'review' ELSE 'delivered' END
 WHERE task_id=$1 AND edition=$2 AND state='awaiting_files' AND `+filesReady, b.ID, b.Edition); err != nil {
		return err
	}
	return cardVersion(ctx, tx, b)
}
