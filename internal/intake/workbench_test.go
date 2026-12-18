package intake

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/workbenchapi"
)

type routedIM struct {
	messenger
	chats []string
}

func (r *routedIM) SendText(ctx context.Context, chat, v string) error {
	r.chats = append(r.chats, chat)
	return r.messenger.SendText(ctx, chat, v)
}
func TestBotWorkbenchEndToEnd(t *testing.T) {
	ctx := t.Context()
	member := true
	var membershipErr error
	coreSvc, e := core.Open(filepath.Join(t.TempDir(), "bot.db"), []core.Project{{ID: "team", Name: "Team", ChatID: "bound-group", Membership: "chat"}, {ID: "private", Name: "Private", Membership: "list", Members: []string{"other"}}, {ID: "not-configured", Name: "Local only", Membership: "list", Members: []string{"user"}}}, func(_ context.Context, chat, actor string) (bool, error) {
		return chat == "bound-group" && actor == "user" && member, membershipErr
	})
	if e != nil {
		t.Fatal(e)
	}
	defer coreSvc.DB.Close()
	var requests []workbenchapi.Request
	var paths []string
	var failureStatus atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q workbenchapi.Request
		if e := json.NewDecoder(r.Body).Decode(&q); e != nil {
			t.Error(e)
		}
		requests = append(requests, q)
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if status := failureStatus.Load(); status != 0 {
			w.WriteHeader(int(status))
			_, _ = w.Write([]byte("internal sensitive text"))
			return
		}
		if r.URL.Path == "/workbench/v1/projects" {
			_, _ = w.Write([]byte(`{"items":[{"id":"team","name":"Team"}],"next_cursor":"next"}`))
		} else {
			_, _ = w.Write([]byte(`{"items":[{"id":"42","project_id":"team","assignee":"user","status":"todo","title":"核对需求"}]}`))
		}
	}))
	defer provider.Close()
	p, e := workbenchapi.New(provider.URL, strings.Repeat("x", 32))
	if e != nil {
		t.Fatal(e)
	}
	im := &routedIM{}
	m := &predict{}
	bot := &Bot{IM: im, Core: coreSvc, Model: m, Tenant: "ten", OpenID: "bot", Queries: &WorkbenchQueries{Provider: p, AppID: "app", ProjectIDs: []string{"private", "team"}}}
	event := feishu.Message{EventID: "e", TenantKey: "ten", SenderOpenID: "user", MessageID: "m", ChatID: "dm", ChatType: "p2p"}
	send := func(text string) {
		t.Helper()
		event.Text = text
		if e := bot.Message(ctx, event); e != nil {
			t.Fatal(e)
		}
	}
	last := func() string { return im.messages[len(im.messages)-1] }
	send("/projects")
	if len(requests) != 1 || !slices.Equal(requests[0].ProjectIDs, []string{"team"}) || requests[0].Subject != (workbenchapi.Subject{Tenant: "ten", AppID: "app", OpenID: "user"}) || !strings.Contains(last(), "/projects next") || im.chats[0] != "dm" {
		t.Fatalf("identity, scope or page: %+v %+v", requests, im.messages)
	}
	send("/work")
	if len(requests) != 2 || paths[1] != "/workbench/v1/work" || !strings.Contains(last(), "核对需求") {
		t.Fatal("work not delivered")
	}
	send("/work https://bad.invalid")
	if len(requests) != 2 || !strings.Contains(last(), "用法") {
		t.Fatal("accepted arbitrary destination")
	}
	event.ChatType = "group"
	event.ChatID = "bound-group"
	send("/projects")
	if len(requests) != 2 || im.chats[len(im.chats)-1] != "bound-group" || !strings.Contains(last(), "私聊") || strings.Contains(last(), "Team") {
		t.Fatal("group queried provider or got private results")
	}
	n := len(im.messages)
	event.ChatID = "unbound"
	send("/work")
	if len(im.messages) != n {
		t.Fatal("replied in an unbound group")
	}
	event.ChatType = "p2p"
	event.ChatID = "dm"
	member = false
	send("/projects next")
	if len(requests) != 2 || !strings.Contains(last(), "没有") {
		t.Fatal("revoked membership reached upstream")
	}
	member = true
	membershipErr = errors.New("lookup unavailable")
	send("/work")
	if len(requests) != 2 || !strings.Contains(last(), "无法确认") {
		t.Fatal("membership failure did not fail closed")
	}
	membershipErr = nil
	beforeFailures := len(requests)
	for _, tc := range []struct {
		status        int
		command, want string
	}{
		{400, "/projects next", "从第一页重新查询"},
		{400, "/projects", "检查接入配置"},
		{401, "/work", "凭据未通过"},
		{403, "/work", "账号映射和项目权限"},
		{429, "/work", "过于频繁"},
		{503, "/work", "暂时无法"},
		{418, "/work", "不符合接口约定"},
	} {
		failureStatus.Store(int32(tc.status))
		send(tc.command)
		if strings.Contains(last(), "sensitive") || !strings.Contains(last(), tc.want) {
			t.Fatalf("provider status %d: wrong advice or response leak: %q", tc.status, last())
		}
	}
	if len(requests) != beforeFailures+7 {
		t.Fatal("failed query was unexpectedly retried")
	}
	n = len(im.messages)
	checked := len(requests)
	event.TenantKey = "foreign"
	send("/work")
	if len(im.messages) != n || len(requests) != checked {
		t.Fatal("untrusted event queried provider")
	}
	event.TenantKey = "ten"
	bot.Queries = nil
	send("/projects")
	if !strings.Contains(last(), "尚未接入") || m.calls != 0 || len(im.cards) != 0 {
		t.Fatal("query fell through to model or creation")
	}
	for _, table := range []string{"tickets", "drafts", "records", "intake", "conversations"} {
		var n int
		if e := coreSvc.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatalf("unexpected %s rows: %d %v", table, n, e)
		}
	}
}
