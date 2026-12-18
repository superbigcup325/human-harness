package intake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

type classifiedFixture struct {
	*predict
	want  model.Intent
	calls int
}

func (f *classifiedFixture) ClassifyIntent(_ context.Context, _ string) (model.Intent, error) {
	f.calls++
	return f.want, nil
}
func TestIntentWorkflowSeparatesAuthorizationAndExecution(t *testing.T) {
	allow := true
	im := &historyIM{replayIM: &replayIM{}}
	extractor := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "intent.db"), im.replayIM, extractor, &allow)
	clf := &classifiedFixture{predict: extractor, want: model.IntentSummarize}
	b.Model = clf
	b.IM = im
	m := sourceMessage()
	m.Text = "刚才定了什么？还有哪些没定？"
	p := s.Projects["work"]
	p.SummaryHistory = true
	s.Projects["work"] = p
	for _, bad := range []feishu.Message{{EventID: "a", MessageID: "a", ChatID: "group", ChatType: "group", TenantKey: "t", SenderOpenID: "owner", Text: m.Text}, {EventID: "a", MessageID: "a", ChatID: "group", ChatType: "group", TenantKey: "t", SenderOpenID: "stranger", Text: m.Text, MentionOpenIDs: []string{"bot"}}} {
		if e := b.Message(t.Context(), bad); e != nil {
			t.Fatal(e)
		}
	}
	if clf.calls != 0 || im.reads != 0 {
		t.Fatal("unauthorized content reached model or history")
	}
	if e := b.Message(t.Context(), m); e != nil || im.reads != 1 || len(im.cards) != 1 || im.cards[0].Title != "讨论总结" || extractor.calls != 0 {
		t.Fatalf("wrong summary route: err=%v reads=%d cards=%v", e, im.reads, im.cards)
	}
	m.EventID = "e2"
	m.MessageID = "m2"
	m.Text = "把安卓导出问题记一下"
	clf.want = model.IntentDraft
	if e := b.Message(t.Context(), m); e != nil || len(im.cards) != 2 || im.cards[1].Title != "确认工单" {
		t.Fatalf("wrong draft route: %v %#v", e, im.cards)
	}
	if list, e := s.List(t.Context(), "owner", "work"); e != nil || len(list) != 0 {
		t.Fatal("intent wrote a ticket without confirmation", list, e)
	}
	m.EventID = "e3"
	m.MessageID = "m3"
	m.Text = "帮忙跟一下这个"
	clf.want = model.IntentClarify
	if e := b.Message(t.Context(), m); e != nil || len(im.cards) != 3 || len(im.cards[2].Buttons) != 2 {
		t.Fatal("missing choice card", im.cards, e)
	}
	v := feishu.CardAction{TenantKey: "t", ChatID: "other", OperatorOpenID: "owner", Value: im.cards[2].Buttons[0].Value}
	if msg, e := b.Card(t.Context(), v); e != nil || !strings.Contains(msg, "过期") {
		t.Fatal("cross-chat choice accepted", msg, e)
	}
	b.choices.Lock()
	pending := b.choices.pending[v.Value["ref"]]
	b.choices.Unlock()
	if pending.chosen || strings.Contains(pending.message.Text, "帮忙") {
		t.Fatal("choice consumed or retained source text")
	}
	v.ChatID = m.ChatID
	original := v.Value
	v.Value = map[string]string{"kind": "intent-choice", "ref": original["ref"], "intent": string(model.IntentAssignedWork)}
	if msg, e := b.Card(t.Context(), v); e != nil || !strings.Contains(msg, "无效") {
		t.Fatal("tampered group choice selected a private tool", msg, e)
	}
	v.Value = original
	if msg, e := b.Card(t.Context(), v); e != nil || !strings.Contains(msg, "正在处理") {
		t.Fatal("owner could not choose", msg, e)
	}
	if msg, e := b.Card(t.Context(), v); e != nil || !strings.Contains(msg, "过期") {
		t.Fatal("choice ran twice", msg, e)
	}
	limit := time.After(time.Second)
	for {
		b.choices.Lock()
		running := b.choices.running
		b.choices.Unlock()
		if running == 0 {
			break
		}
		select {
		case <-limit:
			t.Fatal("intent did not finish")
		case <-time.After(time.Millisecond):
		}
	}
	if im.reads != 2 || len(im.cards) != 4 || im.cards[3].Title != "讨论总结" {
		t.Fatalf("chosen summarize did not run once: %d, %v", im.reads, im.cards)
	}

}
