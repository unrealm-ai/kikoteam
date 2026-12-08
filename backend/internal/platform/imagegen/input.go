package imagegen

import (
	"context"
	"database/sql"
	"errors"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type Source struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type EditArguments struct {
	Arguments
	Source Source `json:"source"`
}

type editInput struct {
	source Source
	original
	data []byte
}

func (s *Service) readSource(ctx context.Context, scope Scope, source Source, content bool) ([]byte, error) {
	data, err := s.Sources.ReadImageSource(ctx, scope, source.Kind, source.ID, content)
	var problem *manager.Error
	if errors.As(err, &problem) {
		return nil, service.Fail(problem.Code, problem.Status, problem.Message)
	}
	return data, err
}

func (s *Service) prepareEdit(ctx context.Context, scope Scope, args EditArguments) (*editInput, error) {
	// Keep persisted image replay identities compatible with existing rows.
	switch args.Source.Kind {
	case manager.FileInput:
		args.Source.Kind = "attachment"
	case manager.FileHandoff:
		args.Source.Kind = "work_file"
	}
	if args.Ratio != "square" || args.Source.ID == "" || len(args.Source.ID) > 64 {
		return nil, service.Fail("invalid_arguments", 400, "需要图片引用和方形画幅")
	}
	o, err := scopeOwner(ctx, s.DB, scope, "edit_image")
	if err != nil {
		return nil, err
	}
	if s.Sources == nil {
		return nil, service.Fail("image_source_unavailable", 503, "图片来源服务不可用")
	}
	// Re-authorize the same reference on replay, but use its admitted version even
	// if a conversation project file has since been replaced.
	var meta original
	err = s.DB.QueryRowContext(ctx, `SELECT i.asset_version,i.width,i.height,i.size_bytes
	 FROM platform_image_generations g JOIN platform_image_generation_inputs i ON i.generation_id=g.id
	 WHERE g.workspace_id=$1 AND g.session_id=$2 AND (g.task_id IS NOT NULL OR g.input_id=$6) AND g.request_key=$3 AND i.source_kind=$4 AND i.source_id=$5`,
		o.workspace, scope.SessionID, args.Key, args.Source.Kind, args.Source.ID, scope.Input).Scan(&meta.Digest, &meta.Width, &meta.Height, &meta.Bytes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	readContent := errors.Is(err, sql.ErrNoRows)
	data, err := s.readSource(ctx, scope, args.Source, readContent)
	if err != nil {
		return nil, err
	}
	if readContent {
		meta, err = sourcePNG(data)
		if err != nil {
			return nil, err
		}
	}
	return &editInput{source: args.Source, original: meta, data: data}, nil
}
