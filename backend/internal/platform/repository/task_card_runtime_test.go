package repository

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

var cardFieldID = regexp.MustCompile(`"task_id"\s*:\s*"([0-9a-f-]{36})"`)
var selectedFileID = regexp.MustCompile(`"selected_artifact_id"\s*:\s*"([0-9a-f-]{36})"`)
var childFieldID = regexp.MustCompile(`"sub_session_id"\s*:\s*"([0-9a-f-]{36})"`)
var pinnedPath = regexp.MustCompile(`inputs/task-artifacts/[0-9a-f-]{36}/[0-9a-f-]{36}\.png`)

func receiptID(b runtimeRequest, field *regexp.Regexp) string {
	for i := len(b.Messages) - 1; i >= 0 && b.Messages[i].Role != "user"; i-- {
		if b.Messages[i].Role == "tool" {
			text := strings.ReplaceAll(fmt.Sprint(b.Messages[i].Content), `\"`, `"`)
			if m := field.FindStringSubmatch(text); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// Script the same two model decisions a private chat makes for a new background job.
func fixtureHandoff(t *testing.T, w http.ResponseWriter, b runtimeRequest, title, instruction string, files map[string]any) {
	t.Helper()
	if b.Messages[len(b.Messages)-1].Role == "user" {
		humanToolStream(t, w, []string{"mcp__task_cards__task_card_create"}, []any{map[string]string{"title": title, "goal": instruction, "request_key": "handoff"}})
		return
	}
	if receiptID(b, childFieldID) != "" {
		humanTextStream(t, w, "已安排后台处理")
		return
	}
	id := receiptID(b, cardFieldID)
	last := fmt.Sprint(b.Messages[len(b.Messages)-1].Content)
	if id == "" || strings.Contains(last, `"error"`) {
		t.Errorf("background handoff lacked a valid receipt: %.500s", last)
		humanTextStream(t, w, "交接失败")
		return
	}
	args := map[string]any{"task_id": id, "instructions": instruction}
	for k, v := range files {
		args[k] = v
	}
	humanToolStream(t, w, []string{"mcp__task_delegation__task_card_start_sub_session"}, []any{args})
}

// Exercise the native model/tool protocol while keeping business decisions reproducible.
func cardRuntimeReply(t *testing.T, w http.ResponseWriter, body runtimeRequest) bool {
	var user string
	var results []string
	for _, m := range body.Messages {
		if m.Role == "user" {
			user = fmt.Sprint(m.Content)
			results = nil
		}
		if m.Role == "tool" {
			results = append(results, fmt.Sprint(m.Content))
		}
	}
	// Only the current request drives actions, since history retains prior markers.
	stages := []string{"CARD-FILE", "CARD-BEGIN", "CARD-HANDOFF", "CARD-WORK", "CARD-AMEND", "CARD-DELIVER", "CARD-REVISE", "CARD-RENDER", "CARD-INSPECT"}
	stage := ""
	plain := strings.ReplaceAll(user, `\"`, `"`)
	for _, s := range stages {
		if strings.Contains(plain, s) {
			stage = s
		}
	}
	if stage == "" {
		return false
	}
	if strings.Contains(user, "本轮任务回报") || strings.Contains(user, "平台的主动任务回报") {
		humanTextStream(t, w, "已收到任务回报。")
		return true
	}
	call := func(tool string, args any) { humanToolStream(t, w, []string{"mcp__" + tool}, []any{args}) }
	write := func() { humanTextStream(t, w, "任务卡已更新。") }
	id := ""
	source := plain + " " + strings.ReplaceAll(strings.Join(results, " "), `\"`, `"`)
	if m := cardFieldID.FindStringSubmatch(source); m != nil {
		id = m[1]
	}
	path := generatedPath.FindString(source)
	step := func(version, status, summary string) {
		args := map[string]any{"base_plan_version": version, "summary": summary, "steps": []map[string]string{{"id": "source", "label": "核对原图", "status": "done"}, {"id": "export", "label": "导出海报", "status": status}}}
		if reportToolCatalog(body)["mcp__task_delegation__task_card_start_sub_session"] != "" {
			args["task_id"] = id
		}
		call("task_progress__task_card_update_progress", args)
	}
	appendTask := func(instruction string) {
		if id == "" || !childFieldID.MatchString(source) {
			t.Error("focused task lost its card/execution binding")
			write()
			return
		}
		call("task_cards__task_card_supplement", map[string]string{"task_id": id, "changes": instruction})
	}
	n := len(results)
	if n > 0 && strings.Contains(results[n-1], `"error"`) {
		humanTextStream(t, w, "工具调用失败。")
		t.Errorf("card flow %s tool %d: %.400s", stage, n, results[n-1])
		return true
	}
	switch stage {
	case "CARD-FILE":
		switch n {
		case 0:
			match := selectedFileID.FindStringSubmatch(plain)
			if match == nil {
				t.Error("direct file lost its selection")
				write()
				break
			}
			call("task_cards__file_materialize", map[string]any{"file": map[string]string{"kind": "artifact", "id": match[1]}})
		case 1:
			call("task_delegation__reply_with_files", map[string]any{"files": []map[string]string{{"kind": "project_file", "path": pinnedPath.FindString(results[0])}}})
		default:
			humanTextStream(t, w, "已取回选定版本。")
		}
	case "CARD-BEGIN":
		switch n {
		case 0:
			call("task_cards__task_card_create", map[string]any{"goal": "交付一张海报，供用户验收。", "title": "海报交付", "request_key": "poster", "deliverables": []map[string]string{{"media_type": "image/png", "criteria": "图像可读"}}, "needs_acceptance": true})
		case 1:
			step("0", "pending", "原图已经核对")
		case 2:
			call("artifacts__save_artifact_to_task_card", map[string]string{"task_id": id, "path": path})
		default:
			write()
		}
	case "CARD-HANDOFF":
		if n == 0 {
			call("task_delegation__task_card_start_sub_session", map[string]string{"task_id": id, "instructions": "CARD-WORK 接着办理，核对原图已完成，等我补充导出要求。"})
		} else {
			write()
		}
	case "CARD-INSPECT":
		if n == 0 {
			call("task_cards__task_card_get", map[string]string{"task_id": id})
		} else {
			status := strings.ReplaceAll(results[0], `\"`, `"`)
			if !childFieldID.MatchString(status) || !strings.Contains(status, `"background":true`) {
				t.Errorf("card query lost observed execution status: %.400s", status)
			}
			humanTextStream(t, w, "已核对后台工具活动。")
		}
	case "CARD-WORK":
		if n == 0 {
			if reportToolCatalog(body)["mcp__builtin__bash_start"] == "" {
				t.Error("card worker did not receive bash_start")
			}
			call("builtin__bash_start", map[string]any{"command": "printf card-browser-worked", "yield_time_ms": 1000})
		} else {
			if !strings.Contains(results[0], "card-browser-worked") {
				t.Errorf("card worker shell result missing: %.400s", results[0])
			}
			write()
		}
	case "CARD-AMEND":
		if n == 0 {
			appendTask("CARD-DELIVER 按已发布的原图交付本版。")
		} else {
			write()
		}
	case "CARD-DELIVER":
		switch n {
		case 0:
			step("1", "done", "已核对本版交付")
		case 1:
			call("task_cards__task_card_submit_result", map[string]string{"result": "原图已发布，可验收。"})
		default:
			write()
		}
	case "CARD-REVISE":
		if n == 0 {
			appendTask("CARD-RENDER 从我选中的固定原图额外导出 JPEG，保留 PNG。")
		} else {
			write()
		}
	case "CARD-RENDER":
		match := selectedFileID.FindStringSubmatch(plain)
		if len(match) < 2 {
			t.Error("revision lost the selected immutable file")
			write()
			return true
		}
		switch n {
		case 0:
			call("task_cards__file_materialize", map[string]any{"file": map[string]string{"kind": "artifact", "id": match[1]}})
		case 1:
			p := pinnedPath.FindString(results[0])
			if p == "" {
				t.Error("immutable copy missing")
				write()
				break
			}
			call("builtin__bash_start", map[string]any{"command": "ffmpeg -loglevel error -y -i " + p + " -frames:v 1 outputs/poster-revised.jpg", "yield_time_ms": 20000})
		case 2:
			call("task_cards__save_artifact_to_task_card", map[string]string{"path": "outputs/poster-revised.jpg"})
		case 3:
			call("task_cards__save_artifact_to_task_card", map[string]string{"path": pinnedPath.FindString(results[0])})
		case 4:
			step("0", "done", "已导出第二版")
		case 5:
			call("task_cards__task_card_submit_result", map[string]string{"result": "第二版 PNG 和 JPEG 已发布。"})
		default:
			write()
		}
	}
	return true
}

func verifyTaskCardBrowser(t *testing.T, db *sql.DB, server, token, workspace, agent string) {
	script := os.Getenv("KIKO_TEST_TASK_CARD_BROWSER")
	if script == "" {
		return
	}
	var path, conv string
	err := db.QueryRow(`SELECT a.path,s.conversation_id FROM manager_task_artifacts a JOIN manager_turns t ON t.id=a.turn_id JOIN manager_sessions s ON s.id=t.session_id WHERE s.mode='chat' AND s.agent_id=$1 ORDER BY a.created_at DESC LIMIT 1`, agent).Scan(&path, &conv)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", script, server, workspace, agent, path)
	cmd.Stdin = strings.NewReader(token)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("task card browser: %v %.1800s", err, output)
	}
	var tasks, sessions, editions, anchors int
	err = db.QueryRow(`SELECT count(*),(SELECT count(*) FROM manager_sessions WHERE conversation_id=$1 AND mode='task'),(SELECT count(*) FROM manager_task_card_editions e JOIN manager_tasks k ON k.id=e.task_id WHERE k.conversation_id=$1),(SELECT count(*) FROM manager_session_events e JOIN manager_sessions s ON s.id=e.session_id WHERE s.conversation_id=$1 AND e.event->>'type'='task.card_created') FROM manager_tasks WHERE conversation_id=$1`, conv).Scan(&tasks, &sessions, &editions, &anchors)
	if err != nil || tasks != 1 || sessions != 1 || editions != 2 || anchors != 1 {
		t.Fatalf("tasks=%d sessions=%d editions=%d anchors=%d err=%v", tasks, sessions, editions, anchors, err)
	}
	t.Log("已通过真实浏览器操作完成主聊建卡、后台接手、补充、验收、指定旧稿修订和两种文件下载。")
}
