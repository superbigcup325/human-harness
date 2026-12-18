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

// startReference runs the actual template. An optional test fixture changes only
// its synthetic in-memory records, not the HTTP handler or authentication.
func startReference(t *testing.T, ctx context.Context, fixture string) (string, *workbenchapi.Client) {
	t.Helper()
	py, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal("reference provider contract test requires Python 3")
	}
	path := filepath.Join("..", "..", "examples", "workbench-provider", "server.py")
	args := []string{"-I", path, "--port", "0"}
	if fixture != "" {
		args = []string{"-I", "-c", "import runpy,sys\nm=runpy.run_path(sys.argv[1])\n" + fixture + "\nsys.argv=[sys.argv[1],'--port','0']\nm['main']()", path}
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, py, args...)
	cmd.Env = []string{"WORKBENCH_PROVIDER_TOKEN=" + fakeToken}
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		cancel()
		t.Fatal(e)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	line, e := bufio.NewReader(pipe).ReadString('\n')
	if e != nil {
		t.Fatal(e)
	}
	origin := strings.TrimSpace(line)
	c, e := workbenchapi.New(origin, fakeToken)
	if e != nil {
		t.Fatal(e)
	}
	return origin, c
}

// Cross-language check: run the documented, unmodified standalone Python server
// on an ephemeral loopback port and use the production HTTP client against it.
func TestReferenceProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	origin, c := startReference(t, ctx, "")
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
	wrong, e := workbenchapi.New(origin, strings.Repeat("z", 32))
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

// Task IDs are project-scoped, and valid IDs may contain a literal dot.
// Fetch complete one-record pages through the same wire client as the Bot.
func TestReferenceProviderCompositeWorkPagination(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	_, c := startReference(t, ctx, `
def row(pid,wid,owner):
    return {"project_id":pid,"id":wid,"assignee":owner,"title":"Task","status":"todo"}
m["WORK"][:] = [row("sample","10","ou_demo"), row("ops","10","ou_demo"), row("sample","20","ou_demo"),
                row("sample","build.1","ou_other"), row("sample","next","ou_other")]
`)
	for _, tc := range []struct {
		owner string
		want  []string
	}{
		{"ou_demo", []string{"ops/10", "sample/10", "sample/20"}},
		{"ou_other", []string{"sample/build.1", "sample/next"}},
	} {
		t.Run(tc.owner, func(t *testing.T) {
			q := workbenchapi.Request{Subject: workbenchapi.Subject{Tenant: "demo-tenant", AppID: "demo-app", OpenID: tc.owner}, ProjectIDs: []string{"sample", "ops"}, Limit: 1}
			var got []string
			var firstCursor string
			for {
				p, e := c.Query(ctx, workbenchapi.Work, q)
				if e != nil {
					t.Fatalf("page %d: %v", len(got)+1, e)
				}
				if len(p.Work) != 1 || len(got) >= len(tc.want) {
					t.Fatal("missing or repeated page")
				}
				got = append(got, p.Work[0].Project+"/"+p.Work[0].ID)
				if p.Next == "" {
					break
				}
				if len(got) == 1 {
					firstCursor = p.Next
				}
				q.Cursor = p.Next
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("complete pages: got %v, want %v", got, tc.want)
			}
			// Neither a different operation nor an unknown position silently
			// returns an empty last page or the beginning of another query.
			q.Cursor = firstCursor
			if _, err := c.Query(ctx, workbenchapi.Projects, q); workbenchapi.ClassifyFailure(err) != workbenchapi.FailureQuery {
				t.Fatalf("cursor from /work reused for /projects: %v", err)
			}
			q.Cursor = "no_such_position"
			if _, err := c.Query(ctx, workbenchapi.Work, q); workbenchapi.ClassifyFailure(err) != workbenchapi.FailureQuery {
				t.Fatalf("stale cursor: %v", err)
			}
		})
	}
}
