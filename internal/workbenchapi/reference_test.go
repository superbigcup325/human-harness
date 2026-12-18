package workbenchapi_test

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/workbenchapi"
	"testing"
	"time"
)

const fakeToken = "synthetic-reference-token-not-a-production-secret"

type capture struct{ texts []string }

func (m *capture) SendText(_ context.Context, chat, text string) error {
	if chat != "demo-private-chat" {
		return errors.New("unexpected destination")
	}
	m.texts = append(m.texts, text)
	return nil
}
func (*capture) SendCard(context.Context, string, feishu.Card) error {
	return errors.New("query must not send a card")
}
func (*capture) GetMessage(context.Context, string) (feishu.Message, error) {
	return feishu.Message{}, errors.New("query must not fetch messages")
}

// Cross-language check: run the documented, unmodified standalone Python server
// on an ephemeral loopback port and use the production HTTP client against it.
func TestReferenceProvider(t *testing.T) {
	py, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal("reference provider contract test requires Python 3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-I", filepath.Join("..", "..", "examples", "workbench-provider", "server.py"), "--port", "0")
	cmd.Env = []string{"WORKBENCH_PROVIDER_TOKEN=" + fakeToken}
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	line, e := bufio.NewReader(pipe).ReadString('\n')
	if e != nil {
		t.Fatal(e)
	}
	c, e := workbenchapi.New(strings.TrimSpace(line), fakeToken)
	if e != nil {
		t.Fatal(e)
	}
	q := workbenchapi.Request{Subject: workbenchapi.Subject{Tenant: "demo-tenant", AppID: "demo-app", OpenID: "ou_demo"}, ProjectIDs: []string{"sample", "ops"}}
	q.ProjectIDs = append(q.ProjectIDs, "private")
	q.Limit = 1
	a, e := c.Query(ctx, workbenchapi.Projects, q)
	if e != nil || len(a.Projects) != 1 || a.Projects[0].ID != "ops" || a.Next == "" {
		t.Fatalf("first projects: %+v %v", a, e)
	}
	q.Cursor = a.Next
	b, e := c.Query(ctx, workbenchapi.Projects, q)
	if e != nil || len(b.Projects) != 1 || b.Projects[0].ID != "sample" || b.Next != "" {
		t.Fatalf("second projects or ACL: %+v %v", b, e)
	}
	q.Cursor = ""
	q.Limit = 10
	p, e := c.Query(ctx, workbenchapi.Work, q)
	if e != nil || len(p.Work) != 2 {
		t.Fatalf("assigned work: %+v %v", p, e)
	}
	var ids []string
	for _, x := range p.Work {
		ids = append(ids, x.ID)
	}
	if !slices.Equal(ids, []string{"10", "11"}) {
		t.Fatalf("unexpected records: %v", ids)
	}
	q.ProjectIDs = []string{"sample"}
	q.Subject.OpenID = "ou_other"
	p, e = c.Query(ctx, workbenchapi.Work, q)
	if e != nil || len(p.Work) != 1 || p.Work[0].ID != "12" {
		t.Fatalf("other user: %+v %v", p, e)
	}
	for _, change := range []func(*workbenchapi.Request){func(r *workbenchapi.Request) { r.Subject.Tenant = "other" }, func(r *workbenchapi.Request) { r.Subject.AppID = "other" }, func(r *workbenchapi.Request) { r.Subject.OpenID = "unknown" }} {
		r := q
		change(&r)
		if _, e = c.Query(ctx, workbenchapi.Work, r); e == nil || !strings.Contains(e.Error(), "403") {
			t.Errorf("unknown identity: %v", e)
		}
	}
	wrong, e := workbenchapi.New(strings.TrimSpace(line), strings.Repeat("z", 32))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = wrong.Query(ctx, workbenchapi.Projects, q); e == nil || !strings.Contains(e.Error(), "401") {
		t.Errorf("invalid service credential: %v", e)
	}
	// Deliver the same real provider's data through the actual Bot command handler.
	service, e := core.Open(filepath.Join(t.TempDir(), "reference.db"), []core.Project{{ID: "sample", Name: "Sample", Membership: "list", Members: []string{"ou_demo"}}, {ID: "ops", Name: "Operations", Membership: "list", Members: []string{"ou_demo"}}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer service.DB.Close()
	messenger := &capture{}
	bot := intake.Bot{Core: service, IM: messenger, Tenant: "demo-tenant", OpenID: "ou_bot", Queries: &intake.WorkbenchQueries{Provider: c, AppID: "demo-app", ProjectIDs: []string{"sample", "ops"}}}
	m := feishu.Message{TenantKey: "demo-tenant", SenderOpenID: "ou_demo", ChatID: "demo-private-chat", ChatType: "p2p", EventID: "e", MessageID: "m"}
	for _, command := range []string{"/projects", "/work"} {
		m.Text = command
		if e := bot.Message(ctx, m); e != nil {
			t.Fatal(e)
		}
	}
	if len(messenger.texts) != 2 || !strings.Contains(messenger.texts[0], "示例项目") || !strings.Contains(messenger.texts[1], "检查部署清单") || strings.Contains(messenger.texts[1], "同事的任务") || strings.Contains(messenger.texts[1], "无权查看") {
		t.Fatalf("unexpected Bot result: %#v", messenger.texts)
	}
}
