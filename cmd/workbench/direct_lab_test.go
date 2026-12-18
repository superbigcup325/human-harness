package main

import (
	"context"
	"team-workbench-bot/internal/feishu"
	"testing"
)

func TestRestrictLab(t *testing.T) {
	calls := 0
	h := restrictLab(feishu.Handlers{Message: func(context.Context, feishu.Message) error { calls++; return nil }, Card: func(context.Context, feishu.CardAction) (string, error) { calls++; return "ok", nil }}, directLab{Chat: "oc_test", Owner: "ou_owner", Project: "lab"})
	for _, m := range []feishu.Message{
		{ChatType: "group", ChatID: "oc_test", SenderOpenID: "ou_owner", Text: "/ticket lab fake"},
		{ChatType: "p2p", ChatID: "oc_other", SenderOpenID: "ou_owner", Text: "/ticket lab fake"},
		{ChatType: "p2p", ChatID: "oc_test", SenderOpenID: "ou_other", Text: "/ticket lab fake"},
		{ChatType: "p2p", ChatID: "oc_test", SenderOpenID: "ou_owner", Text: "casual message"},
		{ChatType: "p2p", ChatID: "oc_test", SenderOpenID: "ou_owner", Text: "/ticket other fake"},
	} {
		if e := h.Message(t.Context(), m); e != nil {
			t.Fatal(e)
		}
	}
	_, _ = h.Card(t.Context(), feishu.CardAction{ChatID: "oc_other", OperatorOpenID: "ou_owner"})
	_, _ = h.Card(t.Context(), feishu.CardAction{ChatID: "oc_test", OperatorOpenID: "ou_other"})
	if calls != 0 || h.Reaction != nil {
		t.Fatalf("out of scope callback reached handler: %d", calls)
	}
	if err := h.Message(t.Context(), feishu.Message{ChatType: "p2p", ChatID: "oc_test", SenderOpenID: "ou_owner", Text: "/ticket lab fake"}); err != nil {
		t.Fatal(err)
	}
	toast, err := h.Card(t.Context(), feishu.CardAction{ChatID: "oc_test", OperatorOpenID: "ou_owner"})
	if calls != 2 || toast != "ok" || err != nil {
		t.Fatalf("test callback did not reach handler: %d %s %v", calls, toast, err)
	}
}

func TestRestrictLabGroupRequiresBoundRoomOwnerAndMention(t *testing.T) {
	n := 0
	b := directLab{Chat: "oc_dm", Owner: "ou_owner", Project: "lab", Bot: "ou_bot", Group: &struct {
		Chat    string `json:"chat_id"`
		Project string `json:"project_id"`
	}{"oc_group", "group-lab"}}
	h := restrictLab(feishu.Handlers{Message: func(context.Context, feishu.Message) error { n++; return nil }}, b)
	good := feishu.Message{ChatType: "group", ChatID: "oc_group", SenderOpenID: "ou_owner", Text: "/ticket fake", MentionOpenIDs: []string{"ou_bot"}}
	for _, edit := range []func(*feishu.Message){
		func(m *feishu.Message) { m.ChatID = "oc_another" }, func(m *feishu.Message) { m.SenderOpenID = "ou_another" },
		func(m *feishu.Message) { m.MentionOpenIDs = nil }, func(m *feishu.Message) { m.Text = "casual message" },
	} {
		bad := good
		edit(&bad)
		if err := h.Message(t.Context(), bad); err != nil {
			t.Fatal(err)
		}
	}
	if n != 0 {
		t.Fatal("out of scope group request")
	}
	if e := h.Message(t.Context(), good); e != nil || n != 1 {
		t.Fatal("expected authorized group request", e, n)
	}
	good.Text = "/summary 已决定：提交联调记录"
	if e := h.Message(t.Context(), good); e != nil || n != 2 {
		t.Fatal("expected authorized summary request", e, n)
	}
	good.MentionOpenIDs = nil
	if e := h.Message(t.Context(), good); e != nil || n != 2 {
		t.Fatal("summary without mention escaped the lab gate", e, n)
	}

}
