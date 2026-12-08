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
	case strings.Contains(input, "BASH-SUCCESS") || strings.Contains(input, "BASH-FAIL") || strings.Contains(input, "BASH-SYNC"):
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
		call("mcp__builtin__bash_start", map[string]any{"command": command, "yield_time_ms": wait})
	default:
		humanTextStream(t, w, "Fixture ready.")
	}
}

func verifyRuntimeBashCompletion(t *testing.T, db *sql.DB, session, sessionPath string, call func(string, string, any, string) map[string]any, waitStatus func(string), wait func(func() bool)) {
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
}
