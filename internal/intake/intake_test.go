package intake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

type predict struct {
	calls  int
	answer model.Decision
}

func (m *predict) Extract(_ context.Context, _ string, _ core.Fields) (model.Decision, error) {
	m.calls++
	return m.answer, nil
}

type messenger struct {
	messages []string
	cards    []feishu.Card
}

func (m *messenger) SendText(_ context.Context, _ string, v string) error {
	m.messages = append(m.messages, v)
	return nil
}
func (m *messenger) SendCard(_ context.Context, _ string, v feishu.Card) error {
	m.cards = append(m.cards, v)
	return nil
}
func (m *messenger) GetMessage(_ context.Context, id string) (feishu.Message, error) {
	return feishu.Message{SenderOpenID: "owner", TenantKey: "t", MessageID: id, ChatID: "group"}, nil
}
func TestIntakeRequiresExplicitSignalAndUserConfirmation(t *testing.T) {
	ctx := context.Background()
	s, e := core.Open(filepath.Join(t.TempDir(), "intake.db"), []core.Project{{ID: "work", Name: "work", ChatID: "group", Membership: "list", Members: []string{"owner", "other"}}, {ID: "private", Name: "private", ChatID: "restricted", Membership: "list", Members: []string{"owner"}, NoExternalModel: true}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	im := &messenger{}
	m := &predict{answer: model.Decision{IsRequest: true, Fields: core.Fields{Title: "修复导出", Description: "按钮无响应"}}}
	b := Bot{Core: s, IM: im, Model: m, Tenant: "t", OpenID: "bot", PublicURL: "https://example.invalid"}
	event := feishu.Message{EventID: "1", MessageID: "m1", ChatID: "group", ChatType: "group", SenderOpenID: "owner", TenantKey: "t", Text: "修复导出"}
	if e = b.Message(ctx, event); e != nil || m.calls != 0 {
		t.Fatalf("unsolicited called model: %v", e)
	}
	event.MentionOpenIDs = []string{"bot"}
	if e = b.Message(ctx, event); e != nil || m.calls != 1 || len(im.messages) != 1 || !strings.Contains(im.messages[0], "截止") {
		t.Fatalf("clarification %#v %v", im.messages, e)
	}
	m.answer.Fields = core.Fields{Title: "修复导出", Description: "按钮无响应", Priority: "P1", Due: "不限", Acceptance: "下载文件"}
	event.EventID, event.MessageID, event.ReplyToID, event.Text = "2", "m2", "m1", "P1，不限，能下载文件"
	event.MentionOpenIDs = nil
	if e = b.Message(ctx, event); e != nil || len(im.cards) != 1 {
		t.Fatalf("missing card: %v", e)
	}
	if xs, _ := s.List(ctx, "owner", "work"); len(xs) != 0 {
		t.Fatal("created before confirmation")
	}
	args := feishu.CardAction{TenantKey: "t", ChatID: "group", OperatorOpenID: "other", Value: im.cards[0].Buttons[0].Value}
	if out, _ := b.Card(ctx, args); !strings.Contains(out, "提出者") {
		t.Fatal(out)
	}
	args.OperatorOpenID = "owner"
	for i := 0; i < 2; i++ {
		if out, e := b.Card(ctx, args); e != nil || !strings.Contains(out, "#1") {
			t.Fatal(out, e)
		}
	}
	if xs, _ := s.List(ctx, "owner", "work"); len(xs) != 1 {
		t.Fatal("idempotency failed")
	}
	if _, audit, err := s.Get(ctx, "owner", 1); err != nil || len(audit) != 1 || audit[0].Kind != "create" {
		t.Fatalf("expected one creation audit: %#v %v", audit, err)
	}
	event.EventID, event.MessageID, event.ReplyToID, event.ChatID, event.Text = "3", "m3", "", "restricted", "敏感需求"
	event.MentionOpenIDs = []string{"bot"}
	n := m.calls
	if e = b.Message(ctx, event); e != nil || m.calls != n || !strings.Contains(im.messages[len(im.messages)-1], "手动建单") {
		t.Fatal("restricted project sent data")
	}
}
