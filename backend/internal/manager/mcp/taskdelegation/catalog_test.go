package taskdelegation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type catalogDelegationStore struct {
	manager.DelegationStore
	manager.ArtifactStore
	scope                manager.DelegationScope
	calls, artifactCalls int
}

func (s *catalogDelegationStore) DelegationSource(context.Context, manager.DelegationIdentity) (manager.DelegationScope, error) {
	s.calls++
	return s.scope, nil
}

func (s *catalogDelegationStore) ConversationDelegationSource(ctx context.Context, v manager.DelegationIdentity) (manager.DelegationScope, error) {
	return s.DelegationSource(ctx, v)
}

func (s *catalogDelegationStore) SelectArtifacts(_ context.Context, scope manager.DelegationScope, ids []string) (any, error) {
	if scope.Channel == nil {
		return nil, manager.Fail("artifact_forbidden", 403, "missing channel")
	}
	s.artifactCalls++
	return map[string]any{"artifact_ids": ids}, nil
}

func (s *catalogDelegationStore) AttachReplyFiles(_ context.Context, scope manager.DelegationScope, files []manager.FileRef) (any, error) {
	if scope.Channel == nil {
		return nil, manager.Fail("artifact_forbidden", 403, "missing channel")
	}
	s.artifactCalls++
	return map[string]any{"files": files}, nil
}

func (s *catalogDelegationStore) ChatTriggerTaskResults(context.Context, manager.DelegationScope, manager.TriggerTaskResultFilter) ([]manager.TriggerTaskResult, error) {
	return []manager.TriggerTaskResult{}, nil
}

