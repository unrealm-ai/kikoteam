package service

import (
	"context"
	"mime"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The edition identifies a delivery. Version orders changes to the same card.
type TaskCard struct {
	RelatedTaskID       string                   `json:"related_task_id,omitempty"`
	Title               string                   `json:"title"`
	Progress            *ReportedProgress        `json:"progress,omitempty"`
	Goal                string                   `json:"goal"`
	Edition             int                      `json:"edition"`
	Version             int64                    `json:"version,string"`
	State               string                   `json:"state"`
	Requirements        string                   `json:"requirements"`
	Result              string                   `json:"result"`
	RequiredFiles       []string                 `json:"required_files"`
	NeedsAcceptance     bool                     `json:"needs_acceptance"`
	WaitingConfirmation bool                     `json:"waiting_confirmation,omitempty"`
	Handoffs            []CardHandoff            `json:"handoffs,omitempty"`
	Files               []CardArtifact           `json:"files"`
	SupportingFacts     []CardSupportingFact     `json:"supporting_facts,omitempty"`
	SupportingMaterials []CardSupportingMaterial `json:"supporting_materials,omitempty"`
}

type CardSupportingFact struct {
	Summary    string `json:"summary"`
	OccurredAt string `json:"occurred_at"`
}

type CardSupportingMaterial struct {
	File FileRef `json:"file"`
	Name string  `json:"name"`
	Size int64   `json:"size_bytes"`
}

type CardHandoff struct {
	ID    string `json:"id"`
	From  string `json:"from"`
	To    string `json:"to"`
	Facts string `json:"facts"`
	State string `json:"state"`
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

type Deliverable struct {
	Filename  string `json:"filename,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Criteria  string `json:"criteria,omitempty"`
}

func (a *WorkArguments) PrepareDeliverables() error {
	if len(a.Steps) > 12 {
		return Fail("invalid_progress", 400, "计划最多包含 12 个步骤")
	}
	for _, label := range a.Steps {
		if !workText(label, 80) {
			return Fail("invalid_progress", 400, "步骤名称须在 1 至 80 字之间")
		}
	}
	if len(a.Deliverables) > 32 {
		return Fail("invalid_card", 400, "任务的交付要求无效")
	}
	for _, d := range a.Deliverables {
		var selector string
		switch {
		case d.MediaType != "" && d.Filename == "":
			parsed, _, err := mime.ParseMediaType(d.MediaType)
			if err != nil || parsed != d.MediaType || !strings.Contains(parsed, "/") || strings.Contains(parsed, "*") {
				return Fail("invalid_deliverable", 400, "media_type 请填精确 MIME 类型，如 video/mp4")
			}
			selector = parsed
		case d.Filename != "" && d.MediaType == "" && path.Base(d.Filename) == d.Filename && len(path.Ext(d.Filename)) > 1 && !strings.Contains(d.Filename, `\`):
			selector = d.Filename
		default:
			return Fail("invalid_deliverable", 400, "请选择 media_type 或带扩展名的 filename")
		}
		a.RequiredFiles = append(a.RequiredFiles, selector)
		if d.Criteria != "" {
			a.Goal += "\n" + selector + " 核验要求：" + d.Criteria
		}
	}
	return nil
}

func (a WorkArguments) InitialSteps() []ProgressStep {
	labels := a.Steps
	steps := make([]ProgressStep, len(labels))
	for i, label := range labels {
		steps[i] = ProgressStep{ID: "step-" + strconv.Itoa(i+1), Label: strings.TrimSpace(label), Status: "pending"}
	}
	return steps
}
