package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"path"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const maxCardHandoffFiles = 8

type cardHandoffFileSource struct {
	source  workSource
	project workProjectScope
}

type cardHandoffFile struct {
	cardHandoffRef
	sourcePath, digest string
}

type cardHandoffRef struct {
	File service.FileRef `json:"file"`
	ID   string          `json:"file_id"`
	Name string          `json:"name"`
	Size int64           `json:"size_bytes"`
}

func validateCardHandoffPaths(paths []string) error {
	if len(paths) > maxCardHandoffFiles {
		return service.Fail("invalid_argument", 400, "每次交接最多转交 8 个文件")
	}
	seen := make(map[string]bool, len(paths))
	for _, file := range paths {
		if len(file) == 0 || len(file) > 4096 || seen[file] {
			return service.Fail("invalid_argument", 400, "交接文件路径无效或重复")
		}
		seen[file] = true
	}
	return nil
}

func (s *Store) snapshotCardHandoffFiles(ctx context.Context, source cardHandoffFileSource, paths []string) ([]cardHandoffFile, error) {
	if s.WorkAssets == nil {
		return nil, service.Fail("work_files_unavailable", 503, "交接附件存储暂不可用")
	}
	src, project := source.source, source.project
	out := make([]cardHandoffFile, 0, len(paths))
	var size int64
	for _, file := range paths {
		// Uses the same descriptor-based file scope as task artifact publication.
		// Symlinks, hard links, absolute paths and paths outside this project are rejected.
		data, err := service.ReadWorkFile(s.RuntimeRoot, src.workspace, src.agent, project.conversation, project.space, project.task, file, project.session)
		if err != nil {
			return nil, err
		}
		length := int64(len(data))
		size += length
		if size > service.ProjectUploadLimit {
			return nil, service.Fail("file_too_large", 413, "一次交接的附件合计不能超过 32 MiB")
		}
		digest, err := s.WorkAssets.PutWorkFile(ctx, src.workspace, data)
		if err != nil {
			return nil, err
		}
		out = append(out, cardHandoffFile{cardHandoffRef: cardHandoffRef{
			ID: service.NewID(), Name: path.Base(file), Size: length,
		}, sourcePath: file, digest: digest})
	}
	return out, nil
}

func insertCardHandoffFiles(ctx context.Context, tx *sql.Tx, handoff string, files []cardHandoffFile) error {
	for i, f := range files {
		_, err := tx.ExecContext(ctx, `INSERT INTO manager_task_card_handoff_files(id,handoff_id,ordinal,source_path,name,digest,size_bytes)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, f.ID, handoff, i+1, f.sourcePath, f.Name, f.digest, f.Size)
		if err != nil {
			return err
		}
	}
	return nil
}

func cardHandoffFilePaths(ctx context.Context, tx *sql.Tx, handoff string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT source_path FROM manager_task_card_handoff_files WHERE handoff_id=$1 ORDER BY ordinal`, handoff)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		if err = rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func cardHandoffFileRefs(ctx context.Context, tx *sql.Tx, handoff string) ([]cardHandoffRef, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,size_bytes FROM manager_task_card_handoff_files WHERE handoff_id=$1 ORDER BY ordinal`, handoff)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []cardHandoffRef
	for rows.Next() {
		var ref cardHandoffRef
		if err = rows.Scan(&ref.ID, &ref.Name, &ref.Size); err != nil {
			return nil, err
		}
		ref.File = service.FileRef{Kind: service.FileHandoff, ID: ref.ID}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// A shared TaskSpace conveys no file permissions. Only the target execution of the
// exact committed handoff can materialize the selected snapshot in its own project.
func cardHandoffArtifact(ctx context.Context, tx *sql.Tx, src workSource, card, fileID string) (service.Artifact, error) {
	var f service.Artifact
	err := tx.QueryRowContext(ctx, `SELECT f.id,f.name,f.digest,f.size_bytes FROM manager_task_card_handoff_files f
 JOIN manager_task_card_handoffs h ON h.id=f.handoff_id
 WHERE f.id=$1 AND h.task_id=$2 AND h.destination_session_id=$3 AND h.target_agent_id=$4 AND h.state='committed'`,
		fileID, card, src.session, src.agent).Scan(&f.ID, &f.Name, &f.Version, &f.Size)
	return f, err
}

// Let the current handler recover the exact grant after context compaction.
func readCardExecutionReceipt(ctx context.Context, tx *sql.Tx, src workSource, id string) (any, error) {
	raw, err := readCardReceipt(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var handoff string
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT h.id::text FROM manager_task_card_handoffs h
 WHERE h.destination_session_id=$1 AND h.task_id=$2 AND h.target_agent_id=$3 AND h.state='committed'),'')`,
		src.session, id, src.agent).Scan(&handoff); err != nil {
		return nil, err
	}
	if handoff == "" {
		return raw, nil
	}
	files, err := cardHandoffFileRefs(ctx, tx, handoff)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	// The recipient sees only materials it uploaded or explicitly received as
	// handoff files. A card ID never unlocks the previous employee's files.
	var materials json.RawMessage
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(entry-'digest'-'session_id'),'[]')
 FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 CROSS JOIN LATERAL jsonb_array_elements(COALESCE(e.progress->'supporting_files','[]')) entry
 WHERE k.id=$1 AND entry->>'session_id'=$2::text`, id, src.session).Scan(&materials); err != nil {
		return nil, err
	}
	fields["supporting_materials"] = materials
	refJSON, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	fields["handoff_attachments"] = refJSON
	value, err := json.Marshal(fields)
	return json.RawMessage(value), err
}
