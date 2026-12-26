package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

func stubClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	c, err := New(Config{
		AppID: "suite", AppSecret: "test-secret", TenantKey: "local", BotOpenID: "ou_bot",
		APIBase: s.URL, AuthorizeBase: s.URL, RedirectURI: s.URL + "/callback",
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func respond(w http.ResponseWriter, src string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, src)
}

func TestExchangeAndAuthorize(t *testing.T) {
	t.Parallel()
	c := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/authen/v2/oauth/token":
			var got map[string]string
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Error(err)
			}
			if r.Method != http.MethodPost || got["grant_type"] != "authorization_code" ||
				got["client_id"] != "suite" || got["client_secret"] != "test-secret" ||
				got["code"] != "code" || got["code_verifier"] != "verifier" ||
				!strings.HasSuffix(got["redirect_uri"], "/callback") {
				t.Errorf("unexpected OAuth exchange: %v", got)
			}
			respond(w, `{"code":0,"access_token":"user-token"}`)
		case "/open-apis/authen/v1/user_info":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer user-token" {
				t.Error("wrong user info credentials")
			}
			respond(w, `{"code":0,"data":{"open_id":"ou_alice","tenant_key":"local","name":"Alice","email":"unused@example.invalid"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	raw, err := c.AuthorizeURL("state+value", "challenge")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if parsed.Path != "/open-apis/authen/v1/authorize" || q.Get("state") != "state+value" ||
		q.Get("client_id") != "suite" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") != "challenge" || strings.Contains(raw, "test-secret") {
		t.Errorf("bad authorize URL: %s", raw)
	}
	if _, err := c.AuthorizeURL("", "challenge"); err == nil {
		t.Error("accepted empty state")
	}
	id, err := c.Exchange(context.Background(), "code", "verifier")
	if err != nil || id != (Identity{OpenID: "ou_alice", TenantKey: "local", Name: "Alice"}) {
		t.Fatalf("wrong identity: %#v %v", id, err)
	}
}

func TestExchangeRejectsWrongTenantAndRedirect(t *testing.T) {
	t.Parallel()
	var redirected atomic.Bool
	c := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/authen/v2/oauth/token":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["code"] == "redirect" {
				http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
				return
			}
			respond(w, `{"code":0,"access_token":"test-user-token"}`)
		case "/open-apis/authen/v1/user_info":
			respond(w, `{"code":0,"data":{"open_id":"ou_alice","tenant_key":"outside"}}`)
		default:
			redirected.Store(true)
			http.NotFound(w, r)
		}
	})
	if _, err := c.Exchange(context.Background(), "foreign", ""); err == nil {
		t.Error("accepted foreign tenant identity")
	}
	if _, err := c.Exchange(context.Background(), "redirect", ""); err == nil || redirected.Load() {
		t.Error("followed API credential redirect")
	}
}

func TestBotReadAndWrite(t *testing.T) {
	t.Parallel()
	var tokenCalls, sends, pages atomic.Int32
	c := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			tokenCalls.Add(1)
			respond(w, `{"code":0,"tenant_access_token":"test-tenant-token","expire":7200}`)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-tenant-token" {
			t.Errorf("wrong tenant token: %q", got)
		}
		switch r.URL.Path {
		case "/open-apis/im/v1/messages":
			if r.URL.Query().Get("receive_id_type") != "chat_id" || r.Method != http.MethodPost {
				t.Error("wrong outbound endpoint")
			}
			var outer map[string]string
			err := json.NewDecoder(r.Body).Decode(&outer)
			if err != nil || outer["receive_id"] != "oc_demo" {
				t.Errorf("bad message envelope: %v %v", outer, err)
			}
			var inner map[string]any
			if err := json.Unmarshal([]byte(outer["content"]), &inner); err != nil {
				t.Error(err)
			}
			if sends.Add(1) == 1 {
				if outer["msg_type"] != "text" || inner["text"] != "测试" {
					t.Errorf("wrong plain message: %v %v", outer, inner)
				}
			} else if outer["msg_type"] != "interactive" || inner["elements"] == nil {
				t.Errorf("wrong card message: %v %v", outer, inner)
			}
			respond(w, `{"code":0}`)
		case "/open-apis/im/v1/chats/oc_demo/members":
			pages.Add(1)
			if r.URL.Query().Get("member_id_type") != "open_id" {
				t.Error("must request open_id")
			}
			if r.URL.Query().Get("page_token") == "" {
				respond(w, `{"code":0,"data":{"has_more":true,"page_token":"page2","items":[{"member_id":"ou_alice","tenant_key":"outside"}]}}`)
			} else {
				respond(w, `{"code":0,"data":{"has_more":false,"items":[{"member_id":"ou_alice","tenant_key":"local"}]}}`)
			}
		case "/open-apis/im/v1/messages/om_demo":
			respond(w, `{"code":0,"data":{"items":[{"message_id":"om_demo","chat_id":"oc_demo","msg_type":"text","sender":{"id":"ou_alice","id_type":"open_id","sender_type":"user","tenant_key":"local"},"body":{"content":"{\"text\":\"导出按钮没反应\"}"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	if err := c.SendText(ctx, "oc_demo", "测试"); err != nil {
		t.Fatal(err)
	}
	if err := c.SendCard(ctx, "oc_demo", Card{Title: "草稿", Text: "描述", Buttons: []Button{
		{Text: "确认", Value: map[string]string{"token": "test"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if yes, err := c.IsChatMember(ctx, "oc_demo", "ou_alice"); !yes || err != nil {
		t.Fatalf("member check: %t %v", yes, err)
	}
	msg, err := c.GetMessage(ctx, "om_demo")
	if err != nil || msg.SenderOpenID != "ou_alice" || msg.ChatID != "oc_demo" || msg.ChatType != "" ||
		msg.Text != "导出按钮没反应" || msg.TenantKey != "local" {
		t.Fatalf("message: %#v %v", msg, err)
	}
	if pages.Load() != 2 || sends.Load() != 2 || tokenCalls.Load() != 1 {
		t.Fatalf("page/send/token calls: %d %d %d", pages.Load(), sends.Load(), tokenCalls.Load())
	}
}

func TestOfficialDispatcherNormalizesAndIgnoresUntrustedOrigins(t *testing.T) {
	t.Parallel()
	c, err := New(Config{AppID: "suite", AppSecret: "placeholder", TenantKey: "local", BotOpenID: "ou_bot"})
	if err != nil {
		t.Fatal(err)
	}
	var msgs []Message
	var reactions []Reaction
	var cards []CardAction
	d := c.dispatcher(Handlers{
		Message:  func(_ context.Context, m Message) error { msgs = append(msgs, m); return nil },
		Reaction: func(_ context.Context, m Reaction) error { reactions = append(reactions, m); return nil },
		Card: func(_ context.Context, m CardAction) (string, error) {
			cards = append(cards, m)
			return "已确认", nil
		},
	})
	dispatch := func(typ, tenant, payload string) any {
		t.Helper()
		raw := fmt.Sprintf(`{"schema":"2.0","header":{"app_id":"suite","event_id":"fe_1","event_type":%q,"tenant_key":%q},"event":%s}`, typ, tenant, payload)
		res, err := d.Do(context.Background(), []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	msgBody := `{"sender":{"sender_type":"user","sender_id":{"open_id":"ou_alice"},"tenant_key":"local"},"message":{"message_id":"om_source","create_time":"1780123456789","chat_type":"group","chat_id":"oc_demo","message_type":"text","parent_id":"om_parent","root_id":"om_root","content":"{\"text\":\"@_user_1 修复导出 @_user_10\"}","mentions":[{"key":"@_user_1","id":{"open_id":"ou_bot"}}]}}`
	dispatch("im.message.receive_v1", "outside", msgBody)
	dispatch("im.message.receive_v1", "local", strings.Replace(msgBody, `"sender_type":"user"`, `"sender_type":"bot"`, 1))
	dispatch("im.message.receive_v1", "local", msgBody)
	if len(msgs) != 1 || msgs[0].Text != "修复导出 @_user_10" || msgs[0].ReplyToID != "om_parent" ||
		msgs[0].RootID != "om_root" || msgs[0].OccurredAt.UnixMilli() != 1780123456789 || !reflect.DeepEqual(msgs[0].MentionOpenIDs, []string{"ou_bot"}) {
		t.Fatalf("messages: %#v", msgs)
	}
	postBody := strings.NewReplacer(`"message_type":"text"`, `"message_type":"post"`, `{\"text\":\"@_user_1 修复导出 @_user_10\"}`, `{\"content\":[[{\"tag\":\"at\",\"user_id\":\"@_user_1\"},{\"tag\":\"text\",\"text\":\" /help\",\"style\":[\"bold\"]}]]}`).Replace(msgBody)
	dispatch("im.message.receive_v1", "local", postBody)
	if len(msgs) != 2 || msgs[1].Text != "/help" || !reflect.DeepEqual(msgs[1].MentionOpenIDs, []string{"ou_bot"}) {
		t.Fatal(msgs)
	}
	reactionBody := `{"message_id":"om_source","operator_type":"user","user_id":{"open_id":"ou_reactor"},"reaction_type":{"emoji_type":"THUMBSUP"}}`
	dispatch("im.message.reaction.created_v1", "local", reactionBody)
	if len(reactions) != 1 || reactions[0].OperatorOpenID != "ou_reactor" || reactions[0].ChatID != "" || reactions[0].Emoji != "THUMBSUP" {
		t.Fatalf("reactions: %#v", reactions)
	}
	cardBody := `{"operator":{"open_id":"ou_alice","tenant_key":"local"},"context":{"open_chat_id":"oc_demo","open_message_id":"om_card"},"action":{"value":{"token":"test"}}}`
	dispatch("card.action.trigger", "outside", cardBody)
	dispatch("card.action.trigger", "local", strings.Replace(cardBody, `"token":"test"`, `"token":1`, 1))
	res := dispatch("card.action.trigger", "local", cardBody)
	action, ok := res.(*callback.CardActionTriggerResponse)
	if !ok || action.Toast == nil || action.Toast.Content != "已确认" ||
		len(cards) != 1 || cards[0].Value["token"] != "test" || cards[0].ChatID != "oc_demo" {
		t.Fatalf("card callback: %#v %#v", res, cards)
	}
}
