package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/workbenchapi"
)

const debugTestToken = "debug-http-only-fixture-token-0123456"

func TestDebugBotMockScenarios(t *testing.T) {
	var aCalls, bCalls atomic.Int64
	var failB atomic.Bool
	makeProvider := func(id, path, token string, calls *atomic.Int64, fail *atomic.Bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var q workbenchapi.Request
			if r.Method != http.MethodPost || r.URL.Path != path || r.Header.Get("Authorization") != "Bearer "+token ||
				json.NewDecoder(r.Body).Decode(&q) != nil || len(q.ProjectIDs) != 1 || q.ProjectIDs[0] != id ||
				q.Subject != (workbenchapi.Subject{Tenant: debugTenant, AppID: debugApp, OpenID: debugMember}) {
				t.Errorf("wrong receiver, credentials, scope or fixture identity for %s: %+v", id, q)
				w.WriteHeader(403)
				return
			}
			if fail != nil && fail.Load() {
				http.Error(w, "mock-private-upstream-body", 503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			next := ""
			if q.Cursor == "" {
				next = "page-two"
			}
			if q.Cursor != "" && q.Cursor != "page-two" {
				t.Errorf("unexpected raw provider cursor")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []workbenchapi.Item{
				{ID: "item", Project: id, Title: "Fixture result for " + id, Status: "todo", Assignee: debugMember},
			}, "next_cursor": next})
		}))
	}
	ta, tb := strings.Repeat("a", 32), strings.Repeat("b", 32)
	a := makeProvider("REMOTE_A", "/tenant/a/assigned", ta, &aCalls, nil)
	defer a.Close()
	b := makeProvider("REMOTE_B", "/workbench/v1/work", tb, &bCalls, &failB)
	defer b.Close()
	t.Setenv("WORKBENCH_PROVIDER_DEBUG_ALPHA_TOKEN", ta)
	t.Setenv("WORKBENCH_PROVIDER_DEBUG_BETA_TOKEN", tb)
	var c Config
	if err := json.Unmarshal([]byte(`{
  "tenant":"debug-tenant","feishu":{"app_id":"debug-app","bot_open_id":"ou_debug_bot"},
  "projects":[
   {"id":"alpha","name":"Alpha","description":"Alpha description","chat_id":"oc_debug_alpha","membership":"list","members":["ou_debug_user"],"summary_history":true,"workbench_provider_id":"a","workbench_project_id":"REMOTE_A"},
   {"id":"beta","name":"Beta","description":"Beta description","chat_id":"oc_debug_beta","membership":"list","members":["ou_debug_user"],"workbench_provider_id":"b","workbench_project_id":"REMOTE_B"},
   {"id":"hidden","name":"Hidden project","description":"Hidden description","membership":"list","workbench_provider_id":"a","workbench_project_id":"REMOTE_HIDDEN"}
  ],
  "workbench_providers":{"a":{"token_env":"WORKBENCH_PROVIDER_DEBUG_ALPHA_TOKEN","path_prefix":"/tenant/a","paths":{"work":"/assigned"}},"b":{"token_env":"WORKBENCH_PROVIDER_DEBUG_BETA_TOKEN"}}
 }`), &c); err != nil {
		t.Fatal(err)
	}
	pa, pb := c.WorkbenchProviders["a"], c.WorkbenchProviders["b"]
	pa.Origin, pb.Origin = a.URL, b.URL
	c.WorkbenchProviders["a"], c.WorkbenchProviders["b"] = pa, pb
	if err := debugConfig(c); err != nil {
		t.Fatal(err)
	}
	queries, err := c.workbenchQueries(strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := core.Open(filepath.Join(t.TempDir(), "fixture.db"), c.coreProjects(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.DB.Close()
	bot := &intake.Bot{Core: svc, IM: debugTransport{}, Model: debugModel{}, Queries: queries, Tenant: debugTenant, OpenID: debugBot, PublicURL: "https://workbench.example.invalid"}
	api := httptest.NewServer(newDebugHandler(debugTestToken, bot, svc))
	defer api.Close()

	call := func(body, token string) (int, []debugOutput) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "POST", api.URL+"/debug/bot/messages", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := api.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return res.StatusCode, nil
		}
		var v struct {
			Outputs []debugOutput `json:"outputs"`
		}
		if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, v.Outputs
	}
	send := func(body string) []debugOutput {
		t.Helper()
		code, out := call(body, debugTestToken)
		if code != 200 {
			t.Fatalf("debug status %d", code)
		}
		return out
	}
	first := func(out []debugOutput) string {
		t.Helper()
		if len(out) != 1 || out[0].Kind != "text" {
			t.Fatalf("expected one text: %+v", out)
		}
		return out[0].Text
	}

	t.Run("two providers, custom paths, independent credentials and pagination", func(t *testing.T) {
		if code, _ := call(`{"chat":"p2p","text":"/projects"}`, ""); code != 401 {
			t.Fatalf("auth status %d", code)
		}
		v := first(send(`{"chat":"p2p","text":"/projects"}`))
		if !strings.Contains(v, "Alpha description") || !strings.Contains(v, "Beta description") || strings.Contains(v, "Hidden description") || aCalls.Load()+bCalls.Load() != 0 {
			t.Fatal("catalog exposed scope or fanned out:", v)
		}
		v = first(send(`{"chat":"p2p","text":"What work is assigned to me in Alpha?","intent":"assigned_work"}`))
		cmd := strings.Split(v, "下一页：")
		if !strings.Contains(v, "Fixture result for REMOTE_A") || len(cmd) != 2 || aCalls.Load() != 1 || bCalls.Load() != 0 {
			t.Fatal("Alpha misrouted:", v)
		}
		encode := func(s string) string { buf, _ := json.Marshal(debugRequest{Chat: "p2p", Text: s}); return string(buf) }
		v = first(send(encode(strings.Replace(cmd[1], "/work alpha", "/work beta", 1))))
		if !strings.Contains(v, "游标") || bCalls.Load() != 0 {
			t.Fatal("cursor crossed providers", v)
		}
		v = first(send(encode(cmd[1])))
		if aCalls.Load() != 2 || strings.Contains(v, "下一页：") {
			t.Fatal("cursor did not return to Alpha", v)
		}
		v = first(send(`{"chat":"p2p","text":"/work beta"}`))
		if !strings.Contains(v, "Fixture result for REMOTE_B") || bCalls.Load() != 1 {
			t.Fatal("Beta misrouted:", v)
		}
	})
	t.Run("chat isolation and no ticket on draft", func(t *testing.T) {
		before := aCalls.Load() + bCalls.Load()
		v := first(send(`{"chat":"group","project":"alpha","mention_bot":true,"intent":"assigned_work","text":"我的任务"}`))
		if !strings.Contains(v, "私聊") || aCalls.Load()+bCalls.Load() != before {
			t.Fatal("group crossed query boundary", v)
		}
		if out := send(`{"chat":"group","project":"alpha","intent":"summarize","text":"刚才定了什么","history":["行动：补导出测试"]}`); len(out) != 0 {
			t.Fatal("ordinary group message processed", out)
		}
		out := send(`{"chat":"group","project":"alpha","mention_bot":true,"intent":"summarize","text":"刚才定了什么","history":["行动：补导出测试"]}`)
		if len(out) != 1 || out[0].Card == nil || !strings.Contains(out[0].Card.Text, "补导出测试") {
			t.Fatalf("summary missing: %+v", out)
		}
		out = send(`{"chat":"p2p","actor":"outsider","text":"/work alpha"}`)
		if !strings.Contains(first(out), "没有可") || aCalls.Load()+bCalls.Load() != before {
			t.Fatal("outsider reached workbench", out)
		}
		// Choose one bound project for draft using the explicit old command. The
		// returned confirmation card must not itself create a stored ticket.
		out = send(`{"chat":"p2p","text":"/ticket alpha Export bug","draft":{"Title":"Export","Description":"No output","Priority":"P1","Due":"不限","Acceptance":"Downloads a file"}}`)
		if len(out) != 1 || out[0].Card == nil {
			t.Fatal("expected a draft card", out)
		}
		got, err := svc.List(t.Context(), debugMember, "alpha")
		if err != nil || len(got) != 0 {
			t.Fatalf("debug draft committed a ticket: %v %v", got, err)
		}
	})
	t.Run("malformed input and failed provider do not leak details", func(t *testing.T) {
		if code, _ := call(`{"chat":"p2p","text":"/work","origin":"https://other.invalid"}`, debugTestToken); code != 400 {
			t.Fatalf("bad fixture status %d", code)
		}
		failB.Store(true)
		v := first(send(`{"chat":"p2p","text":"/work beta"}`))
		if !strings.Contains(v, "稍后重试") || strings.Contains(v, "mock-private-upstream-body") {
			t.Fatal("unsafe error:", v)
		}
	})
	t.Run("concurrent captures are independent", func(t *testing.T) {
		var wg sync.WaitGroup
		for _, q := range []string{`{"chat":"p2p","text":"/help"}`, `{"chat":"p2p","text":"/projects"}`} {
			wg.Add(1)
			go func(q string) {
				defer wg.Done()
				req, _ := http.NewRequestWithContext(context.Background(), "POST", api.URL+"/debug/bot/messages", strings.NewReader(q))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+debugTestToken)
				r, e := api.Client().Do(req)
				if e != nil {
					t.Error(e)
					return
				}
				defer r.Body.Close()
				bytes, _ := io.ReadAll(r.Body)
				hasHelp := strings.Contains(string(bytes), "私聊命令")
				if r.StatusCode != 200 || hasHelp != strings.Contains(q, "/help") {
					t.Errorf("mixed debug output %s", bytes)
				}
			}(q)
		}
		wg.Wait()
	})
}

func TestDebugBotRejectsNonFixtureProviders(t *testing.T) {
	var c Config
	_ = json.Unmarshal([]byte(`{"tenant":"debug-tenant","feishu":{"app_id":"debug-app","bot_open_id":"ou_debug_bot"},
 "workbench_providers":{"bad":{"origin":"https://provider.example.invalid","token_env":"WORKBENCH_PROVIDER_DEBUG_A_TOKEN"}}}`), &c)
	if debugConfig(c) == nil {
		t.Fatal("debug accepted a non-loopback workbench")
	}
	c.WorkbenchProviders = nil
	c.Feishu.EnableBot = true
	if debugConfig(c) == nil {
		t.Fatal("debug accepted live Feishu")
	}
	if err := debugBotCommand(t.Context(), []string{"--listen", "0.0.0.0:18093", "--config", "ignored"}); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatal("debug accepted an external bind", err)
	}
}
