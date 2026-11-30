package repository

import (
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	ms "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	ps "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestEmployeeDebugTaskManagementAndSelectedPackages(t *testing.T) {
	db, m, _, w, owner, employee, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	store.SnapshotCapabilities = SnapshotCapabilities
	maintainer, ordinary := ps.NewID(), ps.NewID()
	for _, a := range []string{maintainer, ordinary} {
		insertWorkspaceAccount(t, db, a, a+"@debug.example.test")
		reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, w, a)
	}
	reviewExec(t, db, `INSERT INTO platform_agent_maintainers(workspace_id,agent_id,user_id,granted_by) VALUES($1,$2,$3,$4)`, w, employee, maintainer, owner)
	usage := &ps.AgentUsageService{Store: &AgentUsageStore{DB: db}}
	scope, err := usage.Get(ctx, w, owner, employee)
	if err != nil {
		t.Fatal(err)
	}
	scope.UsageConfig.Access.Deny = []ps.UsageSelector{{Channel: "web", Kind: "user", ID: maintainer}}
	if _, err = usage.Update(ctx, w, owner, employee, scope); err != nil {
		t.Fatal(err)
	}
	packs := &ps.PackageService{Store: NewPackageStore(db)}
	pack, err := packs.Create(ctx, w, owner, employee, ps.PackageCreate{Name: "Debug selected", ConversationScope: &ps.PackageConversationScope{
		Private: ps.PackageConversationRule{Mode: "inherit_with_blacklist"}, Group: ps.PackageConversationRule{Mode: "inherit_with_blacklist"}}})
	if err != nil {
		t.Fatal(err)
	}
	q := ms.EmployeeDebugInput{Instruction: "  preserve raw prompt  ", PackageIDs: []string{pack.ID}}
	if _, err = m.CreateEmployeeDebug(ctx, w, ordinary, employee, q); err == nil {
		t.Fatal("ordinary member created a debug task")
	}
	if _, err = m.CreateEmployeeDebug(ctx, w, maintainer, employee, ms.EmployeeDebugInput{Instruction: "wrong", PackageIDs: []string{ps.NewID()}}); err == nil {
		t.Fatal("accepted unavailable package")
	}
	first, err := m.CreateEmployeeDebug(ctx, w, maintainer, employee, q)
	if err != nil {
		t.Fatal(err)
	}
	other, err := m.CreateEmployeeDebug(ctx, w, owner, employee, ms.EmployeeDebugInput{Instruction: "second", PackageIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []ms.EmployeeDebugTask{first, other} {
		detail, err := m.GetTask(ctx, w, maintainer, v.ID)
		if err != nil || detail.TaskSpaceID == nil || detail.ConversationID != "" || detail.InitialInput == nil {
			t.Fatal(detail, err)
		}
		if v.ID == first.ID && detail.InitialInput.Text != q.Instruction {
			t.Fatal("prompt altered", detail.InitialInput.Text)
		}
	}
	checkDebugExecution(t, db, first, pack.ID, maintainer, w, employee)
	history, err := m.ReplayTrace(ctx, w, maintainer, ms.ReplayQuery{Kind: "task", ID: other.ID})
	if err != nil || history.History.State != "missing" {
		t.Fatal(history, err)
	}
	list, err := m.EmployeeDebugTasks(ctx, w, maintainer, employee, "", 20)
	if err != nil || len(list.Items) != 2 || list.Items[1].Actor != maintainer || !slices.Equal(list.Items[1].PackageIDs, q.PackageIDs) {
		t.Fatal(list, err)
	}
	formal, err := m.ListTasks(ctx, w, owner, "", ms.TaskFilter{})
	if err != nil || len(formal.Items) != 0 {
		t.Fatal(formal, err)
	}
	reviewExec(t, db, `DELETE FROM platform_agent_maintainers WHERE workspace_id=$1 AND agent_id=$2 AND user_id=$3`, w, employee, maintainer)
	if _, err = m.GetTask(ctx, w, maintainer, first.ID); err == nil {
		t.Fatal("revoked maintainer read debug task")
	}
	if _, err = m.ReplayTrace(ctx, w, maintainer, ms.ReplayQuery{Kind: "task", ID: other.ID}); err == nil {
		t.Fatal("revoked maintainer read debug trace")
	}
}

func checkDebugExecution(t *testing.T, db *sql.DB, task ms.EmployeeDebugTask, pack, actor, w, employee string) {
	t.Helper()
	var input, space string
	if err := db.QueryRow(`SELECT initial_input_id,task_space_id FROM manager_sessions WHERE id=$1`, task.SessionID).Scan(&input, &space); err != nil {
		t.Fatal(err)
	}
	var allowed bool
	if err := db.QueryRow(`SELECT manager_input_admission_allowed($1)`, input).Scan(&allowed); err != nil || !allowed {
		t.Fatal("manage-only actor cannot start", allowed, err)
	}
	turn := ps.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,1,$5,1,'running')`, turn, w, task.SessionID, input, ps.NewID())
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, task.SessionID, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, input, turn)
	ctx := ps.WithTaskSpaceExecution(t.Context(), ps.TaskSpaceExecution{TaskSpaceID: space, InputID: input})
	packs := &ps.PackageService{Store: NewPackageStore(db)}
	var caps ps.ExecutionCapabilities
	err := packs.Store.WithWorkspace(ctx, w, func(tx ps.PackageTx) error {
		var e error
		caps, e = SnapshotCapabilities(ctx, tx.(*packageTx).model.tx, w, actor, employee)
		return e
	})
	if err != nil || len(caps.Packages) != 1 || caps.Packages[0].ID != pack {
		t.Fatal(caps, err)
	}
	runtime := &ps.RuntimeService{Packages: packs}
	list, err := runtime.Effective(ctx, w, actor, employee, &caps)
	if err != nil || len(list) != 1 || list[0].ID != pack {
		t.Fatal(list, err)
	}
}

func debugRuntimeReply(t *testing.T, w http.ResponseWriter, body runtimeRequest) bool {
	t.Helper()
	if len(body.Messages) == 0 || !strings.Contains(fmt.Sprint(body.Messages[len(body.Messages)-1].Content), "DEBUG-FIRST") {
		return false
	}
	var builtin bool
	for _, tool := range body.Tools {
		name := tool.Function.Name
		builtin = builtin || strings.HasPrefix(name, "mcp__builtin__")
		if strings.Contains(name, "task_delegation") || strings.Contains(name, "group_history") {
			t.Errorf("unexpected conversation tool for debug task: %s", name)
		}
	}
	if !builtin {
		t.Error("ordinary task builtins missing")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, err := fmt.Fprint(w, "data: {\"id\":\"debug\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"debug ordinary execution\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"debug\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	if err != nil {
		t.Error(err)
	}
	return true
}
