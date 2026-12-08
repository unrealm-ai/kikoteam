package repository

import (
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestQuotedCardRepliesDoNotUseLegacyKeywordDecisions(t *testing.T) {
	legacy := service.HumanRequest{Version: 1, Question: service.HumanQuestion{AnswerType: "decision", Question: "是否批准？"}}
	if answer, ok := quotedHumanAnswer(legacy, "同意"); !ok || answer.Decision != "approve" {
		t.Fatal("legacy behavior changed")
	}
	card := legacy
	card.Question.TaskID = service.NewID()
	for _, text := range []string{"同意", "批准", "拒绝", "答复：同意"} {
		if answer, ok := quotedHumanAnswer(card, text); ok || answer.Decision != "" {
			t.Fatalf("card reply was decided by a keyword: %q", text)
		}
	}
}
