package feishu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"team-workbench-bot/internal/inbox"
	"testing"
	"time"
)

func durableFixture(t *testing.T) (*Client, *inbox.Inbox, string, inbox.Config) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inbox.db")
	cfg := inbox.Config{Key: bytes.Repeat([]byte{1}, 32)}
	q, e := inbox.Open(p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	c, e := New(Config{AppID: "app", AppSecret: "placeholder", BotOpenID: "ou_bot", TenantKey: "tenant"})
	if e != nil {
		t.Fatal(e)
	}
	return c, q, p, cfg
}
func policyFixture() DurablePolicy {
	return DurablePolicy{
		AllowReference: func(_ context.Context, r inbox.Reference) (bool, error) {
			return r.ActorOpenID == "ou_test" && r.ChatID == "oc_test", nil
		},
		AllowMessage: func(_ context.Context, m Message) (bool, error) {
			return m.ChatID == "oc_test" && strings.HasPrefix(m.Text, "/") && len(m.MentionOpenIDs) > 0, nil
		},
		ScrubText: func(s string) string { return strings.ReplaceAll(s, "secret", "[redacted]") },
	}
}
func sdkDelivery(event, tenant, msgid, chat, text string, n time.Time) []byte {
	return []byte(fmt.Sprintf(`{"schema":"2.0","header":{"app_id":"app","event_id":%q,"event_type":"im.message.receive_v1","tenant_key":%q,"create_time":"%d"},"event":{"sender":{"sender_type":"user","sender_id":{"open_id":"ou_test"},"tenant_key":%q},"message":{"create_time":"%d","message_id":%q,"chat_id":%q,"chat_type":"group","message_type":"text","content":%q,"mentions":[{"id":{"open_id":"ou_bot"},"key":"@_user_1"},{"id":{"open_id":"ou_unrelated"},"key":"@_user_2"}]}}}`, event, tenant, n.UnixMilli(), tenant, n.UnixMilli(), msgid, chat, fmt.Sprintf(`{"text":%q}`, text)))
}
func TestDurableOfficialDispatchBeforeAckAndReopenWithoutReadScope(t *testing.T) {
	c, q, p, conf := durableFixture(t)
	ctx := context.Background()
	n := time.Now()
	seen := []Message{}
	h := Handlers{Message: func(_ context.Context, m Message) error { seen = append(seen, m); return nil }}
	d, _ := newDurable(c, q, h, policyFixture())
	dispatch := c.dispatcher(d.ingress())
	for _, arg := range [][]string{{"e1", "tenant", "om_1", "oc_test", "@_user_1 /summary secret"}, {"e1", "tenant", "om_1", "oc_test", "@_user_1 /different"}, {"e2", "tenant", "om_2", "oc_test", "ordinary message"}, {"e3", "tenant", "om_3", "oc_else", "@_user_1 /summary other scope"}, {"e4", "else", "om_4", "oc_test", "@_user_1 /summary wrong tenant"}} {
		if _, e := dispatch.Do(ctx, sdkDelivery(arg[0], arg[1], arg[2], arg[3], arg[4], n)); e != nil {
			t.Fatal(e)
		}
	}
	if len(seen) != 0 {
		t.Fatal("handler ran before SDK returned")
	}
	for _, event := range []string{"e2", "e3", "e4"} {
		if _, e := q.Status(ctx, "tenant", event); !errors.Is(e, inbox.ErrEmpty) {
			t.Fatal("out-of-scope durable retention", event, e)
		}
	}
	if e := q.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e := dispatch.Do(ctx, sdkDelivery("e5", "tenant", "om_5", "oc_test", "@_user_1 /summary", n)); e == nil {
		t.Fatal("SDK handler acknowledged closed DB")
	}
	q, e := inbox.Open(p, conf)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	d, _ = newDurable(c, q, h, policyFixture())
	if _, e = d.workOne(ctx); e != nil {
		t.Fatal(e)
	}
	if len(seen) != 1 || seen[0].Text != "/summary [redacted]" || len(seen[0].MentionOpenIDs) != 1 || seen[0].MentionOpenIDs[0] != "ou_bot" {
		t.Fatalf("wrong recovery/minimization: %#v", seen)
	}
	if _, e = d.workOne(ctx); !errors.Is(e, inbox.ErrEmpty) {
		t.Fatal(e)
	}
}
func TestDurableRechecksScopeAndSeparatesUnknownDelivery(t *testing.T) {
	c, q, _, _ := durableFixture(t)
	defer q.Close()
	ctx := context.Background()
	allowed := true
	attempts := 0
	p := policyFixture()
	p.AllowReference = func(context.Context, inbox.Reference) (bool, error) { return allowed, nil }
	d, _ := newDurable(c, q, Handlers{Message: func(context.Context, Message) error { attempts++; return errors.New("private error text") }}, p)
	m := Message{EventID: "r1", TenantKey: "tenant", ChatID: "oc_test", ChatType: "group", SenderOpenID: "ou_test", MessageID: "om_a", Text: "/x", MentionOpenIDs: []string{"ou_bot"}, OccurredAt: time.Now()}
	if e := d.ingress().Message(ctx, m); e != nil {
		t.Fatal(e)
	}
	allowed = false
	if _, e := d.workOne(ctx); e != nil || attempts != 0 {
		t.Fatal(e, attempts)
	}
	s, e := q.Status(ctx, "tenant", "r1")
	if e != nil || s.State != "done" {
		t.Fatal(s, e)
	}
	allowed = true
	m.EventID = "r2"
	if e := d.ingress().Message(ctx, m); e != nil {
		t.Fatal(e)
	}
	_, _ = d.workOne(ctx)
	s, e = q.Status(ctx, "tenant", "r2")
	if e != nil || s.State != "uncertain" || attempts != 1 {
		t.Fatal(s, e, attempts)
	}
	if _, e = d.workOne(ctx); !errors.Is(e, inbox.ErrEmpty) || attempts != 1 {
		t.Fatal("resent unknown side effect", e, attempts)
	}
}

