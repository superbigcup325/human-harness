package intake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/richtext"
)

func TestHelpRespectsChannelAndNeverCallsModel(t *testing.T) {
	allow := true
	im := &replayIM{}
	m := &predict{}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "help.db"), im, m, &allow)
	msg := sourceMessage()
	msg.Text = "/help"
	run := func() {
		t.Helper()
		if err := b.Message(t.Context(), msg); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if len(im.messages) != 1 || !strings.Contains(im.messages[0], "@Bot /ticket") || strings.Contains(im.messages[0], "项目ID") {
		t.Fatal(im.messages)
	}
	msg.MentionOpenIDs = nil
	run()
	msg.MentionOpenIDs = []string{"bot"}
	msg.ChatID = "unbound"
	run()
	msg.ChatID = "group"
	msg.SenderOpenID = "other"
	run()
	if len(im.messages) != 1 {
		t.Fatal("unexpected group help", im.messages)
	}
	msg.ChatType = "p2p"
	msg.ChatID = "dm"
	msg.SenderOpenID = "owner"
	b.HelpPrivateProject = "work"
	run()
	if len(im.messages) != 2 || !strings.Contains(im.messages[1], "/ticket work") || !strings.Contains(im.messages[1], "暂不可用") {
		t.Fatal(im.messages)
	}
	b.Queries = &WorkbenchQueries{}
	run()
	if len(im.messages) != 3 || !strings.Contains(im.messages[2], "/work：查分配给你的工作") {
		t.Fatal(im.messages)
	}
	if handled, err := b.helpCommand(t.Context(), feishu.Message{Text: "/help"}, true); !handled || err != nil {
		t.Fatal(handled, err)
	}
	if m.calls != 0 || len(im.cards) != 0 {
		t.Fatal("help used model or card")
	}
	for _, table := range []string{"drafts", "tickets", "records", "intake"} {
		var n int
		if err := s.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("help changed %s: %v %d", table, err, n)
		}
	}
}

type richMessenger struct {
	messenger
	chat  string
	reply richtext.Message
}

func (im *richMessenger) SendRich(_ context.Context, chat string, m richtext.Message) error {
	im.chat, im.reply = chat, m
	return nil
}

func TestHelpUsesRichTransportWhenAvailable(t *testing.T) {
	allow := true
	b, _ := replayFixture(t, filepath.Join(t.TempDir(), "rich.db"), &replayIM{}, &predict{}, &allow)
	im := &richMessenger{}
	b.IM = im
	msg := sourceMessage()
	msg.Text = "/help"
	if err := b.Message(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if im.chat != msg.ChatID || len(im.messages) != 0 || len(im.reply) == 0 || !im.reply[0][0].Bold || !strings.Contains(im.reply.String(), "@Bot /ticket") {
		t.Fatalf("unexpected reply: %+v", im)
	}
}
