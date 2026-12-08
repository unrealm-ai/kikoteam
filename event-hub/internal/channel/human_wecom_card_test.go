package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func wecomHumanChoice(id, kind string) humanConfirmationQuestion {
	return humanConfirmationQuestion{ID: id, Text: "发布环境", Required: true, AnswerType: kind, Options: []humanConfirmationOption{
		{ID: "staging", Label: "测试环境"}, {ID: "production", Label: "正式环境"},
	}}
}

func TestRenderWecomHumanCard(t *testing.T) {
	decision := &humanConfirmationCard{Title: "批准变更？", Description: "同意后：应用变更\n影响范围：测试集群", DecisionRequired: true}
	single := &humanConfirmationCard{Title: "发布环境", Description: "请选择用于验收的环境", Questions: []humanConfirmationQuestion{wecomHumanChoice("where", "choice")}}
	multi := &humanConfirmationCard{Title: single.Title, Description: single.Description, Questions: []humanConfirmationQuestion{wecomHumanChoice("where", "multi_choice")}}
	selectors := &humanConfirmationCard{Title: "请选择", Questions: []humanConfirmationQuestion{single.Questions[0], wecomHumanChoice("reason", "choice")}}

	out, ok := renderWecomHumanCard(decision, "nonce_A-1")
	if !ok || out["card_type"] != wecomHumanButton || out["task_id"] != "nonce_A-1" || out["sub_title_text"] != decision.Description ||
		!reflect.DeepEqual(out["button_list"], []map[string]any{{"text": "同意", "style": 1, "key": "approve"}, {"text": "拒绝", "style": 2, "key": "reject"}}) {
		t.Fatalf("approval card = %#v", out)
	}
	for _, tc := range []struct {
		card *humanConfirmationCard
		mode int
		key  string
	}{{single, 0, wecomHumanSingleKey}, {multi, 1, wecomHumanMultiKey}} {
		body, ok := renderWecomHumanCard(tc.card, "nonce")
		if !ok || body["card_type"] != wecomHumanVote {
			t.Fatalf("vote card = %#v", body)
		}
		checkbox, ok := body["checkbox"].(map[string]any)
		if !ok || checkbox["question_key"] != "where" || checkbox["mode"] != tc.mode ||
			!reflect.DeepEqual(checkbox["option_list"], []map[string]string{{"id": "staging", "text": "测试环境"}, {"id": "production", "text": "正式环境"}}) ||
			!reflect.DeepEqual(body["submit_button"], map[string]string{"text": "提交答复", "key": tc.key}) {
			t.Fatalf("vote card = %#v", body)
		}
	}
	body, ok := renderWecomHumanCard(selectors, "nonce")
	if !ok || body["card_type"] != wecomHumanDropdown {
		t.Fatalf("dropdown card = %#v", body)
	}
	list, ok := body["select_list"].([]map[string]any)
	if !ok || len(list) != 2 || list[0]["question_key"] != "where" || list[1]["question_key"] != "reason" ||
		list[0]["selected_id"] != wecomHumanChoiceEmpty ||
		!reflect.DeepEqual(list[0]["option_list"], []map[string]string{
			{"id": wecomHumanChoiceEmpty, "text": "请选择"}, {"id": "staging", "text": "测试环境"}, {"id": "production", "text": "正式环境"},
		}) {
		t.Fatalf("dropdown card = %#v", body)
	}
}

