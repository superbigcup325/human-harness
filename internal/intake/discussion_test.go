package intake

import (
	"context"
	"path/filepath"
	"strings"
	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
	"testing"
)

func TestDiscussionSummaryOnlyCitesSubmittedText(t *testing.T) {
	allow := true
	im := &replayIM{}
	extractor := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "summary.db"), im, extractor, &allow)
	m := sourceMessage()
	m.Text = "/summary 已定：先支持 CSV。待定：是否支持 PDF？行动：补充导出验收测试。"
	m.ReplyToID = "quoted-not-read"
	m.RootID = "thread-not-read"
	if err := b.Message(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if len(im.cards) != 1 || im.cards[0].Title != "讨论总结" {
		t.Fatalf("want a discussion summary, not a ticket prompt: cards=%v", im.cards)
	}
	for _, want := range []string{"已定", "先支持 CSV", "待定", "是否支持 PDF", "行动", "补充导出验收测试", "仅本次", "未读取"} {
		if !strings.Contains(im.cards[0].Text, want) {
			t.Fatalf("summary lacks %q: %s", want, im.cards[0].Text)
		}
	}
	if len(im.cards[0].Buttons) != 1 || !strings.Contains(im.cards[0].Buttons[0].Text, "草稿") {
		t.Fatal("expected one draft-only action", im.cards[0].Buttons)
	}
	if xs, err := s.List(t.Context(), "owner", "work"); err != nil || len(xs) != 0 || extractor.calls != 0 {
		t.Fatal("summarizing called the ticket extractor or created a ticket", xs, err, extractor.calls)
	}
}

func TestDiscussionActionRequiresConfirmationAndKeepsProvenance(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{}
	path := filepath.Join(t.TempDir(), "chain.db")
	b, s := replayFixture(t, path, im, &predict{}, &allow)
	m := sourceMessage()
	m.Text = "/summary 已定：只做 CSV。待定：PDF 暂不排期。行动：补充导出验收测试。行动：添加帮助文档。"
	m.ReplyToID = "quoted-not-read"
	m.RootID = "topic-not-read"
	if err := b.Message(ctx, m); err != nil || len(im.cards) != 1 || len(im.cards[0].Buttons) != 2 {
		t.Fatalf("summary: %v %+v", err, im.cards)
	}
	choice := feishu.CardAction{TenantKey: "t", OperatorOpenID: "owner", ChatID: "group", MessageID: "summary-card", Value: im.cards[0].Buttons[1].Value}
	selectDraft := func() string {
		t.Helper()
		text, err := b.Card(ctx, choice)
		if err != nil || !strings.Contains(text, "草稿") {
			t.Fatalf("selection: %q %v", text, err)
		}
		if len(im.messages) == 0 {
			t.Fatal("bot did not provide an authenticated draft link")
		}
		_, id, ok := strings.Cut(im.messages[len(im.messages)-1], "https://example.invalid/draft/")
		if !ok {
			t.Fatal("draft link missing", im.messages)
		}
		return strings.Fields(id)[0]
	}
	id := selectDraft()
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b, s = replayFixture(t, path, im, &predict{}, &allow)
	if x := selectDraft(); x != id {
		t.Fatalf("redelivery started another draft %q != %q", x, id)
	}
	d, err := s.Draft(ctx, id, "owner")
	if err != nil || !strings.Contains(d.Fields.Title, "添加帮助文档") || strings.Contains(d.Fields.Description, "PDF") || len(d.Fields.Missing()) == 0 {
		t.Fatalf("wrong action or requirements were invented: %+v %v", d, err)
	}
	f := d.Fields
	f.Priority = "P1"
	f.Due = "不限"
	f.Acceptance = "能在工作台找到文档"
	if xs, err := s.List(ctx, "owner", "work"); err != nil || len(xs) != 0 {
		t.Fatalf("ticket exists without confirmation: %v %v", xs, err)
	}
	d, err = s.Edit(ctx, id, "owner", f)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if x, err := s.Confirm(ctx, "owner", d.ID, 0, d.Revision); x != 1 || err != nil {
			t.Fatal("confirm", x, err)
		}
	}
	_, records, err := s.Get(ctx, "owner", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Kind != "discussion" || records[1].Source.MessageID != "m1" {
		t.Fatalf("missing original source in audit: %+v", records)
	}
	for _, v := range []string{choice.Value["summary"], "行动 2", "添加帮助文档", "quoted-not-read", "topic-not-read", "未读取"} {
		if !strings.Contains(records[1].Text, v) {
			t.Fatalf("%q missing from audit: %s", v, records[1].Text)
		}
	}
	m.MessageID = "show1"
	m.EventID = "show_event"
	m.Text = "/summary show " + choice.Value["summary"]
	if err := b.Message(ctx, m); err != nil || len(im.cards) != 2 || !strings.Contains(im.cards[1].Text, "PDF 暂不排期") {
		t.Fatalf("could not trace back to original summary: %v", err)
	}
}

