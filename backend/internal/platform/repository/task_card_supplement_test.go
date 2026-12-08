package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestUnifiedCardSupplementKeepsRequirements(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		background  bool
		changes     string
		files       []manager.Deliverable
		wantEdition int
		wantFiles   string
	}{
		{"inline_after_submit", "review", false, "从 10 秒改成 15 秒", nil, 2, `["video/mp4"]`},
		{"background_after_submit", "delivered", true, "从 10 秒改成 15 秒", []manager.Deliverable{{Filename: "final.mp4"}}, 2, `["final.mp4"]`},
		{"inline_clear_files", "working", false, "", []manager.Deliverable{}, 1, `[]`},
		{"background_metadata_only", "working", true, "", []manager.Deliverable{{Filename: "final.mp4"}}, 1, `["final.mp4"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, m, _, w, owner, agent, _ := managerFixture(t)
			ctx := t.Context()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			conv, err := m.ResolveWebConversation(ctx, w, owner, agent)
			check(err)
			chat, _, err := m.CreateSession(ctx, w, owner, "supplement-origin", manager.CreateSession{ConversationID: conv.ID, Mode: "chat", Input: &struct {
				Text string `json:"text"`
			}{Text: "制作十秒短片，再按补充继续"}})
			check(err)
			store := m.Store.(*managerrepo.Store)
			identity, _ := startHistoryTestTask(t, store, w, chat.ID, *chat.InitialInputID)
			scope := manager.WorkScope{Identity: identity.DelegationIdentity, InputID: *chat.InitialInputID}
			const brief = "做 10 秒短片，使用 MP4，不加字幕"
			made, err := store.WorkTool(ctx, scope, "create_task", manager.WorkArguments{RequestKey: "story", Title: "短片", Goal: brief, Deliverables: []manager.Deliverable{{MediaType: "video/mp4"}}, Steps: []string{"核对原素材"}})
			check(err)
			var id struct {
				Task string `json:"task_id"`
			}
			check(json.Unmarshal(made.(json.RawMessage), &id))
			var worker string
			if tc.background {
				ds, err := store.DelegationSource(ctx, identity.DelegationIdentity)
				check(err)
				d := manager.Delegation{Manager: m, Store: store}
				value, err := d.CallModel(ctx, ds, "start_sub_session", manager.DelegationArgs{TaskID: id.Task, Instruction: "复用原卡"})
				check(err)
				worker = value.(map[string]any)["sub_session_id"].(string)
			}
			reviewExec(t, db, `UPDATE manager_task_card_editions SET state=$2 WHERE task_id=$1 AND edition=1`, id.Task, tc.state)
			arg := manager.WorkArguments{TaskID: id.Task, Changes: tc.changes, Deliverables: tc.files, NeedsAcceptance: true}
			out, err := store.WorkTool(ctx, scope, "supplement_card", arg)
			check(err)
			receipt := out.(map[string]any)
			if receipt["task_id"] != id.Task || receipt["edition"] != tc.wantEdition {
				t.Fatalf("expected same card and correct edition: %v", receipt)
			}
			_, err = store.WorkTool(ctx, scope, "supplement_card", arg)
			check(err)
			var requirements, files string
			var acceptance bool
			check(db.QueryRow(`SELECT e.requirements,to_json(e.required_files)::text,e.needs_acceptance FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) WHERE k.id=$1`, id.Task).Scan(&requirements, &files, &acceptance))
			if !strings.Contains(requirements, brief) || tc.changes != "" && strings.Count(requirements, tc.changes) != 1 || !acceptance || files != tc.wantFiles {
				t.Fatalf("wrong requirements/files/acceptance: %q %q %v", requirements, files, acceptance)
			}
			if tc.wantEdition > 1 {
				var old string
				check(db.QueryRow(`SELECT requirements FROM manager_task_card_editions WHERE task_id=$1 AND edition=1`, id.Task).Scan(&old))
				if old != brief {
					t.Fatalf("rewrote previous edition: %q", old)
				}
			}
			if tc.background {
				var session, text string
				var edition int
				check(db.QueryRow(`SELECT i.session_id,i.text,b.edition FROM manager_inputs i JOIN manager_task_card_inputs b ON b.input_id=i.id WHERE i.id=$1 AND b.task_id=$2`, receipt["input_id"], id.Task).Scan(&session, &text, &edition))
				if session != worker || edition != tc.wantEdition || tc.changes == "" && !strings.Contains(text, "更新了本任务的交付要求") {
					t.Fatalf("wrong supplement input routing: %s %d %q", session, edition, text)
				}
			}
			if tc.changes == "" && tc.files != nil && len(tc.files) == 0 {
				// A retry changing explicit clearing to omission is not the same write.
				arg.Deliverables = nil
				_, err := store.WorkTool(ctx, scope, "supplement_card", arg)
				var conflict *manager.Error
				if !errors.As(err, &conflict) || conflict.Code != "idempotency_conflict" {
					t.Fatalf("empty-vs-omitted checklist was not fenced: %v", err)
				}
			}
		})
	}
}