func TestRenderWecomHumanCardDeclinesWholeUnsupportedCard(t *testing.T) {
	choice := wecomHumanChoice("one", "choice")
	badOption := wecomHumanChoice("badopt", "choice")
	badOption.Options[0].ID = wecomHumanChoiceEmpty
	longOption := wecomHumanChoice("longopt", "choice")
	longOption.Options[0].Label = strings.Repeat("长", 12)
	longQuestion := wecomHumanChoice("longq", "choice")
	longQuestion.Text = strings.Repeat("长", 14)
	cases := []struct {
		name, title, description string
		decision                 bool
		q                        []humanConfirmationQuestion
	}{
		{name: "no content", title: "问题"},
		{name: "empty title", description: "说明", decision: true},
		{name: "approval with unanswered field", title: "审批", description: "说明", decision: true, q: []humanConfirmationQuestion{choice}},
		{name: "required text field", title: choice.Text, q: []humanConfirmationQuestion{choice, wecomHumanChoice("two", "text")}},
		{name: "optional number field", title: choice.Text, q: []humanConfirmationQuestion{choice, {ID: "two", Text: "请输入数字", AnswerType: "number"}}},
		{name: "unsupported boolean field", title: choice.Text, q: []humanConfirmationQuestion{choice, wecomHumanChoice("two", "boolean")}},
		{name: "mixed multi dropdown", title: choice.Text, q: []humanConfirmationQuestion{choice, wecomHumanChoice("two", "multi_choice")}},
		{name: "duplicate question ID", title: choice.Text, q: []humanConfirmationQuestion{choice, choice}},
		{name: "placeholder collision", title: badOption.Text, q: []humanConfirmationQuestion{badOption}},
		{name: "oversize option label", title: choice.Text, q: []humanConfirmationQuestion{longOption}},
		{name: "oversize dropdown title", title: choice.Text, q: []humanConfirmationQuestion{choice, longQuestion}},
		{name: "long approval details", title: "审批", decision: true, description: strings.Repeat("长", 161)},
		{name: "long choice details", title: choice.Text, description: strings.Repeat("长", 31), q: []humanConfirmationQuestion{choice}},
		{name: "not visible question", title: "请选择", description: "无法看到题目", q: []humanConfirmationQuestion{choice}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			card := &humanConfirmationCard{Title: tc.title, Description: tc.description, DecisionRequired: tc.decision, Questions: tc.q}
			if got, ok := renderWecomHumanCard(card, "nonce"); ok || got != nil {
				t.Fatalf("unsafe partial card rendered: %#v", got)
			}
		})
	}
	if got, ok := renderWecomHumanCard(&humanConfirmationCard{Title: "批准变更？", Description: "说明", DecisionRequired: true}, "nonce ."); ok || got != nil {
		t.Fatalf("unsafe task ID: %#v", got)
	}
}

func makeWecomHumanEvent(t *testing.T, scope string, chat string, bot string, action string) wecomFrame {
	t.Helper()
	f := wecomFrame{Cmd: "aibot_event_callback", Body: json.RawMessage(`{"msgid":"msg","aibotid":"` + bot + `","from":{"userid":"user"},"chatid":"` + chat + `","chattype":"` + scope + `","msgtype":"event","event":{"eventtype":"template_card_event",` + action + `}}`)}
	f.Headers.ReqID = "provider-request"
	if !json.Valid(f.Body) {
		t.Fatalf("invalid test callback: %s", f.Body)
	}
	return f
}

