package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/workbenchapi"
)

type routingIM struct {
	chat, text string
}

func (m *routingIM) SendText(_ context.Context, chat, text string) error {
	m.chat, m.text = chat, text
	return nil
}

func (m *routingIM) SendCard(context.Context, string, feishu.Card) error {
	return fmt.Errorf("unexpected card from read-only command")
}

func (m *routingIM) GetMessage(context.Context, string) (feishu.Message, error) {
	return feishu.Message{}, fmt.Errorf("unexpected message fetch from read-only command")
}

func TestConfiguredWorkbenchRoutingThroughBot(t *testing.T) {
	const (
		alphaToken   = "synthetic-alpha-token-not-a-real-secret"
		betaToken    = "synthetic-beta-token-not-a-real-secret"
		upstreamID   = "shared-upstream"
		opaqueCursor = "same-opaque-upstream-cursor"
	)
	type call struct {
		provider, method, path, query, authorization string
		request                                      workbenchapi.Request
	}
	var mu sync.Mutex
	var calls []call
	newProvider := func(name, catalogPath string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var request workbenchapi.Request
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode %s request: %v", name, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			calls = append(calls, call{name, r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), request})
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == catalogPath {
				fmt.Fprintf(w, `{"items":[{"id":%q,"name":%q}]}`, upstreamID, "Remote catalog "+name)
				return
			}
			title, next := "Remote work "+name, opaqueCursor
			if request.Cursor != "" {
				title, next = "Second page "+name, ""
			}
			fmt.Fprintf(w, `{"items":[{"id":"T-1","project_id":%q,"assignee":%q,"status":"todo","title":%q}],"next_cursor":%q}`, upstreamID, request.Subject.OpenID, title, next)
		}))
	}
	alpha := newProvider("alpha", "/gw/catalog")
	defer alpha.Close()
	beta := newProvider("beta", "/v3/workbench/v1/projects")
	defer beta.Close()
	t.Setenv("WORKBENCH_PROVIDER_ALPHA_TOKEN", alphaToken)
	t.Setenv("WORKBENCH_PROVIDER_BETA_TOKEN", betaToken)

	dir := t.TempDir()
	path := filepath.Join(dir, "routing.json")
	config := fmt.Sprintf(`{
		"public_url": "https://test.invalid",
		"tenant": "tenant",
		"feishu": {"app_id":"cli_readonly","bot_open_id":"ou_bot","enable_bot":true},
		"workbench_providers": {
			"alpha":{"origin":%q,"token_env":"WORKBENCH_PROVIDER_ALPHA_TOKEN","path_prefix":"/gw","paths":{"projects":"/catalog","work":"/assigned"}},
			"beta":{"origin":%q,"token_env":"WORKBENCH_PROVIDER_BETA_TOKEN","path_prefix":"/v3"}
		},
		"projects": [
			{"id":"local-alpha","name":"Alpha Local","description":"Alpha deployment description","chat_id":"oc_alpha","membership":"chat","workbench_provider_id":"alpha","workbench_project_id":%q},
			{"id":"local-beta","name":"Beta Local","description":"Beta deployment description","membership":"list","members":["ou_alice","ou_bob"],"workbench_provider_id":"beta","workbench_project_id":%q},
			{"id":"hidden","name":"Hidden Local","membership":"list","members":["ou_other"],"workbench_provider_id":"alpha","workbench_project_id":"private-upstream"},
			{"id":"local-only","name":"Unbound Local","membership":"list","members":["ou_alice"]}
		]
	}`, alpha.URL, beta.URL, upstreamID, upstreamID)
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	queries, err := cfg.workbenchQueries(strings.Repeat("session-signing-key-", 3))
	if err != nil {
		t.Fatal(err)
	}
	member := true
	service, err := core.Open(filepath.Join(dir, "routing.db"), cfg.coreProjects(), func(_ context.Context, chat, user string) (bool, error) {
		return member && chat == "oc_alpha" && (user == "ou_alice" || user == "ou_bob"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.DB.Close()
	im := &routingIM{}
	bot := &intake.Bot{IM: im, Core: service, Tenant: cfg.Tenant, OpenID: cfg.Feishu.BotOpenID, Queries: queries}
	event := feishu.Message{TenantKey: cfg.Tenant, SenderOpenID: "ou_alice", ChatID: "oc_dm", ChatType: "p2p"}
	command := 0
	send := func(text string) string {
		t.Helper()
		command++
		event.EventID, event.MessageID, event.Text = fmt.Sprintf("ev-%d", command), fmt.Sprintf("om-%d", command), text
		*im = routingIM{}
		if err := bot.Message(t.Context(), event); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if im.text != "" && im.chat != event.ChatID {
			t.Fatalf("reply delivered to %q instead of %q", im.chat, event.ChatID)
		}
		return im.text
	}
	noCalls := func(text string) string {
		t.Helper()
		reply := send(text)
		mu.Lock()
		defer mu.Unlock()
		if len(calls) != 0 {
			t.Fatalf("%s made %d unexpected upstream calls", text, len(calls))
		}
		return reply
	}
	checkCall := func(text, provider, path, token, cursor string) string {
		t.Helper()
		reply := send(text)
		mu.Lock()
		defer mu.Unlock()
		want := call{provider, http.MethodPost, path, "", "Bearer " + token,
			workbenchapi.Request{
				Subject:    workbenchapi.Subject{Tenant: cfg.Tenant, AppID: cfg.Feishu.AppID, OpenID: event.SenderOpenID},
				ProjectIDs: []string{upstreamID}, Limit: workbenchapi.PageSize, Cursor: cursor,
			}}
		if len(calls) != 1 || !reflect.DeepEqual(calls[0], want) {
			t.Fatalf("%s: expected exactly one %+v, got %+v", text, want, calls)
		}
		calls = nil
		return reply
	}
	expect := func(reply string, want ...string) {
		t.Helper()
		for _, fragment := range want {
			if !strings.Contains(reply, fragment) {
				t.Errorf("expected %q in %q", fragment, reply)
			}
		}
	}
	reject := func(reply string, forbidden ...string) {
		t.Helper()
		for _, fragment := range forbidden {
			if strings.Contains(reply, fragment) {
				t.Errorf("unexpected %q in %q", fragment, reply)
			}
		}
	}

	listed := noCalls("/projects")
	expect(listed, "local-alpha", "Alpha Local", "Alpha deployment description", "local-beta", "Beta Local", "Beta deployment description")
	reject(listed, "hidden", "Hidden Local", "local-only", "Unbound Local")
	expect(noCalls("/work"), "local-alpha", "local-beta")
	noCalls("/work hidden")
	noCalls("/projects hidden")
	noCalls("/work local-only")

	reply := checkCall("/projects local-alpha", "alpha", "/gw/catalog", alphaToken, "")
	expect(reply, "local-alpha")
	reject(reply, "local-beta", upstreamID)
	reply = checkCall("/projects local-beta", "beta", "/v3/workbench/v1/projects", betaToken, "")
	expect(reply, "local-beta")
	reject(reply, "local-alpha", upstreamID)

	reply = checkCall("/work local-alpha", "alpha", "/gw/assigned", alphaToken, "")
	expect(reply, "Remote work alpha", "local-alpha")
	reject(reply, "Remote work beta", upstreamID, opaqueCursor)
	continuation := regexp.MustCompile(`/work local-alpha ([A-Za-z0-9._~+=/-]+)`).FindStringSubmatch(reply)
	if len(continuation) != 2 {
		t.Fatalf("missing copyable project-bound continuation: %q", reply)
	}
	cursor := continuation[1]
	noCalls("/work local-beta " + cursor)
	noCalls("/projects local-alpha " + cursor)
	event.SenderOpenID = "ou_bob" // also authorized for both projects
	noCalls(continuation[0])
	event.SenderOpenID = "ou_alice"
	expect(checkCall(continuation[0], "alpha", "/gw/assigned", alphaToken, opaqueCursor), "Second page alpha")

	member = false
	noCalls(continuation[0])
	expect(checkCall("/work", "beta", "/v3/workbench/v1/work", betaToken, ""), "Remote work beta")
	member = true

	event.ChatType, event.ChatID = "group", "oc_alpha"
	for _, text := range []string{"/projects", "/projects local-alpha", "/work local-beta", continuation[0]} {
		reply := noCalls(text)
		reject(reply, "Remote work", "Alpha deployment description", "Beta deployment description", cursor)
	}
	event.ChatType, event.ChatID = "p2p", "oc_dm"
	event.SenderOpenID = "ou_other"
	listed = noCalls("/projects")
	expect(listed, "hidden")
	reject(listed, "local-alpha", "local-beta")

	for _, table := range []string{"tickets", "drafts", "records", "intake", "conversations"} {
		var count int
		err := service.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&count)
		if err != nil || count != 0 {
			t.Errorf("read-only commands changed %s: count=%d, err=%v", table, count, err)
		}
	}
}
