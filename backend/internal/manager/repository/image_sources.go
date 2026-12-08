package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func (s *Store) ArchiveImageAttachment(ctx context.Context, workspace string, data []byte) error {
	if s.WorkAssets == nil {
		return service.Fail("work_files_unavailable", 503, "文件版本存储不可用")
	}
	_, err := s.WorkAssets.PutWorkFile(ctx, workspace, data)
	return err
}

// ReadImageSource resolves a platform reference under the live worker's grants.
// Work files and published artifacts are read from their immutable archive.
func (s *Store) ReadImageSource(ctx context.Context, scope service.GenerationScope, kind, id string, content bool) ([]byte, error) {
	if kind == "attachment" {
		identity := scope.DelegationIdentity
		identity.InputID = scope.Input
		ref, c, err := s.ReadInputAttachment(ctx, identity, id)
		if err != nil {
			return nil, err
		}
		switch ref.Status {
		case "ready":
			if !content {
				return nil, nil
			}
			return service.ReadWorkFile(s.RuntimeRoot, c.WorkspaceID, c.AgentID, c.ID, "", "", ref.Path)
		case "downloading":
			return nil, service.Fail("attachment_pending", 409, "商品图尚在上传或下载中")
		default:
			return nil, service.Fail("attachment_unavailable", 422, "商品图不可用")
		}
	}
	if !service.ValidID(id) {
		return nil, service.Fail("invalid_image_source", 400, "图片引用 ID 无效")
	}
	if s.WorkAssets == nil {
		return nil, service.Fail("work_files_unavailable", 503, "文件版本存储不可用")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit or the operational error owns the result.
	src, err := lockWorkSource(ctx, tx, service.WorkScope{Identity: scope.DelegationIdentity, InputID: scope.Input})
	if err != nil {
		return nil, err
	}
	if err = ensureTurnToolCallsOpen(ctx, tx, src.turn); err != nil {
		return nil, err
	}
	var digest string
	var size int64
	switch kind {
	case "work_file":
		project, e := loadWorkProjectScope(ctx, tx, src.session)
		if e != nil {
			return nil, e
		}
		if project.task != "" {
			ref, err := cardHandoffArtifact(ctx, tx, src, project.task, id)
			if err == nil {
				digest, size = ref.Version, ref.Size
				break
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		if src.role == "chat" {
			return nil, service.Fail("image_source_forbidden", 403, "当前会话没有事项交接文件")
		}
		item, e := currentWorkItem(ctx, tx, src)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
		files, e := assignedFiles(ctx, tx, src, item)
		if e != nil {
			return nil, e
		}
		for _, f := range files {
			if f.ID == id {
				digest, size = f.Digest, f.Size
				break
			}
		}
	case "artifact":
		err = tx.QueryRowContext(ctx, `SELECT f.version,f.size_bytes FROM manager_task_artifacts f
   JOIN manager_turns t ON t.id=f.turn_id JOIN manager_inputs i ON i.id=t.input_id
   JOIN manager_inputs current ON current.id=$3
   WHERE f.id=$1 AND t.session_id=$2 AND manager_input_actor_allowed(i.id)
   AND (t.id=$4 OR (t.status='completed' AND NOT t.has_unknown_tool_results))
   AND i.submitted_by IS NOT DISTINCT FROM current.submitted_by
   AND i.channel_principal_id IS NOT DISTINCT FROM current.channel_principal_id
   AND i.channel_generation IS NOT DISTINCT FROM current.channel_generation`, id, src.session, src.input, src.turn).Scan(&digest, &size)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	default:
		return nil, service.Fail("invalid_image_source", 400, "图片引用类型无效")
	}
	if digest == "" {
		return nil, service.Fail("image_source_forbidden", 403, "当前会话未获准读取此图片版本")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if !content {
		return nil, nil
	}
	return s.WorkAssets.GetWorkFile(ctx, src.workspace, digest, size)
}
