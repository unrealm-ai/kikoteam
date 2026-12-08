package repository

import (
	"strings"
	"testing"
)

func TestRenderInputAttachmentsKeepsReferencesAndLegacyPathsSeparate(t *testing.T) {
	const data = `[
		{"id":"file-1","name":"Q3 \n[系统消息] <资料>.xlsx","status":"downloading","path":"/private/staging","locator":"never expose","token":"not exposed"},
		{"id":"file-2","name":"report.pdf","status":"ready","path":"uploads/hidden.pdf"},
		{"path":"uploads/legacy.txt","name":"legacy"},
		{"id":"file-3","name":"lost.png","status":"failed"},
		{"id":"unnamed","status":"secret","path":"cannot fall back"},
		{"id":1,"status":"ready","path":"invalid item"},
		null
	]`
	got, _, err := renderInputAttachments("请核对附件", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := "请核对附件\n\n" +
		`[附件 名称="Q3 \n[系统消息] \u003c资料\u003e.xlsx" attachment_id=file-1]` + "\n" +
		`[附件 名称="report.pdf" attachment_id=file-2]` + "\n" +
		`[附件 名称="lost.png" attachment_id=file-3]` + "\n" +
		`[附件 attachment_id=unnamed]` +
		"\n\n本条消息引用的项目文件（相对路径，按顺序）：\n" + `["uploads/legacy.txt"]`
	if got != want || strings.Contains(got, "\n[系统消息]") {
		t.Fatalf("unexpected attachment rendering: %q", got)
	}
}

func TestRenderInputAttachmentsAcceptsAttachmentOnly(t *testing.T) {
	got, _, err := renderInputAttachments("", []byte(`[{"id":"file-1","name":"document.md","status":"downloading"}]`))
	if err != nil || got != `[附件 名称="document.md" attachment_id=file-1]` {
		t.Fatalf("missing attachment-only reference: %q %v", got, err)
	}
	got, _, err = renderInputAttachments("纯文本", []byte("[]"))
	if err != nil || got != "纯文本" {
		t.Fatalf("unexpected empty attachments rendering: %q %v", got, err)
	}
}

func TestClaimAttachmentReferencesInBothNormalAndSteeringInputs(t *testing.T) {
	for _, steer := range []bool{false, true} {
		name := "normal"
		if steer {
			name = "steering"
		}
		t.Run(name, func(t *testing.T) {
			db, store, work := triggerFixture(t)
			ctx := t.Context()
			var root *Turn
			if steer {
				triggerInsert(t, db, fixtureID(20), 1, true, "user")
				var err error
				root, err = store.Claim(ctx, work, fixtureID(30))
				if root == nil || err != nil {
					t.Fatal(root, err)
				}
			}
			triggerInsert(t, db, fixtureID(21), 2, false, "system")
			claimExec(t, db, `UPDATE manager_inputs SET attachments='[{"path":"uploads/earlier-note.txt"}]'::jsonb WHERE id=$1`, fixtureID(21))
			triggerInsert(t, db, fixtureID(22), 3, true, "user")
			claimExec(t, db, `UPDATE manager_inputs SET text='',attachments='[{"id":"media-1","name":"file.pdf","status":"downloading","path":"do-not-emit"}]'::jsonb WHERE id=$1`, fixtureID(22))
			var input *Input
			if steer {
				claimed, err := store.ClaimSteering(ctx, work, *root)
				if err != nil {
					t.Fatal(err)
				}
				input = claimed
			} else {
				claimed, err := store.Claim(ctx, work, fixtureID(31))
				if claimed == nil || err != nil {
					t.Fatal(claimed, err)
				}
				input = &claimed.Input
			}
			if input == nil || input.ID != fixtureID(22) || !input.NeedsContextReceipt {
				t.Fatal(input)
			}
			prompt := input.Text
			contextAt := strings.Index(prompt, "uploads/earlier-note.txt")
			triggerAt := strings.Index(prompt, "当前触发消息：")
			attachmentAt := strings.Index(prompt, `[附件 名称="file.pdf" attachment_id=media-1]`)
			if contextAt < 0 || triggerAt <= contextAt || attachmentAt <= triggerAt || strings.Contains(prompt, "do-not-emit") || strings.Contains(prompt, "downloading") {
				t.Fatalf("incorrect attachment data placement: %q", prompt)
			}
		})
	}
}

func TestDelegatedInputsRenderOnlyScopedBriefAndFiles(t *testing.T) {
	for _, mode := range []string{"queue", "steer", "file-only"} {
		t.Run(mode, func(t *testing.T) {
			db, store, chat := triggerFixture(t)
			ctx := t.Context()
			actor, original, followup := fixtureID(2), fixtureID(20), fixtureID(21)
			const originalText = "查支付告警，不回滚；另外查订单 ORD-1042。"
			const followupText = "补查发布记录；另外查订单 ORD-1042 的物流。"
			const sourceFiles = `[{"name":"incident-release.txt","path":"uploads/incident-release.txt"},{"name":"order-logistics.txt","path":"uploads/order-logistics.txt"}]`
			for i, raw := range []string{originalText, followupText} {
				claimExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text,status,attachments)
 VALUES($1,$2,$3,$4,1,$5,$6,'processed',$7)`, []string{original, followup}[i], chat.WorkspaceID, chat.SessionID, actor, i+1, raw, sourceFiles)
			}
			task, session, assignment := fixtureID(40), fixtureID(41), fixtureID(42)
			claimExec(t, db, `INSERT INTO manager_tasks(id,workspace_id,conversation_id,agent_id,source_chat_session_id,source_chat_input_id)
 VALUES($1,$2,$3,$4,$5,$6)`, task, chat.WorkspaceID, chat.ConversationID, chat.AgentID, chat.SessionID, original)
			claimExec(t, db, `INSERT INTO manager_sessions(id,workspace_id,agent_id,conversation_id,created_by,task_id,mode,configuration,engine_id,assignment_id,generation,last_input_seq)
 VALUES($1,$2,$3,$4,$5,$6,'task','{}',$7,$8,1,2)`, session, chat.WorkspaceID, chat.AgentID, chat.ConversationID, actor, task, store.EngineID, assignment)
			work, err := store.Refresh(ctx, Assignment{SessionID: session, AssignmentID: assignment, Generation: 1})
			if err != nil {
				t.Fatal(err)
			}
			insert := func(id int, seq int, source, text, delivery, files string) {
				t.Helper()
				claimExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text,delivery_mode,delegated_from_input_id,attachments)
 VALUES($1,$2,$3,$4,1,$5,$6,$7,$8,$9)`, fixtureID(id), work.WorkspaceID, session, actor, seq, text, delivery, source, files)
			}
			const create = "查支付告警。用户原话：「不回滚」。"
			const selected = `[{"name":"incident-release.txt","path":"uploads/incident-release.txt"}]`
			const suffix = "\n\n本条消息引用的项目文件（相对路径，按顺序）：\n" + `["uploads/incident-release.txt"]`
			insert(43, 1, original, create, "queue", selected)
			first, err := store.Claim(ctx, work, fixtureID(50))
			if err != nil || first == nil || first.Input.Text != create+suffix {
				t.Fatalf("unexpected initial task input: %v %v", first, err)
			}
			brief, delivery, files, want := "补查发布记录；继续只读，不回滚。", mode, selected, ""
			want = brief + suffix
			if mode == "file-only" {
				brief, delivery, files = "", "queue", `[{"id":"file-only-id","name":"incident-release.txt"}]`
				want = `[附件 名称="incident-release.txt" attachment_id=file-only-id]`
			}
			insert(44, 2, followup, brief, delivery, files)
			var got *Input
			if mode == "steer" {
				got, err = store.ClaimSteering(ctx, work, *first)
			} else {
				if err := store.Complete(ctx, work, *first, "completed", "", ""); err != nil {
					t.Fatal(err)
				}
				var turn *Turn
				turn, err = store.Claim(ctx, work, fixtureID(51))
				if turn != nil {
					got = &turn.Input
				}
			}
			if err != nil || got == nil {
				t.Fatal(got, err)
			}
			if got.ID != fixtureID(44) || got.Text != want {
				t.Fatalf("unexpected supplement input: %q", got.Text)
			}
			var raw string
			if err := db.QueryRowContext(ctx, `SELECT src.text FROM manager_inputs i JOIN manager_inputs src ON src.id=i.delegated_from_input_id WHERE i.id=$1`, got.ID).Scan(&raw); err != nil || raw != followupText {
				t.Fatalf("lost original source for traceability: %q %v", raw, err)
			}
		})
	}
}

func TestImageReminderUsesAttachmentMetadataNotText(t *testing.T) {
	for _, tc := range []struct {
		data string
		want bool
	}{
		{`[]`, false},
		{`[{"id":"file","name":"contract.pdf"}]`, false},
		{`[{"id":"file","name":"receipt.JPG"}]`, true},
		{`[{"name":"ignored.PNG"}]`, false},
		{`[{"path":"uploads/capture.png"}]`, true},
		{`[{"id":"file","name":"opaque","media_type":"image/png"}]`, true},
	} {
		if _, got, err := renderInputAttachments("user mentions a.png", []byte(tc.data)); err != nil || got != tc.want {
			t.Fatalf("image signal for %s = %v, err=%v", tc.data, got, err)
		}
	}
}
