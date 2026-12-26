package intake

import (
	"context"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/memory"
)

func TestMemoryCommand(t *testing.T) {
	db, err := core.Open(":memory:", []core.Project{{ID: "a", ChatID: "ga", Name: "A", Membership: "list", Leads: []string{"lead"}, NoExternalModel: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	svc, err := memory.New(db, memory.Config{Enabled: true}, map[string]memory.Policy{"a": {Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	im := &messenger{}
	b := Bot{Core: db, IM: im, Memory: svc, Tenant: "t", OpenID: "bot"}
	m := feishu.Message{TenantKey: "t", ChatType: "group", ChatID: "ga", MessageID: "m", EventID: "e", SenderOpenID: "lead", Text: "/memory add decision 仅查绑定工作台"}
	send := func() {
		if e := b.Message(context.Background(), m); e != nil {
			t.Fatal(e)
		}
	}
	send()
	if len(im.messages) > 0 {
		t.Fatal(im.messages)
	}
	m.MentionOpenIDs = []string{"bot"}
	send()
	if len(im.messages) != 1 {
		t.Fatal(im.messages)
	}
	_, m.Text, _ = strings.Cut(im.messages[0], "发送 ")
	send()
	m.Text = "查记忆 工作台"
	send()
	if !strings.Contains(im.messages[len(im.messages)-1], "仅查绑定") {
		t.Fatal(im.messages)
	}
}
