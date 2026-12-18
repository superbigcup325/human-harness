package intake

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

// Only the Feishu boundary and the extractor are faked. Drafts, confirmations,
// authorization and audit records go through the production Bot and SQLite.
type replayIM struct {
	messenger
	source   feishu.Message
	failCard bool
}

func (im *replayIM) GetMessage(_ context.Context, id string) (feishu.Message, error) {
	if id != im.source.MessageID {
		return feishu.Message{}, errors.New("unknown fixture message")
	}
	return im.source, nil
}

func (im *replayIM) SendCard(ctx context.Context, chat string, card feishu.Card) error {
	if im.failCard {
		return errors.New("simulated delivery failure")
	}
	return im.messenger.SendCard(ctx, chat, card)
}

func replayFixture(t *testing.T, path string, im *replayIM, extractor *predict, authorized *bool) (*Bot, *core.Service) {
	t.Helper()
	s, err := core.Open(path, []core.Project{{ID: "work", Name: "work", ChatID: "group", Membership: "chat"}}, func(_ context.Context, chat, actor string) (bool, error) {
		return *authorized && chat == "group" && actor == "owner", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	return &Bot{Core: s, IM: im, Model: extractor, Tenant: "t", OpenID: "bot", ReactionEmoji: "DONE", PublicURL: "https://example.invalid"}, s
}

func sourceMessage() feishu.Message {
	return feishu.Message{EventID: "e1", MessageID: "m1", ChatID: "group", ChatType: "group", SenderOpenID: "owner", TenantKey: "t", Text: "修复导出", MentionOpenIDs: []string{"bot"}}
}

func completeDecision() model.Decision {
	return model.Decision{IsRequest: true, Fields: core.Fields{Title: "修复导出", Description: "按钮无响应", Priority: "P1", Due: "不限", Acceptance: "能下载文件"}}
}

func TestReplayedReplyLeavesFirstConfirmationValid(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{}
	m := &predict{answer: model.Decision{IsRequest: true, Fields: core.Fields{Title: "修复导出"}}}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), im, m, &allow)
	msg := sourceMessage()
	if err := b.Message(ctx, msg); err != nil || len(im.messages) != 1 {
		t.Fatal("missing clarification", err)
	}
	msg.EventID, msg.MessageID, msg.ReplyToID, msg.Text = "e2", "m2", "m1", "P1，不限，能下载文件"
	msg.MentionOpenIDs = nil
	m.answer = completeDecision()
	for i := 0; i < 2; i++ {
		if err := b.Message(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	if len(im.cards) == 0 {
		t.Fatal("no confirmation card")
	}
	if xs, err := s.List(ctx, "owner", "work"); err != nil || len(xs) != 0 {
		t.Fatal("replay created a ticket without confirmation", xs, err)
	}
	op := feishu.CardAction{TenantKey: "t", OperatorOpenID: "owner", ChatID: "group", Value: im.cards[0].Buttons[0].Value}
	for i := 0; i < 2; i++ {
		if toast, err := b.Card(ctx, op); err != nil || toast != "已记录到 #1" {
			t.Fatalf("original confirmation rejected after redelivery: %q %v", toast, err)
		}
	}
	if _, log, err := s.Get(ctx, "owner", 1); err != nil || len(log) != 1 || log[0].Kind != "create" {
		t.Fatal("expected one creation audit", log, err)
	}
	if len(im.cards) != 1 || m.calls != 2 {
		t.Fatalf("one reply should produce one extraction and card (cards=%d total extractions=%d)", len(im.cards), m.calls)
	}
}

func TestMentionAndReactionForSameMessageShareDraft(t *testing.T) {
	for _, first := range []string{"mention", "reaction"} {
		t.Run(first+" first", func(t *testing.T) {
			ctx := t.Context()
			allow := true
			im := &replayIM{source: sourceMessage()}
			m := &predict{answer: completeDecision()}
			b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), im, m, &allow)
			reaction := feishu.Reaction{TenantKey: "t", EventID: "reaction_event", MessageID: "m1", OperatorOpenID: "owner", Emoji: "DONE"}
			mention := func() error { return b.Message(ctx, im.source) }
			react := func() error { return b.Reaction(ctx, reaction) }
			events := []func() error{mention, react}
			if first == "reaction" {
				events[0], events[1] = events[1], events[0]
			}
			for _, event := range events {
				if err := event(); err != nil {
					t.Fatal(err)
				}
			}
			for _, c := range im.cards {
				if _, err := b.Card(ctx, feishu.CardAction{TenantKey: "t", OperatorOpenID: "owner", ChatID: "group", Value: c.Buttons[0].Value}); err != nil {
					t.Fatal(err)
				}
			}
			xs, err := s.List(ctx, "owner", "work")
			if err != nil || len(xs) != 1 || len(im.cards) != 1 || m.calls != 1 {
				t.Fatalf("one source message became tickets=%d cards=%d extractions=%d; %v", len(xs), len(im.cards), m.calls, err)
			}
		})
	}
}

