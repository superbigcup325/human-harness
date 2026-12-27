package intake

import (
	"context"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/memory"
)

func TestMemoryCommand(t *testing.T) {
	db, err := core.Open(":memory:", []core.Project{{ID: "a", ChatID: "ga", Name: "A", Membership: "list", Leads: []string{"lead"}, NoExternalModel: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	svc, err := memory.New(db, memory.Config{Enabled: true}, map[string]memory.Policy{"a": {Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	im := &messenger{}
	b := Bot{Core: db, IM: im, Memory: svc, Tenant: "t", OpenID: "bot"}
	m := feishu.Message{TenantKey: "t", ChatType: "group", ChatID: "ga", MessageID: "m", EventID: "e", SenderOpenID: "lead", Text: "/memory add decision 仅查绑定工作台"}
	send := func() {
		if e := b.Message(context.Background(), m); e != nil {
			t.Fatal(e)
		}
	}
	send()
	if len(im.messages) > 0 {
		t.Fatal(im.messages)
	}
	m.MentionOpenIDs = []string{"bot"}
	send()
	if len(im.messages) != 1 {
		t.Fatal(im.messages)
	}
	_, m.Text, _ = strings.Cut(im.messages[0], "发送 ")
	send()
	m.Text = "之前工作台怎么定的？"
	send()
	if !strings.Contains(im.messages[len(im.messages)-1], "仅查绑定") {
		t.Fatal(im.messages)
	}
}

func TestMemoryScenes(t *testing.T) {
	db, err := core.Open(":memory:", []core.Project{{ID: "a", ChatID: "ga", Name: "A", Membership: "list", Leads: []string{"lead"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	svc, err := memory.New(db, memory.Config{Enabled: true, Defaults: map[string]string{"group.discussion": "suggest"}}, map[string]memory.Policy{"a": {Enabled: true, Overrides: map[string]string{"group.ticket_draft": "cite"}}})
	if err != nil {
		t.Fatal(err)
	}
	im := &messenger{}
	b := Bot{Core: db, IM: im, Memory: svc, Tenant: "t", OpenID: "bot"}
	ctx := context.Background()
	m := feishu.Message{TenantKey: "t", ChatType: "group", ChatID: "ga", MessageID: "m", EventID: "e", SenderOpenID: "lead", MentionOpenIDs: []string{"bot"}, Text: "/memory add decision 导出须脱敏"}
	if err = b.Message(ctx, m); err != nil {
		t.Fatal(err)
	}
	_, m.Text, _ = strings.Cut(im.messages[0], "发送 ")
	if err = b.Message(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err = b.shareDiscussion(ctx, m, core.Discussion{Project: "a", Notes: core.DiscussionNotes{Decisions: []string{"导出"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(im.cards[0].Text, "/memory add") {
		t.Fatal(im.cards)
	}
	draft := core.Draft{Owner: "lead", ProjectID: "a", Fields: core.Fields{Title: "导出", Description: "abc", Due: "不限", Priority: "P1", Acceptance: "ok"}}
	if err = b.sendPrompt(ctx, m, draft); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(im.cards[1].Text, "须脱敏") {
		t.Fatal(im.cards)
	}
}

func TestDisabledMemoryCommandsStayLocal(t *testing.T) {
	db, err := core.Open(":memory:", []core.Project{{ID: "a", ChatID: "ga", Name: "A", Membership: "list", Leads: []string{"lead"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	model := &predict{}
	im := &messenger{}
	b := Bot{Core: db, IM: im, Model: model, Tenant: "t", OpenID: "bot"}
	m := feishu.Message{TenantKey: "t", ChatType: "group", ChatID: "ga", MessageID: "m", EventID: "e", SenderOpenID: "lead", MentionOpenIDs: []string{"bot"}}
	for _, text := range []string{"/memory add decision internal", "/memory\nfind internal", "查记忆 internal", "/memory\tfind internal"} {
		m.Text = text
		if err := b.Message(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	if model.calls != 0 || len(im.messages) != 4 {
		t.Fatalf("model calls %d, replies %v", model.calls, im.messages)
	}
}
