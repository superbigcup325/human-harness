package main

import (
	"context"
	"team-workbench-bot/internal/feishu"
	"testing"
)

func TestRestrictLab(t *testing.T) {
	calls := 0
	h := restrictLab(feishu.Handlers{Message: func(context.Context, feishu.Message) error { calls++; return nil }, Card: func(context.Context, feishu.CardAction) (string, error) { calls++; return "ok", nil }}, directLab{"oc_test", "ou_owner", "lab"})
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
