package intake

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
	"team-workbench-bot/internal/workbenchapi"
)

type textOnlyClassifier struct {
	*predict
	input  []string
	intent model.Intent
}

func (f *textOnlyClassifier) ClassifyIntent(_ context.Context, text string) (model.Intent, error) {
	f.input = append(f.input, text)
	return f.intent, nil
}

type onlyRoute struct {
	req []workbenchapi.Request
	op  []workbenchapi.Operation
}

func (f *onlyRoute) Query(_ context.Context, op workbenchapi.Operation, q workbenchapi.Request) (workbenchapi.Result, error) {
	f.req = append(f.req, q)
	f.op = append(f.op, op)
	return workbenchapi.Result{}, nil
}

func TestNaturalRouteOnlyUsesAuthorizedNamesAndIDs(t *testing.T) {
	ctx := t.Context()
	c, e := core.Open(filepath.Join(t.TempDir(), "router.db"), []core.Project{
		{ID: "ops", Name: "运维", Membership: "list", Members: []string{"user", "one"}},
		{ID: "devops", Name: "Research Desk", Membership: "list", Members: []string{"user"}},
		{ID: "local-only", Name: "No Provider", Membership: "list", Members: []string{"one"}},
		{ID: "secret", Name: "Private Lab", Membership: "list", Members: []string{"other"}},
	}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer c.DB.Close()
	a, b, hidden := &onlyRoute{}, &onlyRoute{}, &onlyRoute{}
	q, e := NewRoutedWorkbench("app", strings.Repeat("x", 32), []ProjectBinding{
		{ID: "ops", Name: "运维", Description: "first-description", Provider: a, RemoteID: "internal-ops", RouteTag: "a.invalid"},
		{ID: "devops", Name: "Research Desk", Description: "second-description", Provider: b, RemoteID: "internal-dev", RouteTag: "b.invalid"},
		{ID: "secret", Name: "Private Lab", Description: "never-disclose-this", Provider: hidden, RemoteID: "internal-secret", RouteTag: "hidden.invalid"},
	})
	if e != nil {
		t.Fatal(e)
	}
	clf := &textOnlyClassifier{predict: &predict{}, intent: model.IntentAssignedWork}
	im := &messenger{}
	bot := &Bot{Core: c, Model: clf, IM: im, Tenant: "ten", OpenID: "bot", Queries: q}
	event := feishu.Message{EventID: "e", MessageID: "m", TenantKey: "ten", ChatType: "p2p", ChatID: "dm", SenderOpenID: "user"}
	send := func(s string) string {
		t.Helper()
		event.Text = s
		if e := bot.Message(ctx, event); e != nil {
			t.Fatal(e)
		}
		return im.messages[len(im.messages)-1]
	}
	reply := send("今天哪些任务分配给了我？")
	if len(a.req)+len(b.req) != 0 || !strings.Contains(reply, "first-description") || !strings.Contains(reply, "second-description") || strings.Contains(reply, "never-disclose") {
		t.Fatal("multi-project choices", reply)
	}
	send("运维有哪些任务？")
	send("Show my devops tasks.")
	send("What's waiting on me in Research Desk?")
	if len(a.req) != 1 || len(b.req) != 2 || !slices.Equal(a.req[0].ProjectIDs, []string{"internal-ops"}) || !slices.Equal(b.req[0].ProjectIDs, []string{"internal-dev"}) {
		t.Fatal("local target selection", a.req, b.req)
	}
	reply = send("运维和 Research Desk 的任务呢？")
	if !strings.Contains(reply, "ops") || !strings.Contains(reply, "Research Desk") || len(a.req) != 1 || len(b.req) != 2 {
		t.Fatal("ambiguous reference fan-out", reply)
	}
	reply = send("what did Private Lab assign to me?")
	if strings.Contains(reply, "Private Lab") || strings.Contains(reply, "never-disclose") || len(hidden.req) != 0 || len(a.req) != 1 || len(b.req) != 2 {
		t.Fatal("unauthorized target", reply)
	}
	event.SenderOpenID = "one"
	send("看一下 devops 的任务")
	if len(a.req) != 1 || len(b.req) != 2 || len(hidden.req) != 0 {
		t.Fatal("inaccessible explicit target fell back to a different project")
	}
	for _, query := range []string{"我有哪些工作？", "查 local-only 分配给我的任务", "No Provider 的工作", "查 typo 的工作"} {
		reply := send(query)
		if len(a.req) != 1 || len(b.req) != 2 || !strings.Contains(reply, "/work ops") {
			t.Fatal("unqualified, unbound or misspelled target must not dispatch", query, reply)
		}
	}
	send("/work")
	if len(a.req) != 2 {
		t.Fatal("unqualified slash command should directly select its sole authorized route")
	}
	clf.intent = model.IntentProjects
	send("我能看哪些项目？")
	if len(a.req) != 2 {
		t.Fatal("listing queried a provider")
	}
	send("看看运维项目")
	if len(a.req) != 3 || a.op[2] != workbenchapi.Projects {
		t.Fatal("named project catalog")
	}
	expect := []string{"今天哪些任务分配给了我？", "运维有哪些任务？", "Show my devops tasks.", "What's waiting on me in Research Desk?", "运维和 Research Desk 的任务呢？", "what did Private Lab assign to me?", "看一下 devops 的任务", "我有哪些工作？", "查 local-only 分配给我的任务", "No Provider 的工作", "查 typo 的工作", "我能看哪些项目？", "看看运维项目"}
	if !slices.Equal(clf.input, expect) || clf.predict.calls != 0 {
		t.Fatal("catalog/route metadata reached the classifier or a query created a draft", clf.input)
	}
	// Removing an inaccessible binding must not change any observable choice.
	all := bot.Queries
	var withoutHidden []ProjectBinding
	for _, p := range all.directory.ordered {
		if p.ID != "secret" {
			withoutHidden = append(withoutHidden, p)
		}
	}
	absent, e := NewRoutedWorkbench("app", strings.Repeat("x", 32), withoutHidden)
	if e != nil {
		t.Fatal(e)
	}
	clf.intent = model.IntentAssignedWork
	for _, tc := range []struct {
		text  string
		calls int
	}{
		{"/work secret", 0}, {"Private Lab 的工作", 0}, {"运维和 Private Lab 的工作", 1},
	} {
		bot.Queries = all
		before := len(a.req)
		present := send(tc.text)
		if len(a.req)-before != tc.calls {
			t.Fatal("hidden binding changed dispatch", tc.text)
		}
		bot.Queries = absent
		before = len(a.req)
		missing := send(tc.text)
		if present != missing || len(a.req)-before != tc.calls || len(hidden.req) != 0 {
			t.Fatal("inaccessible and absent must be indistinguishable", tc.text, present, missing)
		}
	}

}

func TestCursorSurvivesRestartButNotScopeOrRouteChange(t *testing.T) {
	now := scopedCursors{[]byte(strings.Repeat("1", 32))}
	restarted := scopedCursors{[]byte(strings.Repeat("1", 32))}
	sub := workbenchapi.Subject{Tenant: "t", AppID: "a", OpenID: "u"}
	p := ProjectBinding{ID: "local", RemoteID: "remote", RouteTag: "provider\x00origin\x00paths"}
	scope := pageScope(sub, workbenchapi.Work, p)
	raw := strings.Repeat("a", 128)
	token := now.seal(scope, raw)
	if got, ok := restarted.open(scope, token); !ok || got != raw {
		t.Fatal("valid maximum-length cursor failed")
	}
	for k := range scope {
		other := scope
		other[k] += "new"
		if _, ok := restarted.open(other, token); ok {
			t.Fatalf("accepted changed scope dimension %d", k)
		}
	}
	for _, bad := range []string{"", raw, "https://fake.invalid", token + ".", strings.Repeat("z", 217), token[1:]} {
		if _, ok := restarted.open(scope, bad); ok {
			t.Fatal("accepted invalid cursor")
		}
	}
}
