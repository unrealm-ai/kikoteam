package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The supplier finishes only when the fixture advances the production reconciler.
func cardVideoReply(t *testing.T, w http.ResponseWriter, b runtimeRequest) bool {
	var user string
	var results []string
	for _, m := range b.Messages {
		if m.Role == "user" {
			user = fmt.Sprint(m.Content)
			results = nil
		}
		if m.Role == "tool" {
			results = append(results, fmt.Sprint(m.Content))
		}
	}
	if strings.Contains(user, "[系统消息] 任务回告") {
		humanTextStream(t, w, "已收到成片进度。")
		return true
	}
	if !strings.Contains(user, "CLIP-") {
		return false
	}
	src := strings.ReplaceAll(user+strings.Join(results, " "), `\"`, `"`)
	id := ""
	if match := cardFieldID.FindStringSubmatch(src); match != nil {
		id = match[1]
	}
	call := func(name string, args any) { humanToolStream(t, w, []string{"mcp__" + name}, []any{args}) }
	text := func() { humanTextStream(t, w, "本轮进度已记录。") }
	n := len(results)
	switch {
	case strings.Contains(user, "CLIP-REVISION"):
		if n == 0 {
			call("task_cards__task_card_supplement", map[string]any{"task_id": id, "changes": "另做第二版短片"})
		} else {
			text()
		}
	case strings.Contains(user, "视频生成已完成") && strings.Contains(user, "CLIP-ADOPT"):
		if n == 0 {
			call("task_cards__task_card_submit_result", map[string]string{"task_id": id, "result": "后台已核对原生成请求交付的成片。"})
		} else {
			text()
		}
	case strings.Contains(user, "CLIP-WORK"):
		text()
	default:
		adopt := strings.Contains(user, "CLIP-ADOPT")
		title := "异步旧稿"
		if adopt {
			title = "后台核验成片"
		}
		switch n {
		case 0:
			call("task_cards__task_card_create", map[string]any{"request_key": "clip", "title": title, "goal": user, "deliverables": []map[string]string{{"media_type": "video/mp4"}}})
		case 1:
			call("video_generation__generate_video", map[string]any{"task_id": id, "prompt": "A blue teacup on a plain table.", "aspect_ratio": "landscape", "seconds": 1, "request_key": "clip-v1"})
		case 2:
			if adopt {
				call("task_delegation__task_card_start_sub_session", map[string]string{"task_id": id, "instructions": "CLIP-WORK 等待主聊已提交的成片再核验。"})
			} else {
				call("task_cards__task_card_submit_result", map[string]string{"task_id": id, "result": "等待本版成片。"})
			}
		default:
			text()
		}
	}
	return true
}

func verifyCardVideo(t *testing.T, call func(string, string, any, string) map[string]any, f *videoRuntimeFixture, w, agent string) {
	t.Helper()
	db := f.service.DB
	base := "/api/v1/workspaces/" + w
	var chat string
	if err := db.QueryRow("SELECT s.id FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id WHERE s.agent_id=$1 AND s.mode='chat' AND c.web_user_id IS NOT NULL", agent).Scan(&chat); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		conversation := call("POST", base+"/conversations/web-direct", map[string]any{"agent_id": agent}, "")["id"].(string)
		chat = call("POST", base+"/sessions", map[string]any{"conversation_id": conversation, "mode": "chat"}, "card-video-chat")["id"].(string)
	}
	send := func(marker, id string) {
		body := map[string]any{"text": marker, "delivery_mode": "queue"}
		if id != "" {
			body["focus"] = map[string]string{"task_id": id}
		}
		call("POST", base+"/sessions/"+chat+"/inputs", body, marker)
	}
	wait := func(label string, reconcile bool, check func() bool) {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for {
			if reconcile {
				if err := f.service.Reconcile(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if check() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out: " + label)
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	exists := func(query string, args ...any) bool {
		var yes bool
		if err := db.QueryRow(query, args...).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	send("CLIP-TRACK", "")
	var id string
	wait("原版等待成片", false, func() bool {
		return db.QueryRow("SELECT k.id FROM manager_tasks k JOIN manager_task_card_editions e ON k.id=e.task_id WHERE k.source_chat_session_id=$1 AND e.state='awaiting_files'", chat).Scan(&id) == nil
	})
	send("CLIP-REVISION", id)
	wait("新版已开工", false, func() bool {
		return exists("SELECT EXISTS(SELECT FROM manager_tasks WHERE id=$1 AND card_edition=2)", id)
	})
	wait("旧成片归入第一版", true, func() bool {
		return exists("SELECT EXISTS(SELECT FROM manager_task_card_artifacts WHERE task_id=$1 AND edition=1)", id)
	})
	if exists("SELECT EXISTS(SELECT FROM manager_task_card_artifacts WHERE task_id=$1 AND edition=2)", id) || !exists("SELECT EXISTS(SELECT FROM manager_task_card_editions WHERE task_id=$1 AND edition=2 AND state='working')", id) {
		t.Fatal("late callback changed current delivery")
	}
	send("CLIP-ADOPT", "")
	var adopted string
	wait("收到同一任务的后台会话", false, func() bool {
		return db.QueryRow("SELECT k.id FROM manager_tasks k JOIN manager_sessions s ON s.task_id=k.id WHERE k.card_title='后台核验成片'").Scan(&adopted) == nil
	})
	wait("后台接手原生成回调", true, func() bool {
		return exists("SELECT EXISTS(SELECT FROM manager_task_card_editions WHERE task_id=$1 AND state='delivered')", adopted)
	})
	var jobs, charges, resumes int
	if err := db.QueryRow(`SELECT count(*),count(*) FILTER(WHERE billing_status='settled'),(SELECT count(*) FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE s.task_id=$1 AND i.video_generation_id IS NOT NULL) FROM platform_video_generations WHERE card_task_id=$1`, adopted).Scan(&jobs, &charges, &resumes); err != nil || jobs != 1 || charges != 1 || resumes != 1 {
		t.Fatalf("generation requests=%d settled=%d continuations=%d err=%v", jobs, charges, resumes, err)
	}
	t.Log("第一版视频迟到后仍在第一版；另一项任务的原生成请求在交接后只结算一次，后台收到了同一次生成的完成通知。")
}