func TestParseWecomHumanCardEvent(t *testing.T) {
	b := Binding{Provider: "wecom"}
	b.Credentials.AppID = "bot"
	base := wecomHumanCardEvent{MessageID: "msg", ChatID: "user", ActorID: "user", TaskID: "nonce"}
	cases := []struct {
		name, wire, cardType, decision string
		want                           []humanCardAnswerItem
	}{
		{"approve", `"task_id":"nonce","event_key":"approve","card_type":"button_interaction"`, wecomHumanButton, "approve", nil},
		{"reject nested", `"template_card_event":{"task_id":"nonce","event_key":"reject"}`, wecomHumanButton, "reject", nil},
		{"single", `"task_id":"nonce","event_key":"kiko_submit_choice","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["production"]}}]}`, wecomHumanVote, "information", []humanCardAnswerItem{{QuestionID: "env", Value: "production"}}},
		{"multi nested", `"template_card_event":{"task_id":"nonce","event_key":"kiko_submit_multi_choice","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["staging","production"]}}]}}`, wecomHumanVote, "information", []humanCardAnswerItem{{QuestionID: "env", OptionIDs: []string{"production", "staging"}}}},
		{"dropdown unselected ignored", `"task_id":"nonce","event_key":"kiko_submit_dropdowns","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["kiko_unselected"]}},{"question_key":"target","option_ids":{"option_id":["staging"]}}]}`, wecomHumanDropdown, "information", []humanCardAnswerItem{{QuestionID: "target", Value: "staging"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseWecomHumanCardEvent(makeWecomHumanEvent(t, "single", "user", "bot", tc.wire), b)
			expected := base
			expected.CardType, expected.Decision, expected.Answers = tc.cardType, tc.decision, tc.want
			if !ok || !reflect.DeepEqual(got, expected) {
				t.Fatalf("callback = %#v, valid=%v, want %#v", got, ok, expected)
			}
		})
	}
	if got, ok := parseWecomHumanCardEvent(makeWecomHumanEvent(t, "", "", "bot", cases[0].wire), b); !ok || got.ChatID != "user" {
		t.Fatalf("provider private callback without chat fields = %#v", got)
	}
}

func TestParseWecomHumanCardEventRejectsInvalidScopeAndShapes(t *testing.T) {
	b := Binding{Provider: "wecom"}
	b.Credentials.AppID = "bot"
	approval := `"task_id":"nonce","event_key":"approve"`
	for _, spec := range [][3]string{{"group", "user", "bot"}, {"single", "wrong-actor", "bot"}, {"single", "user", "other-bot"}, {"", "user", "bot"}} {
		if _, ok := parseWecomHumanCardEvent(makeWecomHumanEvent(t, spec[0], spec[1], spec[2], approval), b); ok {
			t.Fatalf("accepted wrong scope/bot: %#v", spec)
		}
	}
	for _, wire := range []string{
		approval + `,"card_type":"vote_interaction"`,
		approval + `,"template_card_event":{"task_id":"other-nonce","event_key":"approve"}`,
		approval + `,"selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["production"]}}]}`,
		`"task_id":"nonce","event_key":"unknown"`,
		`"task_id":"nonce","event_key":"kiko_submit_choice","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["staging","production"]}}]}`,
		`"task_id":"nonce","event_key":"kiko_submit_multi_choice","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["production","production"]}}]}`,
		`"task_id":"nonce","event_key":"kiko_submit_dropdowns","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["staging"]}},{"question_key":"env","option_ids":{"option_id":["production"]}}]}`,
		`"task_id":"nonce","event_key":"kiko_submit_dropdowns","selected_items":{"selected_item":[{"question_key":"env","option_ids":{"option_id":["kiko_unselected"]}},{"question_key":"target","option_ids":{"option_id":["kiko_unselected"]}}]}`,
	} {
		if got, ok := parseWecomHumanCardEvent(makeWecomHumanEvent(t, "single", "user", "bot", wire), b); ok {
			t.Fatalf("accepted invalid wire %s as %#v", wire, got)
		}
	}
	f := makeWecomHumanEvent(t, "single", "", "bot", approval)
	f.Headers.ReqID = ""
	if got, ok := parseWecomHumanCardEvent(f, b); ok {
		t.Fatalf("accepted event missing provider req_id as %#v", got)
	}
}

func TestRenderWecomHumanCardUpdate(t *testing.T) {
	for _, tc := range [][3]string{{"approve", "已同意", "已经同意，无需再次提交。"}, {"reject", "已拒绝", "已经拒绝，无需再次提交。"}, {"information", "已提交", "已经提交，无需再次提交。"}, {"cancelled", "已作废", "已经作废，无需再次提交。"}, {"replaced", "已作废", "此确认单已作废，请查看新确认单。"}} {
		got, ok := renderWecomHumanCardUpdate("nonce", "actor", tc[0])
		exp := map[string]any{
			"response_type": "update_template_card",
			"userids":       []string{"actor"},
			"template_card": map[string]any{
				"card_type":   "text_notice",
				"task_id":     "nonce",
				"card_action": map[string]any{"type": 1, "url": "https://work.weixin.qq.com/"},
				"main_title":  map[string]string{"title": tc[1], "desc": tc[2]},
			},
		}
		if !ok || !reflect.DeepEqual(got, exp) {
			t.Fatalf("update = %#v, valid=%v", got, ok)
		}
	}
	if got, ok := renderWecomHumanCardUpdate("nonce", "actor", "needs_more"); ok || got != nil {
		t.Fatalf("nonterminal response rendered: %#v", got)
	}
}

func TestWecomLateOldCardClickRefreshesTerminalState(t *testing.T) {
	for state, text := range map[string]string{"approved": "已经同意，无需再次提交。", "replaced": "此确认单已作废，请查看新确认单。"} {
		t.Run(state, func(t *testing.T) { assertWecomLateOldCardClick(t, state, text) })
	}
}

func assertWecomLateOldCardClick(t *testing.T, state, text string) {
	t.Helper()
	const notice = "a0000000-0000-4000-8000-000000000001"
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got humanCardAction
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil ||
			r.Method != http.MethodPost || r.URL.Path != "/api/internal/v1/human-notices/"+notice+"/answer-card" ||
			got.Decision != "reject" || got.ExternalActor != "user" || got.ProviderCardID != notice {
			t.Errorf("invalid late click: %+v %v", got, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fixtureWriteJSON(t, w, humanCardAnswerResult{State: state, Card: &humanConfirmationCard{DecisionRequired: true}})
	}))
	defer manager.Close()
	client, err := NewBackend(manager.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	updated := make(chan wecomFrame, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer func() { _ = c.Close() }()
		var frame wecomFrame
		if e = c.ReadJSON(&frame); e != nil {
			t.Error(e)
			return
		}
		updated <- frame
	}))
	defer provider.Close()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(provider.URL, "http"), nil)
	if resp != nil && resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	b := Binding{ID: "binding", Provider: "wecom", TenantID: "tenant", Generation: 1, Revision: 1, Credentials: Credentials{AppID: "bot"}}
	s := &wecomSession{binding: b, conn: conn, timeout: time.Second}
	click := makeWecomHumanEvent(t, "single", "user", "bot", `"task_id":"`+notice+`","event_key":"reject","card_type":"button_interaction"`)
	s.handleWecomNativeConfirmation(t.Context(), client, click)
	select {
	case replacement := <-updated:
		body := string(replacement.Body)
		if replacement.Cmd != "aibot_respond_update_msg" || replacement.Headers.ReqID != click.Headers.ReqID ||
			!strings.Contains(body, notice) || !strings.Contains(body, text) ||
			strings.Contains(body, "已拒绝") || strings.Contains(body, "button_list") {
			t.Fatalf("incorrect original card replacement: %s", body)
		}
	case <-time.After(time.Second):
		t.Fatal("no update sent for the original confirmation")
	}
}