func TestFailedPromptResumesOnRedeliveryAcrossRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "work.db")
	allow := true
	im := &replayIM{source: sourceMessage(), failCard: true}
	m := &predict{answer: completeDecision()}
	b, s := replayFixture(t, path, im, m, &allow)
	if err := b.Message(ctx, im.source); err == nil {
		t.Fatal("failing Feishu send was acknowledged as delivered")
	}
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b, s = replayFixture(t, path, im, m, &allow)
	im.failCard, allow = false, false
	if err := b.Message(ctx, im.source); err != nil || len(im.cards) != 0 {
		t.Fatal("revoked actor received retry", err)
	}
	allow = true
	m.answer.Fields.Title = "不应覆盖原字段"
	for i := 0; i < 2; i++ {
		if err := b.Message(ctx, im.source); err != nil {
			t.Fatal(err)
		}
	}
	if m.calls != 1 || len(im.cards) != 1 || !strings.Contains(im.cards[0].Text, "修复导出") || strings.Contains(im.cards[0].Text, "不应覆盖") {
		t.Fatalf("retry did not reuse the saved draft exactly once: extractions=%d cards=%d", m.calls, len(im.cards))
	}
	tickets, err := s.List(ctx, "owner", "work")
	if err != nil || len(tickets) != 0 {
		t.Fatal("retry must leave ticket creation to the owner", tickets, err)
	}
}

func TestFailedAnchorWriteRollsBackReplyEdit(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{source: sourceMessage()}
	m := &predict{answer: model.Decision{IsRequest: true, Fields: core.Fields{Title: "修复导出"}}}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), im, m, &allow)
	if err := b.Message(ctx, im.source); err != nil {
		t.Fatal(err)
	}
	baseline, err := s.Linked(ctx, "group", "owner", "m1")
	if err != nil {
		t.Fatal(err)
	}
	// Fail after the draft update but before the reply anchor can be stored.
	if _, err = s.DB.Exec("CREATE TRIGGER test_interrupted BEFORE INSERT ON conversations WHEN NEW.anchor='m2' BEGIN SELECT RAISE(ABORT,'test interruption'); END"); err != nil {
		t.Fatal(err)
	}
	reply := im.source
	reply.EventID, reply.MessageID, reply.ReplyToID, reply.Text = "e2", "m2", "m1", "补充验收条件"
	reply.MentionOpenIDs = nil
	m.answer = completeDecision()
	if err := b.Message(ctx, reply); err == nil {
		t.Fatal("storage interruption was swallowed")
	}
	now, err := s.Linked(ctx, "group", "owner", "m1")
	if err != nil || now.Revision != baseline.Revision || now.Fields != baseline.Fields || len(im.cards) != 0 {
		t.Fatalf("draft partially advanced without its source: revision=%d err=%v", now.Revision, err)
	}
	if _, err := s.DB.Exec("DROP TRIGGER test_interrupted"); err != nil {
		t.Fatal(err)
	}
	if err := b.Message(ctx, reply); err != nil || len(im.cards) != 1 {
		t.Fatal("reply could not be retried after rollback", err)
	}
	now, err = s.Linked(ctx, "group", "owner", "m2")
	if err != nil || now.ID != baseline.ID || now.Revision != baseline.Revision+1 {
		t.Fatalf("retry did not apply one revision: %+v %v", now, err)
	}
}

func TestSupersededPromptIsNotResent(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{source: sourceMessage(), failCard: true}
	m := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), im, m, &allow)
	if err := b.Message(ctx, im.source); err == nil {
		t.Fatal("fixture should leave an unsent prompt")
	}
	im.failCard = false
	reply := im.source
	reply.EventID, reply.MessageID, reply.ReplyToID, reply.Text = "e2", "m2", "m1", "需要导出两种格式"
	reply.MentionOpenIDs = nil
	m.answer.Fields.Acceptance = "能下载 CSV、PDF"
	if err := b.Message(ctx, reply); err != nil {
		t.Fatal(err)
	}
	m.answer.Fields.Acceptance = "过时的结果"
	if err := b.Message(ctx, im.source); err != nil || m.calls != 2 || len(im.cards) != 1 {
		t.Fatalf("old pending prompt resurfaced: calls=%d cards=%d %v", m.calls, len(im.cards), err)
	}
	d, err := s.Linked(ctx, "group", "owner", "m1")
	if err != nil || d.Revision != 2 || d.Fields.Acceptance != "能下载 CSV、PDF" {
		t.Fatal("old delivery replaced the newer revision", d, err)
	}
}

type extractionFunc func(context.Context, string, core.Fields) (model.Decision, error)

func (f extractionFunc) Extract(ctx context.Context, text string, initial core.Fields) (model.Decision, error) {
	return f(ctx, text, initial)
}

func TestConcurrentHumanEditIsNotOverwritten(t *testing.T) {
	ctx := t.Context()
	allow := true
	im := &replayIM{source: sourceMessage()}
	m := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "work.db"), im, m, &allow)
	if err := b.Message(ctx, im.source); err != nil {
		t.Fatal(err)
	}
	draft, err := s.Linked(ctx, "group", "owner", "m1")
	if err != nil {
		t.Fatal(err)
	}
	human := draft.Fields
	human.Acceptance = "人工已改为交付 PDF"
	b.Model = extractionFunc(func(ctx context.Context, _ string, _ core.Fields) (model.Decision, error) {
		_, err := s.Edit(ctx, draft.ID, "owner", human)
		return completeDecision(), err
	})
	reply := im.source
	reply.EventID, reply.MessageID, reply.ReplyToID, reply.Text = "e2", "m2", "m1", "补充需求"
	reply.MentionOpenIDs = nil
	if err := b.Message(ctx, reply); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("stale extracted fields were accepted: %v", err)
	}
	d, err := s.Draft(ctx, draft.ID, "owner")
	if err != nil || d.Fields != human || d.Revision != draft.Revision+1 || len(im.cards) != 1 {
		t.Fatalf("concurrent edit not retained: revision=%d cards=%d %v", d.Revision, len(im.cards), err)
	}
}
