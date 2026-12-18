package intake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
)

// Exercise the production message lookup + card sender against fake Feishu
// HTTP. The platform commonly omits chat_type on a message fetched by reaction.
func TestTicketAppendWithFeishuTransport(t *testing.T) {
	ctx := t.Context()
	var actions []map[string]string
	var mu sync.Mutex
	var cards, lookups int
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-token","expire":7200}`)
		case "/open-apis/im/v1/messages/m1":
			lookups++
			fmt.Fprint(w, `{"code":0,"data":{"items":[{"message_id":"m1","chat_id":"group","msg_type":"text","sender":{"id":"owner","id_type":"open_id","sender_type":"user","tenant_key":"t"},"body":{"content":"{\"text\":\"修复导出\"}"}}]}}`)
		case "/open-apis/im/v1/messages":
			cards++
			var envelope map[string]string
			if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil || r.Method != http.MethodPost || envelope["receive_id"] != "group" || envelope["msg_type"] != "interactive" || r.URL.Query().Get("receive_id_type") != "chat_id" {
				t.Error("invalid outbound confirmation envelope", err)
			}
			var card struct {
				Elements []struct {
					Actions []struct{ Value map[string]string }
				}
			}
			if err := json.Unmarshal([]byte(envelope["content"]), &card); err != nil {
				t.Error(err)
			}
			for _, el := range card.Elements {
				for _, btn := range el.Actions {
					if btn.Value["kind"] == "append" {
						actions = append(actions, btn.Value)
					}
				}
			}
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	client, err := feishu.New(feishu.Config{AppID: "test-app", AppSecret: "fixture", TenantKey: "t", BotOpenID: "bot", APIBase: platform.URL, AuthorizeBase: platform.URL, RedirectURI: platform.URL + "/callback"})
	if err != nil {
		t.Fatal(err)
	}
	allow := true
	m := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), &replayIM{}, m, &allow)
	b.IM = client
	preexisting, err := s.Begin(ctx, "owner", "work", core.Source{Platform: "web"}, m.answer.Fields, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Confirm(ctx, "owner", preexisting.ID, 0, preexisting.Revision)
	if err != nil || id != 1 {
		t.Fatal("existing ticket", id, err)
	}
	src := sourceMessage()
	if err = b.Message(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err = b.Reaction(ctx, feishu.Reaction{EventID: "reaction", TenantKey: "t", MessageID: src.MessageID, OperatorOpenID: "owner", Emoji: "DONE"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock() // Card confirmation below is a local transaction, not a send.
	if cards != 1 || lookups != 1 || m.calls != 1 || len(actions) != 1 {
		t.Fatalf("one source should produce one append prompt: cards=%d lookups=%d model=%d actions=%d", cards, lookups, m.calls, len(actions))
	}
	if _, audit, err := s.Get(ctx, "owner", id); err != nil || len(audit) != 1 {
		t.Fatal("suggestion auto-appended", audit, err)
	}
	for i := 0; i < 2; i++ {
		toast, err := b.Card(ctx, feishu.CardAction{TenantKey: "t", ChatID: "group", OperatorOpenID: "owner", Value: actions[0]})
		if err != nil || !strings.Contains(toast, "#1") {
			t.Fatal(toast, err)
		}
	}
	_, audit, err := s.Get(ctx, "owner", id)
	if err != nil || len(audit) != 2 || audit[1].Kind != "append" || audit[1].Source.MessageID != src.MessageID {
		t.Fatal("append must be recorded once with original source", audit, err)
	}
}
