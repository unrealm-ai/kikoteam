package repository

import (
	"database/sql"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestManagerRuntimeBashCompletionEndToEnd(t *testing.T) {
	testManagerRuntime(t, "bash-completion")
}

var completionProcessID = regexp.MustCompile(`[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

func bashCompletionReply(t *testing.T, w http.ResponseWriter, req runtimeRequest) {
	var input string
	var results []string
	for _, message := range req.Messages {
		switch message.Role {
		case "user":
			input, results = fmt.Sprint(message.Content), nil
		case "tool":
			results = append(results, fmt.Sprint(message.Content))
		}
	}
	call := func(name string, args any) {
		t.Helper()
		for _, tool := range req.Tools {
			if tool.Function.Name == name {
				humanToolStream(t, w, []string{name}, []any{args})
				return
			}
		}
		t.Errorf("missing required continuation tool %s", name)
		humanTextStream(t, w, "Fixture tool not found.")
	}
	switch {
	case strings.Contains(input, "[系统消息] 命令执行结果"):
		switch len(results) {
		case 0:
			call("mcp__builtin__bash_poll", map[string]any{"process_id": completionProcessID.FindString(input), "yield_time_ms": 0})
		case 1:
			if !strings.Contains(results[0], "fixture-stdout") {
				t.Errorf("missing Bash output after wake: %s", results[0])
			}
			if strings.Contains(input, "退出码 7") {
				humanTextStream(t, w, "FAILURE-CONTINUED")
			} else {
				call("mcp__task_delegation__reply_with_files", map[string]any{"files": []map[string]string{{"kind": "project_file", "path": "outputs/process-result.txt"}}})
			}
		default:
			if !strings.Contains(results[1], "queued_for_reply") {
				t.Errorf("unable to attach result after wake: %s", results[1])
			}
			humanTextStream(t, w, "SUCCESS-CONTINUED")
		}
	case strings.Contains(input, "BASH-SUCCESS") || strings.Contains(input, "BASH-FAIL") || strings.Contains(input, "BASH-SYNC") || strings.Contains(input, "BASH-CANCEL"):
		if len(results) != 0 {
			humanTextStream(t, w, "Original turn may finish.")
			return
		}
		command, wait := "printf sync", 5000
		if strings.Contains(input, "BASH-SUCCESS") {
			command, wait = "sleep 1; mkdir -p outputs; printf fixture-stdout | tee outputs/process-result.txt", 10
		}
		if strings.Contains(input, "BASH-FAIL") {
			command, wait = "sleep 1; printf fixture-stdout; exit 7", 10
		}
		if strings.Contains(input, "BASH-CANCEL") {
			command, wait = "sleep 120", 10
		}
		call("mcp__builtin__bash_start", map[string]any{"command": command, "yield_time_ms": wait, "tty": strings.Contains(input, "BASH-CANCEL")})
	default:
		humanTextStream(t, w, "Fixture ready.")
	}
}

func verifyRuntimeBashCompletion(t *testing.T, db *sql.DB, session, sessionPath, base, conversation string, call func(string, string, any, string) map[string]any, waitStatus func(string), wait func(func() bool)) {
	t.Helper()
	enqueue := func(marker string) {
		call("POST", sessionPath+"/inputs", map[string]string{"text": marker, "delivery_mode": "queue"}, marker)
	}
	completed := func(result string) bool {
		var found bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT FROM manager_turns t JOIN manager_inputs i ON i.id=t.input_id
 WHERE t.session_id=$1 AND i.process_completion_id IS NOT NULL AND t.status='completed' AND t.result_summary=$2)`, session, result).Scan(&found)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	enqueue("BASH-SYNC")
	wait(func() bool {
		var found bool
		if err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT FROM manager_turns t JOIN manager_inputs i ON i.id=t.input_id WHERE t.session_id=$1 AND i.text='BASH-SYNC' AND t.status='completed')`, session).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return found
	})
	enqueue("BASH-SUCCESS")
	wait(func() bool { return completed("SUCCESS-CONTINUED") })
	enqueue("BASH-FAIL")
	wait(func() bool { return completed("FAILURE-CONTINUED") })
	waitStatus("completed")
	var count, attached int
	if err := db.QueryRowContext(t.Context(), `SELECT
 (SELECT count(*) FROM manager_inputs i WHERE i.session_id=$1 AND i.process_completion_id IS NOT NULL),
 (SELECT count(*) FROM manager_web_reply_artifacts f JOIN manager_turns t ON t.id=f.chat_turn_id WHERE t.session_id=$1)`, session).Scan(&count, &attached); err != nil {
		t.Fatal(err)
	}
	if count != 2 || attached != 1 {
		t.Fatalf("want two async wakes and one Web attachment, got wakes=%d files=%d", count, attached)
	}

	verifyRuntimeBashCancellation(t, db, session, sessionPath, call, wait, func() { enqueue("BASH-CANCEL") })
	const afterStop = "BASH-FAIL-AFTER-STOP"
	enqueue(afterStop)
	// The stop only fences earlier inputs, not later Bash continuations on
	// the same session after idle release.
	wait(func() bool {
		var resumed bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT FROM manager_process_completions p
 JOIN manager_turns origin ON origin.id=p.origin_turn_id JOIN manager_inputs src ON src.id=origin.input_id
 JOIN manager_inputs wake ON (wake.session_id,wake.process_completion_id)=(p.session_id,p.process_id)
 JOIN manager_turns resumed ON resumed.id=wake.turn_id WHERE p.session_id=$1 AND src.text=$2
 AND resumed.status='completed' AND resumed.result_summary='FAILURE-CONTINUED')`, session, afterStop).Scan(&resumed)
		if err != nil {
			t.Fatal(err)
		}
		return resumed
	})
	task := call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "task", "input": map[string]string{"text": "BASH-CANCEL"}}, "cancel-bare-task")["id"].(string)
	verifyRuntimeBashCancellation(t, db, task, base+"/sessions/"+task, call, wait, func() {})
}

func verifyRuntimeBashCancellation(t *testing.T, db *sql.DB, session, sessionPath string, call func(string, string, any, string) map[string]any, wait func(func() bool), start func()) {
	t.Helper()
	// An explicit stop must consume the terminal Runner receipt without waking
	// the cancelled turn, so that the now-idle sandbox can actually release.
	start()
	wait(func() bool {
		var running bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT FROM manager_sessions s JOIN manager_turns t ON t.session_id=s.id
 JOIN manager_inputs i ON i.id=t.input_id WHERE s.id=$1 AND i.text='BASH-CANCEL' AND t.status='completed' AND s.background_process_count=1)`, session).Scan(&running)
		return err == nil && running
	})
	call("POST", sessionPath+"/stop", map[string]any{}, "")
	wait(func() bool {
		var settled bool
		err := db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT FROM manager_sessions s
 JOIN manager_process_completions p ON p.session_id=s.id JOIN manager_turns t ON t.id=p.origin_turn_id
 JOIN manager_inputs i ON i.id=t.input_id WHERE s.id=$1 AND i.text='BASH-CANCEL' AND s.engine_id IS NULL
 AND s.stop_revision=s.applied_stop_revision AND s.background_process_count=0 AND p.reply_origin_input_id IS NULL
 AND NOT EXISTS(SELECT FROM manager_inputs wake WHERE wake.session_id=s.id AND wake.process_completion_id=p.process_id))`, session).Scan(&settled)
		return err == nil && settled
	})
}
