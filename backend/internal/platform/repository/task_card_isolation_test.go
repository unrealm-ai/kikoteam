package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
)

func TestTaskCardsIndependentGoalsAndPrivateFiles(t *testing.T) {
	db, m, _, w, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	conv, err := m.ResolveWebConversation(ctx, w, actor, agent)
	if err != nil {
		t.Fatal(err)
	}
	chat, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conv.ID, Mode: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	in, _, err := m.SubmitInput(ctx, w, actor, chat.ID, "goals", "分别办理两张海报。")
	if err != nil {
		t.Fatal(err)
	}
	store := m.Store.(*managerrepo.Store)
	store.RuntimeRoot = t.TempDir()
	store.WorkAssets, err = skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := startHistoryTestTask(t, store, w, chat.ID, in.ID)
	scope := manager.WorkScope{Identity: identity.DelegationIdentity, InputID: in.ID}
	work := func(name string, a manager.WorkArguments) (any, error) { return store.WorkTool(ctx, scope, name, a) }
	checkError := func(err error, code string) {
		t.Helper()
		var e *manager.Error
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
	}
	a := manager.WorkArguments{RequestKey: "print", Title: "印刷版", Goal: "交付两张印刷图", RequiredFiles: []string{"image/png", "image/png"}, NeedsAcceptance: true}
	type result struct {
		id  string
		err error
	}
	begin := func(args manager.WorkArguments) result {
		out, err := work("begin_task", args)
		var receipt struct {
			ID string `json:"task_id"`
		}
		if err == nil {
			err = json.Unmarshal(out.(json.RawMessage), &receipt)
		}
		return result{receipt.ID, err}
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { results <- begin(a) }()
	}
	first, again := <-results, <-results
	if first.err != nil || again.err != nil || first.id == "" || first.id != again.id {
		t.Fatalf("lost create idempotency: %v %v", first, again)
	}
	different := a
	different.NeedsAcceptance = false
	checkError(begin(different).err, "idempotency_conflict")
	second := begin(manager.WorkArguments{RequestKey: "send", Title: "发送海报", Goal: "将确认稿发给客户", RelatedTaskID: first.id})
	if second.err != nil || second.id == first.id {
		t.Fatal(second)
	}
	update := manager.ProgressUpdate{BaseVersion: "0", Summary: "已核对要求"}
	_, err = store.UpdateTaskProgress(ctx, scope, update)
	checkError(err, "card_required")
	for _, id := range []string{first.id, second.id} {
		update.TaskID = id
		if _, err = store.UpdateTaskProgress(ctx, scope, update); err != nil {
			t.Fatal(err)
		}
	}
	_, err = work("finish_task", manager.WorkArguments{TaskID: first.id, Result: "文件就绪"})
	checkError(err, "artifacts_missing")
	outsider := manager.NewID()
	reviewExec(t, db, "INSERT INTO platform_accounts(id,email,name,password_hash) VALUES($1,'viewer@fixture.test','Viewer','unused')", outsider)
	reviewExec(t, db, "INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')", w, outsider)
	checkError(store.DecideCard(ctx, w, outsider, second.id, 1, "stopped"), "resource_not_found")
	if err = store.DecideCard(ctx, w, actor, second.id, 1, "stopped"); err != nil {
		t.Fatal(err)
	}
	update.TaskID = second.id
	update.BaseVersion = "1"
	_, err = store.UpdateTaskProgress(ctx, scope, update)
	checkError(err, "card_changed")
	update.TaskID = first.id
	if _, err = store.UpdateTaskProgress(ctx, scope, update); err != nil {
		t.Fatal(err)
	}
	revision := manager.WorkArguments{TaskID: first.id, Changes: "补充印刷说明"}
	for range 2 {
		if _, err = work("supplement_card", revision); err != nil {
			t.Fatal(err)
		}
	}
	revised, err := m.GetTask(ctx, w, actor, first.id)
	if err != nil || revised.Card.Edition != 1 || strings.Count(revised.Card.Requirements, revision.Changes) != 1 {
		t.Fatal("revision after an existing progress binding was lost or duplicated", err)
	}
	snapshot, err := m.GetTask(ctx, w, actor, second.id)
	if err != nil || snapshot.Card.RelatedTaskID != first.id || snapshot.Card.State != "stopped" {
		t.Fatal(snapshot, err)
	}
	var stop int
	if err = db.QueryRow("SELECT stop_revision FROM manager_sessions WHERE id=$1", chat.ID).Scan(&stop); err != nil || stop != 0 {
		t.Fatal("cancel stopped chat", stop, err)
	}
	imageID := manager.NewID()
	image := []byte("\x89PNG\r\n\x1a\nimmutable-fixture")
	if err = manager.MaterializeImage(store.RuntimeRoot, w, agent, conv.ID, "", "", imageID, image); err != nil {
		t.Fatal(err)
	}
	out, err := work("artifact_publish", manager.WorkArguments{TaskID: first.id, Path: "outputs/images/" + imageID + ".png"})
	if err != nil {
		t.Fatal(err)
	}
	f := out.(manager.Artifact)
	replayed, err := work("artifact_publish", manager.WorkArguments{TaskID: first.id, Path: "outputs/images/" + imageID + ".png"})
	if err != nil || replayed.(manager.Artifact).ID != f.ID || f.NextAction != "" {
		t.Fatal("replaying the first file must not fulfill both requested posters", err)
	}
	_, err = work("finish_task", manager.WorkArguments{TaskID: first.id, Result: "文件就绪"})
	checkError(err, "artifacts_missing")
	nextImage := manager.NewID()
	if err = manager.MaterializeImage(store.RuntimeRoot, w, agent, conv.ID, "", "", nextImage, image); err != nil {
		t.Fatal(err)
	}
	out, err = work("artifact_publish", manager.WorkArguments{TaskID: first.id, Path: "outputs/images/" + nextImage + ".png"})
	if err != nil || out.(manager.Artifact).NextAction == "" {
		t.Fatal("missing submission hint after both files were published", err)
	}
	source, err := store.DelegationSource(ctx, identity.DelegationIdentity)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{first.id, second.id} {
		path := "outputs/images/" + imageID + ".png"
		ids, paths, err := store.CardSourceAttachments(ctx, source, target, []string{f.ID}, []string{path, "uploads/user.txt"})
		if err != nil || len(ids) != len(paths)-1 || (len(ids) == 0) != (target == first.id) || paths[len(paths)-1] != "uploads/user.txt" {
			t.Fatal("only already shared artifacts of the selected task may be omitted", ids, paths, err)
		}
	}
	if _, _, err = store.SessionArtifact(ctx, w, outsider, chat.ID, f.ID); err == nil {
		t.Fatal("private bytes leaked")
	}
	if _, _, err = store.SessionArtifact(ctx, w, actor, manager.NewID(), f.ID); err == nil {
		t.Fatal("file readable from wrong session")
	}
	_, _, err = m.SubmitCardInput(ctx, w, actor, chat.ID, "wrong-file", "修改这张", "queue", &manager.CardFocus{TaskID: second.id, ArtifactID: f.ID}, nil)
	checkError(err, "resource_not_found")
	if _, err = work("finish_task", manager.WorkArguments{TaskID: first.id, Result: "文件就绪"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = m.GetTask(ctx, w, actor, first.id)
	if err != nil || !snapshot.Inline || snapshot.Card.State != "review" || len(snapshot.Card.Files) != 2 {
		t.Fatal(snapshot, err)
	}
	if err = store.DecideCard(ctx, w, actor, first.id, 1, "delivered"); err != nil {
		t.Fatal(err)
	}
	checkError(store.DecideCard(ctx, w, actor, first.id, 2, "delivered"), "card_changed")
	var current, notified int64
	err = db.QueryRow(`SELECT k.card_version, (SELECT (event->>'card_version')::bigint FROM manager_session_events WHERE session_id=$2 AND event->>'type'='task.card_updated' AND event->>'task_id'=k.id::text ORDER BY seq DESC LIMIT 1) FROM manager_tasks k WHERE id=$1`, first.id, chat.ID).Scan(&current, &notified)
	if err != nil || notified != current {
		t.Fatalf("chat notified at version %d, task at %d: %v", notified, current, err)
	}
}

func TestSubSessionCursorAndStopAreScoped(t *testing.T) {
	ctx := t.Context()
	_, m, _, w, actor, agent, _ := managerFixture(t)
	conv, err := m.ResolveWebConversation(ctx, w, actor, agent)
	if err != nil {
		t.Fatal(err)
	}
	chat, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conv.ID, Mode: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	input, _, err := m.SubmitInput(ctx, w, actor, chat.ID, "pair", "分别办理两份独立交付。")
	if err != nil {
		t.Fatal(err)
	}
	store := m.Store.(*managerrepo.Store)
	id, _ := startHistoryTestTask(t, store, w, chat.ID, input.ID)
	scope, err := store.DelegationSource(ctx, id.DelegationIdentity)
	if err != nil {
		t.Fatal(err)
	}
	d := manager.Delegation{Manager: m, Store: store}
	start := func(title string) (string, string) {
		t.Helper()
		out, err := store.WorkTool(ctx, manager.WorkScope{Identity: id.DelegationIdentity, InputID: input.ID}, "create_task", manager.WorkArguments{Title: title, Goal: title, RequestKey: title, Steps: []string{"检查" + title, "交付" + title}})
		if err != nil {
			t.Fatal(err)
		}
		var card struct {
			ID string `json:"task_id"`
		}
		if err = json.Unmarshal(out.(json.RawMessage), &card); err != nil {
			t.Fatal(err)
		}
		initial, err := m.GetTask(ctx, w, actor, card.ID)
		if err != nil || initial.ReportedProgress == nil || initial.ReportedProgress.PlanVersion != "1" ||
			len(initial.ReportedProgress.Steps) != 2 || initial.ReportedProgress.Steps[0].Label != "检查"+title || initial.ReportedProgress.Steps[0].Status != "pending" {
			t.Fatal("card created without its own initial plan", err)
		}
		run, err := d.Call(ctx, scope, "start_sub_session", manager.DelegationArgs{TaskID: card.ID, Instruction: "检查现有成果。"})
		if err != nil {
			t.Fatal(err)
		}
		return card.ID, run.(map[string]any)["sub_session_id"].(string)
	}
	task, a := start("海报")
	other, b := start("短片")
	var childInput string
	if err = store.DB.QueryRowContext(ctx, "SELECT initial_input_id FROM manager_sessions WHERE id=$1", b).Scan(&childInput); err != nil {
		t.Fatal(err)
	}
	childIdentity, _ := startHistoryTestTask(t, store, w, b, childInput)
	childScope := manager.WorkScope{Identity: childIdentity.DelegationIdentity, InputID: childInput}
	update := manager.ProgressUpdate{TaskID: other, BaseVersion: "1", Summary: "正在核对分镜"}
	for range 2 {
		if _, err = store.UpdateTaskProgress(ctx, childScope, update); err != nil {
			t.Fatal(err)
		}
	}
	var updates int
	if err = store.DB.QueryRowContext(ctx, `SELECT count(*) FROM manager_session_events WHERE session_id=$1
 AND event->>'type'='task.progress_updated' AND event->>'task_id'=$2 AND event->>'edition'='1'
 AND event->>'summary'=$3`, b, other, update.Summary).Scan(&updates); err != nil || updates != 1 {
		t.Fatalf("child progress/retry produced %d matching events: %v", updates, err)
	}
	childCard, err := m.GetTask(ctx, w, actor, other)
	if err != nil || childCard.ReportedProgress == nil || childCard.ReportedProgress.Summary != update.Summary {
		t.Fatal("task card and child event disagree", err)
	}
	inspect := func(child, cursor string) (any, error) {
		return d.Call(ctx, scope, "inspect_sub_session", manager.DelegationArgs{SubSessionID: child, AfterCursor: cursor})
	}
	snap, err := inspect(a, "")
	if err != nil {
		t.Fatal(err)
	}
	cursor := snap.(map[string]any)["after_cursor"].(string)
	if _, err = inspect(b, cursor); err == nil {
		t.Fatal("accepted another child's cursor")
	}
	if _, err = d.Call(ctx, scope, "stop_sub_session", manager.DelegationArgs{SubSessionID: a}); err != nil {
		t.Fatal(err)
	}
	delta, err := inspect(a, cursor)
	if err != nil || delta.(map[string]any)["after_cursor"] == cursor {
		t.Fatal("missing incremental stop activity", err)
	}
	card, err := m.GetTask(ctx, w, actor, task)
	if err != nil || card.Card.State != "working" {
		t.Fatal("stopping child canceled business task", err)
	}
}
