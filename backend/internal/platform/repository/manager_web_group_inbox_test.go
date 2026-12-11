package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type webGroupQueueFixture struct {
	db                       *sql.DB
	store                    *managerrepo.Store
	mux                      *http.ServeMux
	ws, actor, agent, cookie string
}

func webGroupQueueTest(t *testing.T) webGroupQueueFixture {
	t.Helper()
	db, m, mux, ws, actor, agent, cookie := managerFixture(t)
	if _, err := db.Exec(`UPDATE platform_agents SET usage_config='{"access":{"mode":"all","allow":[],"deny":[]},"trigger":{"mention":true,"keywords":[],"regexes":[]},"history":{"enabled":false,"limit":0,"channels":["web"]}}' WHERE id=$1`, agent); err != nil {
		t.Fatal(err)
	}
	return webGroupQueueFixture{db, m.Store.(*managerrepo.Store), mux, ws, actor, agent, cookie}
}

func (f webGroupQueueFixture) group(t *testing.T) string {
	t.Helper()
	id := manager.NewID()
	for _, statement := range []string{
		`INSERT INTO platform_web_groups(id,workspace_id,created_by,title) VALUES($1,$2,$3,'Group')`,
		`INSERT INTO platform_web_group_members(group_id,workspace_id,user_id,role,status) VALUES($1,$2,$3,'owner','active')`,
	} {
		if _, err := f.db.Exec(statement, id, f.ws, f.actor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.Exec(`INSERT INTO platform_web_group_agents(group_id,workspace_id,agent_id,status) VALUES($1,$2,$3,'active')`, id, f.ws, f.agent); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f webGroupQueueFixture) post(t *testing.T, group, text string) manager.WebGroupMessage {
	t.Helper()
	body, err := json.Marshal(manager.WebGroupPost{Text: text, MentionAgentIDs: []string{f.agent}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/"+f.ws+"/web-groups/"+group+"/messages", bytes.NewReader(body))
	r.Header.Set("Cookie", f.cookie)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("X-CSRF-Protection", "1")
	r.Header.Set("Idempotency-Key", manager.NewID())
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("post Web group message: status=%d body=%s", w.Code, w.Body.String())
	}
	var res struct {
		Message manager.WebGroupMessage `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Message.ID == "" {
		t.Fatalf("post result: %s (%v)", w.Body.String(), err)
	}
	return res.Message
}

func (f webGroupQueueFixture) next(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.store.ProcessWebGroupInbox(ctx); err != nil {
		t.Fatal(err)
	}
}

func (f webGroupQueueFixture) want(t *testing.T, message, expected string) {
	t.Helper()
	var status string
	if err := f.db.QueryRow(`SELECT status FROM manager_web_group_inbox WHERE message_id=$1 AND agent_id=$2`, message, f.agent).Scan(&status); err != nil || status != expected {
		t.Fatalf("inbox %s status=%q, want %q, err=%v", message, status, expected, err)
	}
}

func (f webGroupQueueFixture) setTimes(t *testing.T, olderMessage, newerMessage string) {
	t.Helper()
	if _, err := f.db.Exec(`UPDATE manager_web_group_messages SET created_at=CASE WHEN id=$1 THEN now()-interval '1 hour' ELSE now()-interval '1 minute' END WHERE id IN ($1,$2)`, olderMessage, newerMessage); err != nil {
		t.Fatal(err)
	}
}

func (f webGroupQueueFixture) session(t *testing.T, message string) string {
	t.Helper()
	var session string
	if err := f.db.QueryRow(`SELECT i.session_id FROM manager_web_group_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.message_id=$1`, message).Scan(&session); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestWebGroupInboxFullLaneDoesNotDelayOtherGroups(t *testing.T) {
	f := webGroupQueueTest(t)
	first, second := f.group(t), f.group(t)
	seed := f.post(t, first, "establish group chat session")
	f.next(t)
	session := f.session(t, seed.ID)
	if _, err := f.db.Exec(`INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text)
 SELECT gen_random_uuid(),i.workspace_id,i.session_id,i.submitted_by,i.admission_epoch,n,'queued fixture'
 FROM manager_inputs i CROSS JOIN generate_series(2,100) n WHERE i.session_id=$1 AND i.seq=1`, session); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE manager_sessions SET last_input_seq=100 WHERE id=$1`, session); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO manager_web_group_streams(group_id,last_seq) VALUES($1,500)`, second); err != nil {
		t.Fatal(err)
	}
	blockedHead := f.post(t, first, "first waiting")
	blockedNext := f.post(t, first, "second waiting")
	healthy := f.post(t, second, "unrelated group")
	f.setTimes(t, blockedHead.ID, healthy.ID)
	f.next(t)
	f.want(t, blockedHead.ID, "pending")
	f.want(t, blockedNext.ID, "pending")
	f.want(t, healthy.ID, "accepted")
	if _, err := f.db.Exec(`UPDATE manager_inputs SET status='canceled' WHERE session_id=$1 AND seq=2`, session); err != nil {
		t.Fatal(err)
	}
	f.next(t)
	f.want(t, blockedHead.ID, "accepted")
	f.want(t, blockedNext.ID, "pending")
	// A full queue must not prevent rejecting a request from a stale member epoch.
	if _, err := f.db.Exec(`UPDATE platform_web_group_members SET admission_epoch=admission_epoch+1 WHERE group_id=$1 AND user_id=$2`, first, f.actor); err != nil {
		t.Fatal(err)
	}
	f.next(t)
	f.want(t, blockedNext.ID, "rejected")
}

func TestWebGroupInboxOrdersLaneHeadsByAge(t *testing.T) {
	f := webGroupQueueTest(t)
	first, second, third := f.group(t), f.group(t), f.group(t)
	if _, err := f.db.Exec(`INSERT INTO manager_web_group_streams(group_id,last_seq) VALUES($1,500)`, first); err != nil {
		t.Fatal(err)
	}
	oldHead := f.post(t, first, "old head with high local sequence")
	sameLane := f.post(t, first, "higher sequence in the same group")
	newHead := f.post(t, second, "new head with low local sequence")
	tiedHead := f.post(t, third, "another head with the same enqueue time")
	f.setTimes(t, oldHead.ID, newHead.ID)
	if _, err := f.db.Exec(`UPDATE manager_web_group_messages SET created_at=(SELECT created_at FROM manager_web_group_messages WHERE id=$1) WHERE id=$2`, newHead.ID, tiedHead.ID); err != nil {
		t.Fatal(err)
	}
	var tieWinner string
	if err := f.db.QueryRow(`SELECT message_id FROM manager_web_group_inbox WHERE message_id IN ($1,$2) ORDER BY id LIMIT 1`, newHead.ID, tiedHead.ID).Scan(&tieWinner); err != nil {
		t.Fatal(err)
	}
	tieLoser := tiedHead.ID
	if tieWinner == tiedHead.ID {
		tieLoser = newHead.ID
	}
	// Even if the wall clock moves back, same-lane order is set by sequence.
	if _, err := f.db.Exec(`UPDATE manager_web_group_messages SET created_at=now()-interval '2 hours' WHERE id=$1`, sameLane.ID); err != nil {
		t.Fatal(err)
	}
	if oldHead.Seq <= newHead.Seq || sameLane.Seq != oldHead.Seq+1 {
		t.Fatalf("invalid sequence fixture: old=%d same=%d new=%d", oldHead.Seq, sameLane.Seq, newHead.Seq)
	}
	f.next(t)
	f.want(t, oldHead.ID, "accepted")
	f.want(t, sameLane.ID, "pending")
	f.want(t, newHead.ID, "pending")
	f.next(t)
	f.want(t, sameLane.ID, "accepted")
	f.want(t, newHead.ID, "pending")
	f.next(t)
	f.want(t, tieWinner, "accepted")
	f.want(t, tieLoser, "pending")
	f.next(t)
	f.want(t, tieLoser, "accepted")
}

func TestWebGroupInboxLockedHeadDoesNotDelayOtherGroups(t *testing.T) {
	for _, target := range []string{"group", "inbox", "session"} {
		t.Run(target, func(t *testing.T) {
			f := webGroupQueueTest(t)
			first, second := f.group(t), f.group(t)
			seed := f.post(t, first, "establish group chat session")
			f.next(t)
			session := f.session(t, seed.ID)
			head := f.post(t, first, "waiting")
			behind := f.post(t, first, "behind waiting")
			healthy := f.post(t, second, "unrelated group")
			f.setTimes(t, head.ID, healthy.ID)
			tx, err := f.db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
					t.Error(err)
				}
			})
			switch target {
			case "group":
				_, err = tx.Exec(`SELECT id FROM platform_web_groups WHERE id=$1 FOR UPDATE`, first)
			case "inbox":
				_, err = tx.Exec(`SELECT id FROM manager_web_group_inbox WHERE message_id=$1 FOR UPDATE`, head.ID)
			case "session":
				_, err = tx.Exec(`SELECT id FROM manager_sessions WHERE id=$1 FOR UPDATE`, session)
			}
			if err != nil {
				t.Fatal(err)
			}
			f.next(t)
			f.want(t, head.ID, "pending")
			f.want(t, behind.ID, "pending")
			f.want(t, healthy.ID, "accepted")
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			f.next(t)
			f.want(t, head.ID, "accepted")
			f.want(t, behind.ID, "pending")
		})
	}
}