func TestSummaryCanBeCompletedEntirelyInOriginalGroup(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{}
	extract := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "fill.db"), im, extract, &allow)
	origin := sourceMessage()
	origin.Text = "总结一下：行动：修复导出。"
	if err := b.Message(ctx, origin); err != nil || len(im.cards) != 1 {
		t.Fatal(err)
	}
	if _, err := b.Card(ctx, feishu.CardAction{TenantKey: "t", ChatID: "group", OperatorOpenID: "owner", Value: im.cards[0].Buttons[0].Value}); err != nil {
		t.Fatal(err)
	}
	_, link, ok := strings.Cut(im.messages[len(im.messages)-1], "https://example.invalid/draft/")
	if !ok {
		t.Fatal(im.messages)
	}
	draftID := strings.Fields(link)[0]
	fill := origin
	fill.MessageID = "fill1"
	fill.EventID = "fill_event"
	fill.Text = "/summary fill " + draftID + " P1，截止不限，验收：能下载文件"
	if err := b.Message(ctx, fill); err != nil || len(im.cards) != 2 || im.cards[1].Title != "确认工单" {
		t.Fatalf("expected existing ticket confirmation, got %v err=%v", im.cards, err)
	}
	if err := b.Message(ctx, fill); err != nil || len(im.cards) != 2 || extract.calls != 1 {
		t.Fatal("replay repeated fill", err, extract.calls)
	}
	if xs, _ := s.List(ctx, "owner", "work"); len(xs) != 0 {
		t.Fatal("ticket created without owner confirmation")
	}
	op := feishu.CardAction{TenantKey: "t", ChatID: "group", OperatorOpenID: "owner", Value: im.cards[1].Buttons[0].Value}
	if toast, err := b.Card(ctx, op); err != nil || toast != "已记录到 #1" {
		t.Fatal(toast, err)
	}
	if _, audit, err := s.Get(ctx, "owner", 1); err != nil || len(audit) != 2 || !strings.Contains(audit[1].Text, "行动 1") {
		t.Fatal(audit, err)
	}
}

func TestSummaryNotAdvertisedInPrivate(t *testing.T) {
	allow := true
	im := &replayIM{}
	b, _ := replayFixture(t, filepath.Join(t.TempDir(), "help.db"), im, &predict{}, &allow)
	m := sourceMessage()
	m.Text = "/help"
	if err := b.Message(t.Context(), m); err != nil || len(im.messages) != 1 || !strings.Contains(im.messages[0], "@Bot /summary") {
		t.Fatal("group help should explain the explicit source boundary", im.messages, err)
	}
	m.ChatType = "p2p"
	m.ChatID = "dm"
	m.MessageID = "help2"
	m.EventID = "help2"
	if err := b.Message(t.Context(), m); err != nil || len(im.messages) != 2 || strings.Contains(im.messages[1], "/summary") {
		t.Fatal("private help advertises a group-only command", im.messages, err)
	}
}

type summaryCountingModel struct {
	predict
	callsClass int
}

func (m *summaryCountingModel) ClassifyDiscussion(_ context.Context, _ []string) (model.Selection, error) {
	m.callsClass++
	return model.Selection{Actions: []int{1}}, nil
}

