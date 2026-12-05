package repository

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Both fixtures repeat the model's tool call. Verify the actual chat, charge,
// immutable artifact and user-facing project download against the same bytes.
func verifyChatGeneration(t *testing.T, call func(string, string, any, string) map[string]any, db *sql.DB, workspace, agent, media, server, token string, calls func() int32, reconcile func() error) {
	t.Helper()
	before := calls()
	base := "/api/v1/workspaces/" + workspace
	conv := call("POST", base+"/conversations/web-direct", map[string]any{"agent_id": agent}, "")["id"].(string)
	var chat string
	var browserDone chan error
	if script := os.Getenv("KIKO_TEST_CHAT_GENERATION_BROWSER"); script != "" {
		cmd := exec.CommandContext(t.Context(), "node", script, server, workspace, agent, media)
		cmd.Stdin = strings.NewReader(token)
		browserDone = make(chan error, 1)
		go func() {
			out, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("workbench: %w %.1500s", err, out)
			}
			browserDone <- err
		}()
		deadline := time.Now().Add(60 * time.Second)
		for {
			err := db.QueryRow("SELECT id FROM manager_sessions WHERE conversation_id=$1 AND mode='chat'", conv).Scan(&chat)
			if err == nil {
				break
			}
			if !errors.Is(err, sql.ErrNoRows) || time.Now().After(deadline) {
				t.Fatal("browser input was not accepted", err)
			}
			select {
			case err := <-browserDone:
				t.Fatalf("browser exited before input: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
		}
	} else {
		chat = call("POST", base+"/sessions", map[string]any{"conversation_id": conv, "mode": "chat", "input": map[string]string{"text": "请在这个对话里生成并交付 " + media}}, "direct-"+media)["id"].(string)
	}
	query := `SELECT f.path,f.version FROM manager_task_artifacts f JOIN manager_turns t ON t.id=f.turn_id
 WHERE t.session_id=$1 AND t.status='completed'`
	deadline := time.Now().Add(70 * time.Second)
	var p, digest string
	for {
		if reconcile != nil {
			if err := reconcile(); err != nil {
				t.Fatal(err)
			}
		}
		err := db.QueryRow(query, chat).Scan(&p, &digest)
		if err == nil {
			break
		}
		if !errors.Is(err, sql.ErrNoRows) || time.Now().After(deadline) {
			t.Fatalf("%s chat %s missing completed artifact: %v", media, chat, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	var tasks, charges int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM manager_tasks WHERE conversation_id=$1),
	(SELECT count(*) FROM platform_credit_ledger l WHERE l.image_generation_id IN (SELECT id FROM platform_image_generations WHERE session_id=$2 AND task_id IS NULL)
	OR l.video_generation_id IN (SELECT id FROM platform_video_generations WHERE session_id=$2 AND task_id IS NULL))`, conv, chat).Scan(&tasks, &charges); err != nil {
		t.Fatal(err)
	}
	if tasks != 0 || charges != 1 || calls() != before+1 {
		t.Fatalf("chat %s tasks=%d charges=%d supplier posts=%d", media, tasks, charges, calls()-before)
	}
	if reconcile != nil {
		if err := reconcile(); err != nil {
			t.Fatal(err)
		}
		var notices int
		if err := db.QueryRow(`SELECT count(*) FROM manager_session_events e JOIN platform_video_generations g ON g.session_id=e.session_id
 WHERE g.session_id=$1 AND g.notified AND e.event->>'type'='agent.message' AND e.event->>'message_id'=g.id::text`, chat).Scan(&notices); err != nil || notices != 1 {
			t.Fatalf("video completion notices=%d err=%v", notices, err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server+base+"/conversations/"+conv+"/files/content?"+url.Values{"path": []string{p}}.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("chat %s download %s: HTTP %d: %.400s", media, p, res.StatusCode, data)
	}
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		t.Fatalf("chat %s project download status=%d bytes=%d err=%v", media, res.StatusCode, len(data), err)
	}
	if browserDone != nil {
		if err := <-browserDone; err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("chat %s: zero tasks, one supplier submission, one charge, downloaded %d bytes", media, len(data))
}