func TestWecomConfirmationDeliveryUsesCompactBodyAndOriginalTextFallback(t *testing.T) {
	const id = "a0000000-0000-4000-8000-000000000001"
	const reference = "H-123456789ABC"
	fullText := strings.Repeat("文", 296)
	background := strings.Repeat("景", 99)
	binding := Binding{Provider: "wecom"}
	for _, mode := range []string{"approval", "choice", "no_extra_context", "approval_160", "approval_161", "choice_160", "choice_161", "text_field", "number_field"} {
		t.Run(mode, func(t *testing.T) {
			card := &humanConfirmationCard{Title: "是否同意采用演练方案？", Description: fullText, DecisionRequired: true,
				Compact: &humanCardCompact{Reference: reference, Body: background}}
			wantCard := true
			switch mode {
			case "choice":
				card.DecisionRequired = false
				card.Questions = []humanConfirmationQuestion{wecomHumanChoice("environment", "choice")}
				card.Compact.Body = "发布环境\n第 1 题：必答"
			case "no_extra_context":
				card.Compact.Body = ""
			case "approval_160", "approval_161", "choice_160", "choice_161":
				size := 160
				if strings.HasSuffix(mode, "_161") {
					size = 161
					wantCard = false
				}
				prefix := ""
				if strings.HasPrefix(mode, "choice_") {
					card.DecisionRequired = false
					card.Questions = []humanConfirmationQuestion{wecomHumanChoice("environment", "choice")}
					prefix = "发布环境\n"
				}
				const marker = "【末尾可见】"
				card.Compact.Body = prefix + strings.Repeat("景", size-len([]rune(prefix+marker))) + marker
			case "text_field", "number_field":
				card.DecisionRequired = false
				card.Questions = []humanConfirmationQuestion{wecomHumanChoice("environment", "choice"), {ID: "other", Text: "请提供值", AnswerType: strings.TrimSuffix(mode, "_field")}}
				wantCard = false
			}
			original := Delivery{ID: id, ChatType: "direct", Format: "text", Text: fullText, HumanCard: card}
			calls := 0
			result := sendHumanConfirmationCard(t.Context(), binding, original, func(_ context.Context, _ Binding, d Delivery) deliveryReceipt {
				calls++
				if d.Text != fullText || (d.Format == "human_confirmation_card") != wantCard {
					t.Errorf("expected native=%v without changing fallback text, got %s", wantCard, d.Format)
				}
				if wantCard {
					title := d.humanCardContent["main_title"].(map[string]string)
					if title["desc"] != reference || title["title"] != card.Title || d.humanCardContent["task_id"] != id {
						t.Errorf("incorrect reference or title: %#v", d.humanCardContent)
					}
					display, _ := d.humanCardContent["sub_title_text"].(string)
					if display != card.Compact.Body {
						t.Errorf("card lost actionable context: %q", display)
					}
				}
				return deliveryReceipt{Status: "sent", EvidenceType: "business_ack", EvidenceID: id}
			})
			if calls != 1 || result.HumanConfirmationCard != wantCard {
				t.Fatalf("send calls=%d, native receipt=%v", calls, result.HumanConfirmationCard)
			}
		})
	}
}