func TestDiscussionBoundaries(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "bounds.db"), im, &predict{}, &allow)
	count := &summaryCountingModel{}
	b.Model = count
	orig := sourceMessage()
	orig.Text = "/summary 请整理本次的导出验收材料。"
	// A subscribed/bound group does not relax explicit invocation. No attachment or chat history request is permitted.
	operations := []func(*feishu.Message){
		func(m *feishu.Message) { m.MentionOpenIDs = nil }, func(m *feishu.Message) { m.MentionOpenIDs = []string{"someone-else"} },
		func(m *feishu.Message) { m.SenderOpenID = "other" }, func(m *feishu.Message) { m.TenantKey = "other" }, func(m *feishu.Message) { m.ChatID = "unbound" }, func(m *feishu.Message) { m.ChatID = "dm"; m.ChatType = "p2p" },
	}
	p := s.Projects["work"]
	p.ListenAll = true
	s.Projects["work"] = p
	for _, change := range operations {
		m := orig
		change(&m)
		if err := b.Message(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.message(ctx, orig, true); err != nil {
		t.Fatal(err)
	}
	if count.callsClass != 0 || count.calls != 0 || len(im.cards) != 0 || len(im.messages) != 0 {
		t.Fatal("implicit or unauthorized command was processed")
	}
	empty := orig
	empty.Text = "总结一下"
	empty.ReplyToID = "unread"
	if err := b.Message(ctx, empty); err != nil || len(im.messages) != 1 || !strings.Contains(im.messages[0], "贴") {
		t.Fatal("read missing body or returned no source clarification", im.messages, err)
	}
	p.NoExternalModel = true
	s.Projects["work"] = p
	if err := b.Message(ctx, orig); err != nil || count.callsClass != 0 || len(im.cards) != 0 {
		t.Fatal("no-external-model policy was bypassed", err)
	}
	orig.Text = "/summary 行动：补充验收。"
	if err := b.Message(ctx, orig); err != nil || len(im.cards) != 1 || count.callsClass != 0 {
		t.Fatal("local labelled summary should not need a model", err)
	}
	choice := feishu.CardAction{TenantKey: "t", ChatID: "group", OperatorOpenID: "owner", Value: im.cards[0].Buttons[0].Value}
	n := len(im.messages)
	s.Projects["different"] = core.Project{ID: "different", Name: "other", Membership: "list", ChatID: "other-group", Members: []string{"owner", "other"}}
	for _, delta := range []func(*feishu.CardAction){func(v *feishu.CardAction) { v.OperatorOpenID = "other" }, func(v *feishu.CardAction) { v.TenantKey = "other" }, func(v *feishu.CardAction) { v.ChatID = "other-group" }} {
		c := choice
		delta(&c)
		if _, err := b.Card(ctx, c); err != nil || len(im.messages) != n {
			t.Fatal("bad card scope delivered a draft", err)
		}
	}
	allow = false
	if _, err := b.Card(ctx, choice); err != nil || len(im.messages) != n {
		t.Fatal("revoked member could choose", err)
	}
	allow = true
	if _, err := b.Card(ctx, choice); err != nil || len(im.messages) != n+1 {
		t.Fatal(err)
	}
	_, id, _ := strings.Cut(im.messages[len(im.messages)-1], "https://example.invalid/draft/")
	id = strings.Fields(id)[0]
	allow = false
	if _, err := s.Edit(ctx, id, "owner", completeDecision().Fields); err == nil {
		t.Fatal("revoked member edited a draft")
	}
	allow = true
	d, err := s.Edit(ctx, id, "owner", completeDecision().Fields)
	if err != nil {
		t.Fatal(err)
	}
	p.ChatID = "rebound"
	s.Projects["work"] = p
	if _, err := s.Confirm(ctx, "owner", id, 0, d.Revision); err == nil {
		t.Fatal("confirmed a summary after its project moved groups")
	}
}

func TestDiscussionResumesItsOriginalSnapshotAfterSendFailure(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{failCard: true}
	path := filepath.Join(t.TempDir(), "retry.db")
	b, s := replayFixture(t, path, im, &predict{}, &allow)
	counter := &summaryCountingModel{}
	b.Model = counter
	msg := sourceMessage()
	msg.Text = "/summary 补充 CSV 验收。"
	if err := b.Message(ctx, msg); err == nil || counter.callsClass != 1 {
		t.Fatal("missing simulated failure", err)
	}
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b, _ = replayFixture(t, path, im, &predict{}, &allow)
	b.Model = counter
	im.failCard = false
	msg.EventID = "duplicate-delivery"
	msg.Text = "/summary 不应替代之前内容。"
	allow = false
	if err := b.Message(ctx, msg); err != nil || len(im.cards) != 0 {
		t.Fatal("revoked on replay", err)
	}
	allow = true
	for i := 0; i < 2; i++ {
		if err := b.Message(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	if counter.callsClass != 1 || len(im.cards) != 1 || !strings.Contains(im.cards[0].Text, "CSV") || strings.Contains(im.cards[0].Text, "不应替代") {
		t.Fatal("retry reclassified or duplicated the summary", counter.callsClass, im.cards)
	}
}
