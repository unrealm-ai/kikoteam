package repository

import (
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
)

func TestExplicitPriorChatArtifactResend(t *testing.T) {
	for _, provider := range []string{"dingtalk", "feishu"} {
		t.Run(provider, func(t *testing.T) {
			db, m, store, w, _, _, binding := channelManagerFixture(t)
			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			assets, err := skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
			must(err)
			store.WorkAssets = assets
			engine := manager.NewID()
			must(store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "artifact-resend-test", Endpoint: "http://127.0.0.1:9100", Capacity: 16}))
			if provider == "dingtalk" {
				reviewExec(t, db, `UPDATE platform_channel_bindings SET provider='dingtalk',app_id='bot',external_tenant_id='',bot_open_id='' WHERE id=$1`, binding)
			}
			type source struct {
				box, session, input, turn string
				scope                     manager.DelegationScope
			}
			start := func(sender, event, topic string, at int64) source {
				t.Helper()
				v := inboundFixture(binding, event, sender)
				v.CreatedAtMS = at
				if provider == "dingtalk" {
					v.BotID, v.SenderIDType, v.SenderTenant = "bot", "user_id", v.ExternalTenantID
				} else {
					v.ChatType, v.ExternalChatID, v.ThreadID, v.BotMentioned = "group", "same-parent", topic, true
				}
				box, err := store.ReceiveChannel(ctx, v)
				must(err)
				must(store.ProcessChannelInbox(ctx, m))
				x := source{box: box.ID}
				must(db.QueryRow(`SELECT n.input_id,i.session_id FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, x.box).Scan(&x.input, &x.session))
				id := manager.DelegationIdentity{SessionID: x.session, EngineID: engine, AssignmentID: manager.NewID(), Generation: 1, InputID: x.input}
				x.turn = reviewStartTurn(t, db, w, x.session, x.input, id.AssignmentID, id.Generation)
				reviewExec(t, db, `UPDATE manager_sessions SET engine_id=$2,assignment_id=$3,generation=1 WHERE id=$1`, x.session, engine, id.AssignmentID)
				x.scope, err = store.DelegationSource(ctx, id)
				must(err)
				return x
			}
			const originalBytes = "frozen-previous-round-bytes"
			version, err := assets.PutWorkFile(ctx, w, []byte(originalBytes))
			must(err)
			original := start("alice", "make", "topic-a", 1000)
			file := manager.FileRef{Kind: manager.FileArtifact, ID: manager.NewID()}
			reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
 VALUES($1,$2,'movie.mp4','movie.mp4','video/mp4',$3,$4)`, file.ID, original.turn, version, len(originalBytes))
			reviewFinishTurn(t, db, original.session, original.input, original.turn)

			other := start("bob", "foreign", "topic-a", 2000)
			if provider == "feishu" && other.session != original.session {
				t.Fatal("same-group cross-principal fixture does not share its original chat")
			}
			_, err = store.AttachReplyFiles(ctx, other.scope, []manager.FileRef{file})
			assertChannelError(t, err, "artifact_forbidden")
			reviewFinishTurn(t, db, other.session, other.input, other.turn)
			if provider == "feishu" {
				topic := start("alice", "foreign-topic", "topic-b", 3000)
				if topic.session == original.session {
					t.Fatal("different topics unexpectedly share a chat")
				}
				_, err = store.AttachReplyFiles(ctx, topic.scope, []manager.FileRef{file})
				assertChannelError(t, err, "artifact_forbidden")
				reviewFinishTurn(t, db, topic.session, topic.input, topic.turn)
			}

			resend := start("alice", "resend", "topic-a", 4000)
			if resend.session != original.session || resend.scope.ActorID != original.scope.ActorID {
				t.Fatal("resend fixture changed chat or actor")
			}
			reportScope := resend.scope
			reportScope.ReportOnly = true
			_, err = store.AttachReplyFiles(ctx, reportScope, []manager.FileRef{file})
			assertChannelError(t, err, "artifact_forbidden")
			_, err = store.SelectArtifacts(ctx, resend.scope, []string{file.ID})
			assertChannelError(t, err, "artifact_forbidden")
			reviewExec(t, db, `UPDATE manager_channel_inbox SET status='rejected' WHERE id=$1`, original.box)
			_, err = store.AttachReplyFiles(ctx, resend.scope, []manager.FileRef{file})
			assertChannelError(t, err, "artifact_forbidden")
			reviewExec(t, db, `UPDATE manager_channel_inbox SET status='accepted' WHERE id=$1`, original.box)
			if provider == "feishu" {
				// A historical artifact only records the source turn, not the input
				// that published it. A turn containing two actors has no safe owner.
				reviewExec(t, db, `UPDATE manager_inputs SET turn_id=$2 WHERE id=$1`, other.input, original.turn)
				_, err = store.AttachReplyFiles(ctx, resend.scope, []manager.FileRef{file})
				assertChannelError(t, err, "artifact_forbidden")
				reviewExec(t, db, `UPDATE manager_inputs SET turn_id=$2 WHERE id=$1`, other.input, other.turn)
			}
			for range 2 {
				value, err := store.AttachReplyFiles(ctx, resend.scope, []manager.FileRef{file})
				must(err)
				receipt := value.(map[string]any)
				if receipt["status"] != "queued_for_reply" || receipt["files"].([]manager.FileRef)[0] != file {
					t.Fatal("retry changed artifact", value)
				}
			}
			var count int
			must(db.QueryRow(`SELECT count(*) FROM manager_task_artifacts WHERE version=$1`, version).Scan(&count))
			if count != 1 {
				t.Fatal("resend published a new artifact")
			}
			reviewFinishTurn(t, db, resend.session, resend.input, resend.turn)
			must(store.MaterializeChannelReplies(ctx))
			must(store.MaterializeChannelReplies(ctx))
			must(db.QueryRow(`SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1 AND artifact_id=$2`, resend.box, file.ID).Scan(&count))
			if count != 1 {
				t.Fatalf("expected one delivery to current request, got %d", count)
			}
			rows, err := store.ClaimChannelDeliveries(ctx, 50, true, true)
			must(err)
			for _, delivery := range rows {
				if delivery.ArtifactID != file.ID {
					continue
				}
				authorized, err := store.AuthorizeChannelDelivery(ctx, delivery.ID, delivery.LeaseToken)
				must(err)
				frozen, data, err := store.ReadDeliveryArtifact(ctx, authorized.ID, authorized.LeaseToken, true)
				must(err)
				if frozen.ID != file.ID || string(data) != originalBytes || authorized.ReplyToMessageID != "resend" {
					t.Fatal("wrong immutable file or destination")
				}
				return
			}
			t.Fatal("resend was not available to the channel worker", rows)
		})
	}
}
