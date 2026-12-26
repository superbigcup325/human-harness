package intake

import (
	"context"
	"errors"
	"strings"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

type discussionHistoryReader interface {
	DiscussionHistory(context.Context, feishu.Message) ([]feishu.HistoryExcerpt, error)
}

type discussionThreadReplier interface {
	ReplyDiscussionCard(context.Context, string, feishu.Card) error
}

func (b *Bot) shareDiscussion(ctx context.Context, m feishu.Message, d core.Discussion) error {
	card := discussionCard(d)
	if b.Memory.Enabled(d.Project, "group.discussion") && b.Memory.Enabled(d.Project, "group.record") && len(d.Notes.Decisions) > 0 && contains(m.MentionOpenIDs, b.OpenID) {
		card.Text += "\n如需保存决定，项目负责人请在本群 @Bot /memory add decision 正文，核对后确认。"
	}
	if h := d.Notes.History; h != nil && h.Thread != "" {
		if h.Thread != m.ThreadID {
			return b.IM.SendText(ctx, m.ChatID, "这份总结只在原话题内展示。")
		}
		replier, ok := b.IM.(discussionThreadReplier)
		if !ok {
			return errors.New("feishu: topic replies are unavailable")
		}
		return replier.ReplyDiscussionCard(ctx, m.MessageID, card)
	}
	return b.IM.SendCard(ctx, m.ChatID, card)
}

// Keep only bounded, usable evidence, most recent first for budget selection.
// The original order is restored before classification.
func historyInput(thread string, excerpts []feishu.HistoryExcerpt) (string, *core.DiscussionHistory) {
	h := &core.DiscussionHistory{Thread: thread}
	var blocks []string
	n, size := 0, 0
	for i := len(excerpts) - 1; i >= 0 && len(blocks) < feishu.HistoryLimit; i-- {
		e := excerpts[i]
		if e.ID == "" || IsDiscussionCommand(e.Text) || strings.HasPrefix(strings.TrimSpace(e.Text), "/") {
			continue
		}
		text := model.HistorySummaryExcerpt(e.Text)
		if text == "" {
			continue
		}
		count := 1 + strings.Count(text, "\n")
		if n+count > 40 || size+len(text)+1 > 12000 {
			break
		}
		blocks = append(blocks, text)
		h.Messages = append(h.Messages, e.ID)
		n += count
		size += len(text) + 1
	}
	if len(blocks) == 0 {
		return "", nil
	}
	for i, j := 0, len(blocks)-1; i < j; i, j = i+1, j-1 {
		blocks[i], blocks[j] = blocks[j], blocks[i]
		h.Messages[i], h.Messages[j] = h.Messages[j], h.Messages[i]
	}
	return strings.Join(blocks, "\n"), h
}
