package intake

import (
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/feishu"
)

func TestBotOnlyCanConfirmWithoutWebLinks(t *testing.T) {
	allow := true
	im := &replayIM{}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "bot-only.db"), im, &predict{answer: completeDecision()}, &allow)
	b.PublicURL = ""
	m := sourceMessage()
	if err := b.Message(t.Context(), m); err != nil || len(im.cards) != 1 {
		t.Fatal("missing confirmation card", err)
	}
	card := im.cards[0]
	if strings.Contains(card.Text, "/draft/") {
		t.Fatal("unexpected inactive link")
	}
	toast, err := b.Card(t.Context(), feishu.CardAction{TenantKey: m.TenantKey, ChatID: m.ChatID, OperatorOpenID: m.SenderOpenID, Value: card.Buttons[0].Value})
	if err != nil || !strings.Contains(toast, "#1") {
		t.Fatal("confirm with web disabled", toast, err)
	}
	items, err := s.List(t.Context(), "owner", "work")
	if err != nil || len(items) != 1 {
		t.Fatal("Bot-only confirmation was not stored", err)
	}
}

func TestBotOnlyDoesNotSuggestUnavailableWebForm(t *testing.T) {
	allow := true
	im := &replayIM{}
	b, _ := replayFixture(t, filepath.Join(t.TempDir(), "bot-only.db"), im, &predict{}, &allow)
	b.PublicURL = ""
	b.Model = nil
	if err := b.Message(t.Context(), sourceMessage()); err != nil || len(im.messages) != 1 || strings.Contains(im.messages[0], "/new?") || !strings.Contains(im.messages[0], "未启用") {
		t.Fatal("incorrect Bot-only fallback", im.messages, err)
	}
}
