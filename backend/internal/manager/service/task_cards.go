package service

import (
	"context"
	"strings"
	"unicode/utf8"
)

// The edition identifies a delivery. Version orders changes to the same card.
type TaskCard struct {
	RelatedTaskID   string            `json:"related_task_id,omitempty"`
	Title           string            `json:"title"`
	Progress        *ReportedProgress `json:"progress,omitempty"`
	Goal            string            `json:"goal"`
	Edition         int               `json:"edition"`
	Version         int64             `json:"version,string"`
	State           string            `json:"state"`
	Requirements    string            `json:"requirements"`
	Result          string            `json:"result"`
	RequiredFiles   []string          `json:"required_files"`
	NeedsAcceptance bool              `json:"needs_acceptance"`
	Files           []CardArtifact    `json:"files"`
}

type CardArtifact struct {
	Artifact
	SessionID string `json:"session_id"`
	Edition   int    `json:"edition"`
}

type CardStore interface {
	SessionArtifact(context.Context, string, string, string, string) (Artifact, []byte, error)
	DecideCard(context.Context, string, string, string, int, string) error
}

type CardFocus struct {
	TaskID     string `json:"task_id"`
	ArtifactID string `json:"artifact_id,omitempty"`
}

func (a WorkArguments) ValidateCard() error {
	if a.RelatedTaskID != "" && (!ValidID(a.RelatedTaskID) || a.TaskID != "") || a.TaskID != "" && !ValidID(a.TaskID) || a.TaskID == "" && (!workText(a.RequestKey, 128) || !workText(a.Title, 200)) ||
		!workText(a.Goal, 4000) || len(a.RequiredFiles) > 32 {
		return Fail("invalid_card", 400, "任务目标或交付要求无效")
	}
	for _, file := range a.RequiredFiles {
		if strings.TrimSpace(file) == "" || utf8.RuneCountInString(file) > 240 || strings.ContainsRune(file, 0) {
			return Fail("invalid_card", 400, "交付文件名称或媒体类型无效")
		}
	}
	return nil
}
