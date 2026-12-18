package intake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
)

type historyIM struct {
	*replayIM
	reads       int
	threadCards []feishu.Card
}

func (x *historyIM) DiscussionHistory(_ context.Context, m feishu.Message) ([]feishu.HistoryExcerpt, error) {
	x.reads++
	return []feishu.HistoryExcerpt{{ID: "om_decision", Text: "已定：先发布验收版。"}, {ID: "om_action", Text: "行动：补回归测试。"}}, nil
}
func (x *historyIM) ReplyDiscussionCard(_ context.Context, _ string, c feishu.Card) error {
	x.threadCards = append(x.threadCards, c)
	return nil
}

func TestHistorySummaryReadsOnlyWhenEnabledAndKeepsTopicRepliesLocal(t *testing.T) {
	ok := true
	im := &historyIM{replayIM: &replayIM{}}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "summary.db"), im.replayIM, &predict{}, &ok)
	b.IM = im
	m := sourceMessage()
	m.Text = "总结刚才的讨论！"
	m.ThreadID = "omt_topic"
	if err := b.Message(t.Context(), m); err != nil || im.reads != 0 {
		t.Fatal("disabled history was invoked", err, im.reads)
	}
	p := s.Projects["work"]
	p.SummaryHistory = true
	s.Projects["work"] = p
	withoutMention := m
	withoutMention.MentionOpenIDs = nil
	if err := b.Message(t.Context(), withoutMention); err != nil || im.reads != 0 {
		t.Fatal("ordinary chatter reached history", err, im.reads)
	}
	for i := 0; i < 2; i++ {
		if err := b.Message(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	if im.reads != 1 || len(im.cards) != 0 || len(im.threadCards) != 1 || !strings.Contains(im.threadCards[0].Text, "补回归测试") {
		t.Fatal("expected one scoped summary", im.reads, im.cards, im.threadCards)
	}
	d, err := s.DiscussionByMessage(t.Context(), "owner", "work", core.DiscussionSource{Tenant: m.TenantKey, Chat: m.ChatID, Message: m.MessageID})
	if err != nil || d.Notes.History == nil || len(d.Notes.History.Messages) != 2 {
		t.Fatal("missing history provenance", d, err)
	}
	m.Text = "/summary show " + d.ID
	m.MessageID = "other"
	m.ThreadID = "omt_other"
	if err := b.Message(t.Context(), m); err != nil || len(im.threadCards) != 1 || len(im.cards) != 0 {
		t.Fatal("cross-thread summary leaked", err)
	}
}