func TestStableDelegationCatalogPreservesScope(t *testing.T) {
	secret := strings.Repeat("s", 32)
	id := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	input := manager.NewID()
	token, err := manager.SignDelegation(secret, id)
	if err != nil {
		t.Fatal(err)
	}
	store := &catalogDelegationStore{}
	h, err := Handler(&manager.Delegation{Store: store, Secret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	type reply struct {
		Result struct {
			Tools      []json.RawMessage `json:"tools"`
			IsError    bool              `json:"isError"`
			Structured map[string]any    `json:"structuredContent"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	request := func(path, authorization, grant, grantInput, raw string, status int) reply {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation"+path, strings.NewReader(raw))
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Content-Type", "application/json")
		if authorization != "" {
			r.Header.Set("Authorization", "Bearer "+authorization)
		}
		r.Header.Set("X-Kiko-Chat-Catalog", grant)
		r.Header.Set("X-Kiko-Catalog-Input", grantInput)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != status {
			t.Fatalf("%s: status=%d: %s", path, out.Code, out.Body)
		}
		var v reply
		if status == 200 {
			if err := json.Unmarshal(out.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_delegation_create_session","arguments":{"instruction":"test only"}}}`
	const triggerQuery = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_trigger_run_result","arguments":{}}}`
	const directoryCall = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_delegation_list_delegatable_capabilities","arguments":{"keyword":"订单","type":"mcp","limit":1}}}`
	for _, audience := range []chatAudience{{}, {channel: true}, {group: true}, {channel: true, group: true}} {
		isChannel := audience.channel
		store.scope = manager.DelegationScope{Group: audience.group}
		if isChannel {
			store.scope.Channel = &manager.ChannelActor{ID: manager.NewID(), Generation: 1}
		}
		ordinary := request("?catalog=stable", token, "", "", list, 200).Result.Tools
		if slices.ContainsFunc(ordinary, func(tool json.RawMessage) bool {
			return strings.Contains(string(tool), `"name":"task_delegation_list_delegatable_capabilities"`)
		}) {
			t.Fatal("retired capability directory is still listed")
		}
		if retired := request("?catalog=stable", token, "", "", directoryCall, 200); retired.Error == nil || !strings.Contains(retired.Error.Message, "unknown tool") {
			t.Fatal("retired capability directory can still be called", retired)
		}
		cards := request("?catalog=stable&task_cards=enabled", token, "", "", list, 200).Result.Tools
		if !audience.group || isChannel {
			for name, want := range map[string]bool{
				"task_card_start_sub_session": true, "task_card_inspect_sub_session": false, "task_card_send_to_sub_session": false, "task_card_stop_sub_session": false,
				"task_delegation_create_session": false, "task_delegation_get_session": false, "task_delegation_list_sessions": false,
				"task_delegation_supplement_task": false, "task_delegation_stop_session": false,
				"work_item_get_current": false, "work_item_amend_requirements": false,
				"task_card_todo_create": true, "task_card_todo_list": true,
				"task_card_schedule_create": true, "task_card_schedule_list": true,
			} {
				present := slices.ContainsFunc(cards, func(tool json.RawMessage) bool {
					return strings.Contains(string(tool), `"name":"`+name+`"`)
				})
				if present != want {
					t.Fatalf("card catalog %+v: %s visibility = %t, want %t", audience, name, present, want)
				}
			}
		}
		store.scope.ReportOnly = true
		report := request("?catalog=stable&mode=report", token, "", "", list, 200).Result.Tools
		legacy := request("?mode=report", token, "", "", list, 200).Result.Tools
		wantLegacy := 0
		if isChannel || !audience.group {
			wantLegacy = 1
		}
		if len(ordinary) == 0 || !reflect.DeepEqual(ordinary, report) || len(legacy) != wantLegacy {
			t.Fatalf("catalog mismatch: ordinary=%d report=%d legacy=%d", len(ordinary), len(report), len(legacy))
		}
		hasTriggerQuery := slices.ContainsFunc(ordinary, func(tool json.RawMessage) bool {
			return strings.Contains(string(tool), `"name":"get_trigger_run_result"`)
		})
		if hasTriggerQuery != audience.group {
			t.Fatalf("trigger task query visibility mismatch for %+v", audience)
		}
		for _, tool := range ordinary {
			if strings.Contains(string(tool), `"name":"trigger_task_get_result"`) || strings.Contains(string(tool), `"name":"artifact_select"`) || strings.Contains(string(tool), `"name":"select_artifacts_for_delivery"`) || strings.Contains(string(tool), `"name":"reply_attach_files"`) {
				t.Fatal("legacy alias must not appear in tools/list")
			}
		}
		if audience.group {
			if denied := request("?catalog=stable", token, "", "", triggerQuery, 200); !denied.Result.IsError || !catalogDenied(denied.Result.Structured) {
				t.Fatal("an automatically triggered report authorized the trigger task query")
			}
		}
		if isChannel {
			artifact := manager.NewID()
			callArtifact := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"reply_with_files","arguments":{"files":[{"kind":"artifact","id":"` + artifact + `"}]}}}`
			before := store.artifactCalls
			result := request("?catalog=stable&mode=report", token, "", "", callArtifact, 200).Result
			if result.IsError || result.Structured["files"] == nil || store.artifactCalls != before+1 {
				t.Fatal("authorized channel report artifact call was not routed to the existing store")
			}
			oldCall := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"artifact_select","arguments":{"artifact_ids":["` + artifact + `"]}}}`
			alias := request("?catalog=stable&mode=report", token, "", "", oldCall, 200).Result
			if alias.IsError || !reflect.DeepEqual(alias.Structured, result.Structured) || store.artifactCalls != before+2 {
				t.Fatal("legacy artifact alias did not preserve the same result and authorization")
			}
			priorName := strings.Replace(callArtifact, "reply_with_files", "reply_attach_files", 1)
			prior := request("?catalog=stable&mode=report", token, "", "", priorName, 200).Result
			if prior.IsError || !reflect.DeepEqual(prior.Structured, result.Structured) || store.artifactCalls != before+3 {
				t.Fatal("hidden previous name must route to the renamed tool during an upgrade")
			}
			withText := strings.Replace(callArtifact, `"arguments":{"files":`, `"arguments":{"text":"must not send","files":`, 1)
			invalid := request("?catalog=stable&mode=report", token, "", "", withText, 200)
			if !invalid.Result.IsError && invalid.Error == nil || store.artifactCalls != before+3 {
				t.Fatal("attachment tool must not accept reply text")
			}
		}
		store.scope.ReportOnly = false // A committed user steer must not widen the report endpoint.
		oldTrigger := strings.Replace(triggerQuery, "get_trigger_run_result", "trigger_task_get_result", 1)
		if newReply, oldReply := request("?catalog=stable", token, "", "", triggerQuery, 200),
			request("?catalog=stable", token, "", "", oldTrigger, 200); !reflect.DeepEqual(newReply, oldReply) {
			t.Fatal("legacy trigger alias changed lookup semantics")
		}
		reportCalls := []string{call}
		if audience.group {
			reportCalls = append(reportCalls, triggerQuery)
		} else {
			privateLookup := request("?catalog=stable", token, "", "", triggerQuery, 200)
			if privateLookup.Error == nil || !strings.Contains(privateLookup.Error.Message, "unknown tool") {
				t.Fatal("the trigger query is registered in a private chat")
			}
		}
		for _, body := range reportCalls {
			before := store.calls
			denied := request("?catalog=stable&mode=report", token, "", "", body, 200)
			if !denied.Result.IsError || store.calls != before+1 || !catalogDenied(denied.Result.Structured) {
				t.Fatal("report-only request reached Manager call")
			}
		}
		grant, err := manager.SignChatToolCatalog(secret, manager.ChatToolCatalogGrant{Identity: id, InputID: input, Family: manager.ChatToolCatalogDelegation, Channel: isChannel, Group: audience.group})
		if err != nil {
			t.Fatal(err)
		}
		store.calls = 0
		catalogOnly := request("?catalog=stable", "", grant, input, list, 200)
		if !reflect.DeepEqual(ordinary, catalogOnly.Result.Tools) || store.calls != 0 {
			t.Fatal("schema-only grant does not list the scoped stable catalog")
		}
		for _, body := range reportCalls {
			denied := request("?catalog=stable", "", grant, input, body, 200)
			if !denied.Result.IsError || store.calls != 0 || !catalogDenied(denied.Result.Structured) {
				t.Fatal("schema-only grant unexpectedly reached Manager")
			}
		}
		request("", "", grant, input, list, 401)
		request("?catalog=stable", "", grant, manager.NewID(), list, 401)
		request("?catalog=stable", "invalid", grant, input, list, 401)
	}
}

func catalogDenied(result map[string]any) bool {
	err, _ := result["error"].(map[string]any)
	return err["code"] == "user_authorization_required"
}

func TestStableDelegationCatalogRejectsExplicitAmbiguousAuthorization(t *testing.T) {
	for _, auth := range [][]string{{""}, {"Bearer invalid"}, {"Bearer one", "Bearer two"}} {
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?catalog=stable", nil)
		for _, value := range auth {
			r.Header.Add("Authorization", value)
		}
		a, err := authorizeToolAccess(t.Context(), r, &manager.Delegation{})
		if err == nil || a.schemaOnly {
			t.Fatal("invalid Authorization must not permit a catalog-only fallback")
		}
	}
}

func TestTaskDetailToolOnlyInSelectedChannelCatalog(t *testing.T) {
	secret := strings.Repeat("s", 32)
	id := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	token, err := manager.SignDelegation(secret, id)
	if err != nil {
		t.Fatal(err)
	}
	store := &catalogDelegationStore{}
	h, err := Handler(&manager.Delegation{Store: store, Secret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, query            string
		channel, report, shown bool
	}{
		{"enabled channel", "?catalog=stable&task_detail=enabled", true, false, true},
		{"settings off at harness fetch", "?catalog=stable", true, false, false},
		{"report mode with settings on", "?catalog=stable&mode=report&task_detail=enabled", true, false, true},
		{"report detected in Manager", "?catalog=stable&task_detail=enabled", true, true, true},
		{"web cannot issue an external card", "?catalog=stable&task_detail=enabled", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store.scope = manager.DelegationScope{InputID: manager.NewID(), ReportOnly: tc.report}
			if tc.channel {
				store.scope.Channel = &manager.ChannelActor{ID: manager.NewID(), Generation: 1}
			}
			r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation"+tc.query, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			r.Header.Set("Accept", "application/json, text/event-stream")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+token)
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			if out.Code != http.StatusOK || strings.Contains(out.Body.String(), `"name":"send_task_detail_link"`) != tc.shown {
				t.Fatalf("task detail catalog mismatch: %d", out.Code)
			}
		})
	}
}

func TestConversationProfileSchemasAndInputAuthority(t *testing.T) {
	secret := strings.Repeat("p", 40)
	id := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	store := &catalogDelegationStore{}
	handler, err := Handler(&manager.Delegation{Store: store, Secret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		Result struct {
			Tools   []json.RawMessage `json:"tools"`
			IsError bool              `json:"isError"`
		} `json:"result"`
	}
	request := func(input, catalogue, bearer, body string, status int) response {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?profile=conversation&task_cards=disabled", strings.NewReader(body))
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Kiko-Catalog-Input", input)
		r.Header.Set("X-Kiko-Chat-Catalog", catalogue)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != status {
			t.Fatalf("status=%d, want %d: %s", rec.Code, status, rec.Body.String())
		}
		var got response
		if status == http.StatusOK {
			if e := json.Unmarshal(rec.Body.Bytes(), &got); e != nil {
				t.Fatal(e)
			}
		}
		return got
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const todo = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"task_card_todo_create","arguments":{"title":"fixture","user_requirements":"fixture"}}}`
	var first []json.RawMessage
	var priorBearer string
	for _, mode := range []string{"ordinary", "report", "confirmation"} {
		input := manager.NewID()
		grant, err := manager.SignChatToolCatalog(secret, manager.ChatToolCatalogGrant{Identity: id, InputID: input,
			Family: manager.ChatToolCatalogDelegation, Channel: true, Group: true, TaskCards: true, Detail: true, Fixed: true})
		if err != nil {
			t.Fatal(err)
		}
		execution := id
		execution.InputID = input
		bearer, err := manager.SignDelegation(secret, execution)
		if err != nil {
			t.Fatal(err)
		}
		store.scope = manager.DelegationScope{Identity: execution, InputID: input, ActorID: manager.NewID(),
			Channel: &manager.ChannelActor{ID: manager.NewID(), Generation: 1}, Group: true, ReportOnly: mode == "report"}
		if mode == "confirmation" {
			bearer = ""
		}
		before := store.calls
		got := request(input, grant, bearer, list, http.StatusOK).Result.Tools
		for _, legacy := range []string{"task_delegation_create_session", "task_delegation_get_session",
			"work_item_get_current", "work_item_amend_requirements", "task_delegation_create_todo", "create_scheduled_task"} {
			if slices.ContainsFunc(got, func(v json.RawMessage) bool {
				return strings.Contains(string(v), `"name":"`+legacy+`"`)
			}) {
				t.Fatalf("%s advertises retired tool %s", mode, legacy)
			}
		}
		if store.calls != before {
			t.Fatal("schema discovery queried live execution authority")
		}
		if first == nil {
			first = got
			if !slices.ContainsFunc(first, func(tool json.RawMessage) bool {
				return strings.Contains(string(tool), `"name":"task_card_start_sub_session"`)
			}) {
				t.Fatal("missing task-card operation")
			}
		} else if !reflect.DeepEqual(first, got) {
			t.Fatalf("schemas or order changed in %s", mode)
		}
		if priorBearer != "" {
			request(input, grant, priorBearer, list, http.StatusUnauthorized)
		}
		if mode != "ordinary" && !request(input, grant, bearer, todo, http.StatusOK).Result.IsError {
			t.Fatalf("%s could create a todo", mode)
		}
		priorBearer = bearer
	}
}
