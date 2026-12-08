package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

type WebCardComment struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}
type WebCardComments struct {
	Items          []WebCardComment `json:"items"`
	CanComment     bool             `json:"can_comment"`
	CanStop        bool             `json:"can_stop"`
	RestartEdition int              `json:"restart_edition,omitempty"`
	StopPending    bool             `json:"stop_pending,omitempty"`
	AdminRead      bool             `json:"-"`
}
type WebCardCommentReceipt struct {
	ID                  string `json:"id"`
	WaitingConfirmation bool   `json:"waiting_confirmation"`
}

type webCardCommentStore interface {
	WebCardComments(context.Context, string, string, string) (WebCardComments, error)
	AddWebCardComment(context.Context, string, string, string, string, string, int) (WebCardCommentReceipt, error)
}

func (s *Service) WebCardComments(ctx context.Context, w, actor, id string) (WebCardComments, error) {
	if !ValidID(id) {
		return WebCardComments{}, Fail("resource_not_found", 404, "任务不存在")
	}
	repo, ok := s.Store.(webCardCommentStore)
	if !ok {
		return WebCardComments{}, Fail("card_comments_unavailable", 503, "暂时无法查看评论")
	}
	return repo.WebCardComments(ctx, w, actor, id)
}

func (s *Service) AddWebCardComment(ctx context.Context, w, actor, id, key, text string, restart ...int) (WebCardCommentReceipt, error) {
	if !ValidID(id) {
		return WebCardCommentReceipt{}, Fail("resource_not_found", 404, "任务不存在")
	}
	text = strings.TrimSpace(text)
	if !validKey(key) || text == "" || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > 16000 {
		return WebCardCommentReceipt{}, Fail("invalid_argument", 400, "请填写 1 至 16000 字的评论并提供请求标识")
	}
	repo, ok := s.Store.(webCardCommentStore)
	if !ok {
		return WebCardCommentReceipt{}, Fail("card_comments_unavailable", 503, "暂时无法发表评论")
	}
	var edition int
	if len(restart) > 0 {
		edition = restart[0]
	}
	if edition < 0 {
		return WebCardCommentReceipt{}, Fail("invalid_argument", 400, "无效的停止版本")
	}
	return repo.AddWebCardComment(ctx, w, actor, id, key, text, edition)
}