func TestWecomHumanTitleLimitsByCardType(t *testing.T) {
	const id = "a0000000-0000-4000-8000-000000000001"
	const marker = "【标题末尾】"
	const fullText = "完整的文字通知"
	for _, tc := range []struct {
		kind string
		max  int
	}{{"approval", 32}, {"single", 16}, {"multi", 26}, {"dropdowns", 26}} {
		for _, oversize := range []bool{false, true} {
			n := tc.max
			if oversize {
				n++
			}
			t.Run(fmt.Sprintf("%s_%d", tc.kind, n), func(t *testing.T) {
				title := strings.Repeat("题", n-len([]rune(marker))) + marker
				card := &humanConfirmationCard{
					Title: title, Description: fullText, DecisionRequired: tc.kind == "approval",
					Compact: &humanCardCompact{Reference: "H-123456789ABC", Body: "简短说明"},
				}
				switch tc.kind {
				case "single":
					q := wecomHumanChoice("a", "choice")
					q.Text = title
					card.Questions = []humanConfirmationQuestion{q}
				case "multi":
					q := wecomHumanChoice("a", "multi_choice")
					q.Text = title
					card.Questions = []humanConfirmationQuestion{q}
				case "dropdowns":
					card.Questions = []humanConfirmationQuestion{wecomHumanChoice("a", "choice"), wecomHumanChoice("b", "choice")}
				}
				d := Delivery{ID: id, ChatType: "direct", Format: "text", Text: fullText, HumanCard: card}
				calls := 0
				got := sendHumanConfirmationCard(t.Context(), Binding{Provider: "wecom"}, d, func(_ context.Context, _ Binding, sent Delivery) deliveryReceipt {
					calls++
					if sent.Text != fullText || (sent.Format == "human_confirmation_card") == oversize {
						t.Fatalf("wrong format or text: %v, %q", sent.Format, sent.Text)
					}
					if !oversize && sent.humanCardContent["main_title"].(map[string]string)["title"] != title {
						t.Fatal("title changed before dispatch")
					}
					return deliveryReceipt{Status: "sent"}
				})
				if calls != 1 || got.HumanConfirmationCard == oversize {
					t.Fatalf("calls=%d, native receipt=%t", calls, got.HumanConfirmationCard)
				}
			})
		}
	}
}
