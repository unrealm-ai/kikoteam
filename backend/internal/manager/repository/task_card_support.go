package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// Card-scoped operations still lock and validate the specific card. The old
// no-card protocol has no narrower authority and retains its turn-wide fence.
func ensureExplicitCardTool(ctx context.Context, tx *sql.Tx, turn string) error {
	var legacy bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_human_requests WHERE turn_id=$1 AND card_task_id IS NULL)
 OR EXISTS(SELECT FROM manager_work_boundaries WHERE turn_id=$1)`, turn).Scan(&legacy)
	if err != nil {
		return err
	}
	if legacy {
		return ensureTurnToolCallsOpen(ctx, tx, turn)
	}
	return nil
}

func cardSupportField(ctx context.Context, tx *sql.Tx, card cardBinding, field string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE manager_task_card_editions SET progress=jsonb_set(COALESCE(progress,'{}'),ARRAY[$3::text],
 COALESCE(progress->$3,'[]')||jsonb_build_array($4::jsonb))
 WHERE task_id=$1 AND edition=$2 AND jsonb_array_length(COALESCE(progress->$3,'[]'))<50`, card.ID, card.Edition, field, body)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return service.Fail("card_support_limit", 409, "本版任务卡的补充记录已达上限")
	}
	return cardVersion(ctx, tx, card)
}

// Supporting files are not artifacts. In particular they must not satisfy a
// delivery requirement, enter reply candidates, or modify a sent confirmation.
type cardMaterial struct {
	File    service.FileRef `json:"file"`
	Name    string          `json:"name"`
	Size    int64           `json:"size_bytes"`
	Digest  string          `json:"digest,omitempty"`
	Session string          `json:"session_id,omitempty"`
}

func (s *Store) recordCardMaterial(ctx context.Context, tx *sql.Tx, src workSource, card cardBinding, path string) (cardMaterial, error) {
	var out cardMaterial
	if err := ensureCardNoPendingHandoff(ctx, tx, card.ID); err != nil {
		return out, err
	}
	if err := validateCardHandoffPaths([]string{path}); err != nil {
		return out, err
	}
	project, err := loadWorkProjectScope(ctx, tx, src.session)
	if err != nil {
		return out, err
	}
	files, err := s.snapshotCardHandoffFiles(ctx, cardHandoffFileSource{source: src, project: project}, []string{path})
	if err != nil {
		return out, err
	}
	f := files[0]
	out = cardMaterial{File: service.FileRef{Kind: service.FileCardMaterial, ID: f.ID}, Name: f.Name, Size: f.Size, Digest: f.digest, Session: src.session}
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT entry#>>'{file,id}' FROM manager_task_card_editions e
 CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.progress->'supporting_files','[]')) entry
 WHERE e.task_id=$1 AND e.edition=$2 AND entry->>'session_id'=$3 AND entry->>'name'=$4 AND entry->>'digest'=$5 LIMIT 1`,
		card.ID, card.Edition, src.session, f.Name, f.digest).Scan(&previous)
	if err == nil {
		out.File.ID, out.Digest, out.Session = previous, "", ""
		return out, nil
	}
	if err != sql.ErrNoRows {
		return cardMaterial{}, err
	}
	if err := cardSupportField(ctx, tx, card, "supporting_files", out); err != nil {
		return cardMaterial{}, err
	}
	out.Digest, out.Session = "", ""
	return out, nil
}

func readCardMaterial(ctx context.Context, tx *sql.Tx, card cardBinding, src workSource, id string) (service.Artifact, error) {
	var f service.Artifact
	err := tx.QueryRowContext(ctx, `SELECT $3,item->>'name',item->>'digest',(item->>'size_bytes')::bigint
 FROM manager_task_card_editions e CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.progress->'supporting_files','[]')) item
 WHERE e.task_id=$1 AND e.edition=$2 AND item#>>'{file,id}'=$3
 AND (item->>'session_id'=$4::text OR NOT EXISTS(SELECT FROM manager_sessions WHERE id=($4::text)::uuid AND card_handoff_execution))`,
		card.ID, card.Edition, id, src.session).Scan(&f.ID, &f.Name, &f.Version, &f.Size)
	return f, err
}