func TestDurableDoesNotRetargetMentionsWhenBotBindingChanges(t *testing.T) {
	c, q, _, _ := durableFixture(t)
	defer q.Close()
	ctx := context.Background()
	called := false
	h := Handlers{Message: func(context.Context, Message) error { called = true; return nil }}
	d, _ := newDurable(c, q, h, policyFixture())
	_, e := c.dispatcher(d.ingress()).Do(ctx, sdkDelivery("rebind", "tenant", "om_r", "oc_test", "@_user_1 /summary", time.Now()))
	if e != nil {
		t.Fatal(e)
	}
	changed, e := New(Config{AppID: "other-app", AppSecret: "fixture", BotOpenID: "ou_newbot", TenantKey: "tenant"})
	if e != nil {
		t.Fatal(e)
	}
	d, _ = newDurable(changed, q, h, policyFixture())
	_, e = d.workOne(ctx)
	if e != nil || called {
		t.Fatal("old trigger delivered as mention of new bot", e)
	}
}
func TestDurableReactionScopeAndSynchronousCard(t *testing.T) {
	c, q, _, _ := durableFixture(t)
	defer q.Close()
	ctx := context.Background()
	p := policyFixture()
	chat := "oc_test"
	var delivered []Reaction
	cards := 0
	h := Handlers{Reaction: func(_ context.Context, v Reaction) error { delivered = append(delivered, v); return nil }, Card: func(_ context.Context, c CardAction) (string, error) { cards++; return "ok", nil }}
	d, _ := newDurable(c, q, h, p)
	if d.ingress().Reaction != nil {
		t.Fatal("missing reaction scope must not start intake")
	}
	p.ReactionChat = func(_ context.Context, v Reaction) (string, error) {
		if v.Emoji != "THUMBSUP" {
			return "", nil
		}
		return chat, nil
	}
	d, _ = newDurable(c, q, h, p)
	accept := d.ingress()
	r := Reaction{EventID: "rx1", OccurredAt: time.Now(), TenantKey: "tenant", MessageID: "om_a", OperatorOpenID: "ou_test", Emoji: "PRIVATE_NOT_ENABLED"}
	if e := accept.Reaction(ctx, r); e != nil {
		t.Fatal(e)
	}
	if _, e := q.Status(ctx, "tenant", "rx1"); !errors.Is(e, inbox.ErrEmpty) {
		t.Fatal(e)
	}
	r.Emoji = "THUMBSUP"
	if e := accept.Reaction(ctx, r); e != nil {
		t.Fatal(e)
	}
	chat = "oc_changed"
	if _, e := d.workOne(ctx); e != nil || len(delivered) != 0 {
		t.Fatal(e)
	}
	chat = "oc_test"
	r.EventID = "rx2"
	if e := accept.Reaction(ctx, r); e != nil {
		t.Fatal(e)
	}
	if _, e := d.workOne(ctx); e != nil || len(delivered) != 1 || delivered[0].ChatID != chat {
		t.Fatal(e, delivered)
	}
	if t1, e := accept.Card(ctx, CardAction{}); e != nil || t1 != "ok" || cards != 1 {
		t.Fatal(t1, e, cards)
	}
	if _, e := d.workOne(ctx); !errors.Is(e, inbox.ErrEmpty) {
		t.Fatal("card was enqueued", e)
	}
}

func TestDurableReadOnlyFailureCanReplayWithoutDispatchingTwice(t *testing.T) {
	c, q, _, _ := durableFixture(t)
	defer q.Close()
	ctx := context.Background()
	p := policyFixture()
	authOK := true
	handled := 0
	p.AllowReference = func(context.Context, inbox.Reference) (bool, error) {
		if !authOK {
			return false, errors.New("private directory diagnostic")
		}
		return true, nil
	}
	d, _ := newDurable(c, q, Handlers{Message: func(context.Context, Message) error { handled++; return nil }}, p)
	n := time.Now()
	d.now = func() time.Time { return n }
	m := Message{EventID: "safe", TenantKey: "tenant", ChatID: "oc_test", ChatType: "group", SenderOpenID: "ou_test", MessageID: "om_a", Text: "/x", MentionOpenIDs: []string{"ou_bot"}, OccurredAt: n}
	if e := d.admitMessage(ctx, m); e != nil {
		t.Fatal(e)
	}
	authOK = false
	for i := 0; i < 4; i++ {
		if _, e := d.workOne(ctx); e == nil || strings.Contains(e.Error(), "private") {
			t.Fatal("unsafe disclosure or absent diagnostic", e)
		}
		n = n.Add(15 * time.Second)
	}
	if handled != 0 {
		t.Fatal("ran while authorization unavailable")
	}
	ls, e := q.List(ctx, "tenant", 10)
	if e != nil || len(ls) != 1 || ls[0].State != "failed" || ls[0].EventID != "safe" {
		t.Fatal(ls, e)
	}
	authOK = true
	if e = q.Replay(ctx, "tenant", "safe", n); e != nil {
		t.Fatal(e)
	}
	if _, e = d.workOne(ctx); e != nil || handled != 1 {
		t.Fatal(handled, e)
	}
	if _, e = d.workOne(ctx); !errors.Is(e, inbox.ErrEmpty) || handled != 1 {
		t.Fatal(handled, e)
	}
}
