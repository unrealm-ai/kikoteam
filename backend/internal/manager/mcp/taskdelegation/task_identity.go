package taskdelegation

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// Old in-flight tool calls may still submit a session_id from model history.
// Translate only the well-known task selectors and only after the original
// chat's authority has resolved it. The catalog and all replies stay task-only.
const oldTriggerResultTool = "trigger_task_get_result"
const triggerResultTool = "get_trigger_run_result"
const oldArtifactSelectTool = "artifact_select"
const previousArtifactSelectTool = "select_artifacts_for_delivery"
const oldReplyWithFilesTool = "reply_attach_files"
const replyWithFilesTool = "reply_with_files"

func translateLegacyToolCall(r *http.Request, d *manager.Delegation, a toolAccess) error {
	if r.Method != http.MethodPost {
		return nil
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	body := raw
	defer func() {
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}()
	if !bytes.Contains(raw, []byte(`"instruction"`)) && !bytes.Contains(raw, []byte(`"session_id"`)) && !bytes.Contains(raw, []byte(oldTriggerResultTool)) && !bytes.Contains(raw, []byte(oldArtifactSelectTool)) && !bytes.Contains(raw, []byte(previousArtifactSelectTool)) && !bytes.Contains(raw, []byte(oldReplyWithFilesTool)) {
		return nil
	}
	var req map[string]json.RawMessage
	var params map[string]json.RawMessage
	if json.Unmarshal(raw, &req) != nil || string(req["method"]) != `"tools/call"` ||
		json.Unmarshal(req["params"], &params) != nil {
		return nil
	}
	var name string
	if json.Unmarshal(params["name"], &name) != nil {
		return nil
	}
	replacement := ""
	switch name {
	case oldTriggerResultTool:
		replacement = triggerResultTool
	case oldReplyWithFilesTool:
		replacement = replyWithFilesTool
	case oldArtifactSelectTool, previousArtifactSelectTool:
		var args map[string]json.RawMessage
		var ids []string
		if json.Unmarshal(params["arguments"], &args) != nil || len(args) != 1 || json.Unmarshal(args["artifact_ids"], &ids) != nil {
			return nil // Let the transport reject the unsupported old wire shape.
		}
		files := make([]manager.FileRef, 0, len(ids))
		for _, id := range ids {
			files = append(files, manager.FileRef{Kind: manager.FileArtifact, ID: id})
		}
		params["arguments"], err = json.Marshal(manager.DelegationArgs{Files: files})
		if err != nil {
			return err
		}
		replacement = replyWithFilesTool
	}
	if replacement != "" {
		// Keep old clients working without listing the old name. SDK dispatch
		// still runs the new name through the same audience, report and grant gates.
		params["name"], err = json.Marshal(replacement)
		if err != nil {
			return err
		}
		body, err = replaceToolCallParams(req, params)
		return err
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(params["arguments"], &args) != nil {
		return nil
	}
	// Legacy calls use instruction. Leaving both keys intact when supplied
	// together makes the SDK reject the ambiguous call before dispatch.
	if usesUserRequirements(name) && args["instruction"] != nil && args["user_requirements"] == nil {
		args["user_requirements"] = args["instruction"]
		delete(args, "instruction")
		params["arguments"], err = json.Marshal(args)
		if err != nil {
			return err
		}
		body, err = replaceToolCallParams(req, params)
		if err != nil {
			return err
		}
	}
	var session string
	if a.report || a.schemaOnly || !legacyTaskSelector(name) || args["task_id"] != nil ||
		json.Unmarshal(args["session_id"], &session) != nil || !manager.ValidID(session) {
		return nil
	}
	ctx := r.Context()
	if a.scope.WebGroup != nil {
		ctx = manager.WithWebGroupExecution(ctx, *a.scope.WebGroup)
	}
	if a.scope.Channel != nil {
		ctx = manager.WithChannelActor(ctx, *a.scope.Channel)
	}
	v, err := d.Store.DelegatedSession(ctx, a.scope, session)
	if err != nil || v.TaskID == nil || !manager.ValidID(*v.TaskID) {
		// The regular strict schema still rejects the unresolvable alias. Don't
		// reflect a guessed or unauthorized identifier in a recovery hint.
		return nil
	}
	args["task_id"], err = json.Marshal(*v.TaskID)
	if err != nil {
		return err
	}
	delete(args, "session_id")
	params["arguments"], err = json.Marshal(args)
	if err != nil {
		return err
	}
	body, err = replaceToolCallParams(req, params)
	return err
}

func replaceToolCallParams(req, params map[string]json.RawMessage) ([]byte, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req["params"] = raw
	return json.Marshal(req)
}

func usesUserRequirements(name string) bool {
	return name == "task_delegation_create_session" || name == "task_delegation_supplement_task"
}

func legacyTaskSelector(name string) bool {
	if op, ok := taskCardOperations[name]; ok {
		switch op {
		case "start_todo", "cancel_todo", "supplement_todo":
			return true
		}
	}
	selector, ok := strings.CutPrefix(name, "task_delegation_")
	if !ok {
		return false
	}
	switch selector {
	case "get_session", "supplement_task", "stop_session", "start_todo", "cancel_todo", "supplement_todo":
		return true
	default:
		return false
	}
}

// Projection only at the chat tool boundary: the store, runner and Web
// contracts still use Session and its native IDs internally.
func modelTaskResult(out any, taskID string) (any, error) {
	raw, err := json.Marshal(chatResult(out))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err = dec.Decode(&value); err != nil {
		return nil, err
	}
	hideSessionIdentity(value)
	if fields, ok := value.(map[string]any); ok && taskID != "" {
		fields["task_id"] = taskID
	}
	return value, nil
}

func hideSessionIdentity(value any) {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if k == "session_id" || strings.HasSuffix(k, "_session_id") {
				delete(v, k)
			} else {
				hideSessionIdentity(child)
			}
		}
		// Policy list and stop returned the native Session record; its generic
		// id is also a session identity. Keep id on Inputs/Turns/events.
		if v["mode"] == "task" && v["task_id"] != nil && v["execution"] != nil {
			delete(v, "id")
		}
	case []any:
		for _, child := range v {
			hideSessionIdentity(child)
		}
	}
}
