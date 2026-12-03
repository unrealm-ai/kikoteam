package repository

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	delegation "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestPlannedTodoListMCPOnlyListsAuthorizedActiveTodos(t *testing.T) {
	db, m, d, scope := plannedFixture(t)
	ctx := t.Context()
	makeTodo := func(title string) manager.PlannedTask {
		t.Helper()
		out, err := d.Call(ctx, scope, "create_todo", manager.DelegationArgs{Title: &title, Instruction: "private brief " + title})
		if err != nil {
			t.Fatal(err)
		}
		return out.(manager.PlannedTask)
	}
	first, second := makeTodo("待办一"), makeTodo("待办二")
	started := makeTodo("已启动")
	if _, err := d.Call(ctx, scope, "start_todo", manager.DelegationArgs{TaskID: started.TaskID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	canceled := makeTodo("已取消")
	if _, err := d.Call(ctx, scope, "cancel_todo", manager.DelegationArgs{TaskID: canceled.TaskID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	archived := makeTodo("已归档")
	if _, err := m.ControlSession(ctx, scope.WorkspaceID, scope.ActorID, archived.SessionID, true); err != nil {
		t.Fatal(err)
	}

	d.Secret = strings.Repeat("t", 32)
	token, err := manager.SignDelegation(d.Secret, scope.Identity)
	if err != nil {
		t.Fatal(err)
	}
	h, err := delegation.Handler(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		Result struct {
			IsError    bool `json:"isError"`
			Structured struct {
				Items []struct {
					TaskID  string `json:"task_id"`
					Title   string `json:"title"`
					State   string `json:"planning_state"`
					Version string `json:"planning_version"`
				} `json:"items"`
				NextCursor string `json:"next_cursor"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	call := func(query, name, args string) response {
		t.Helper()
		req := httptest.NewRequest("POST", "/mcp/task-delegation"+query, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_delegation_`+name+`","arguments":`+args+`}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		var value response
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &value) != nil || strings.Contains(out.Body.String(), "private brief") {
			t.Fatal(out.Code, out.Body.String())
		}
		return value
	}
	page := call("?catalog=stable", "list_todos", `{"limit":1}`).Result
	if page.IsError || len(page.Structured.Items) != 1 || page.Structured.Items[0].TaskID != second.TaskID || page.Structured.NextCursor == "" {
		t.Fatalf("bad first page: %+v", page)
	}
	cursor, err := json.Marshal(page.Structured.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	next := call("?catalog=stable", "list_todos", `{"cursor":`+string(cursor)+`}`).Result
	if next.IsError || len(next.Structured.Items) != 1 || next.Structured.Items[0].TaskID != first.TaskID ||
		next.Structured.Items[0].Title != "待办一" || next.Structured.Items[0].State != "planned" ||
		next.Structured.Items[0].Version != "1" || next.Structured.NextCursor != "" {
		t.Fatalf("bad second page: %+v", next)
	}
	if !call("?catalog=stable", "list_sessions", `{"cursor":`+string(cursor)+`}`).Result.IsError {
		t.Fatal("reused a cursor for a different list")
	}
	if !call("?catalog=stable", "list_todos", `{"task_id":"`+started.TaskID+`"}`).Result.IsError {
		t.Fatal("accepted an unsupported target selector")
	}
	if !call("?catalog=stable&mode=report", "list_todos", "{}").Result.IsError {
		t.Fatal("report turn executed todo list")
	}
	var inputs int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM manager_inputs WHERE session_id IN ($1,$2)`, first.SessionID, second.SessionID).Scan(&inputs); err != nil || inputs != 0 {
		t.Fatalf("listing generated execution inputs: %d (%v)", inputs, err)
	}
}
