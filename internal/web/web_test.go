package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"team-workbench-bot/internal/core"
)

type fakeOAuth struct{ wrong bool }

func (f fakeOAuth) AuthorizeURL(state, challenge string) (string, error) {
	return "https://example.invalid/sso?state=" + state, nil
}
func (f fakeOAuth) Exchange(ctx context.Context, code, verifier string) (Identity, error) {
	if f.wrong {
		return Identity{"a", "foreign"}, nil
	}
	return Identity{"a", "tenant"}, nil
}
func TestManualFlow(t *testing.T) {
	s, e := core.Open(filepath.Join(t.TempDir(), "x.db"), []core.Project{{ID: "demo", Name: "Demo", Membership: "list", Members: []string{"a"}}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	a := &App{Core: s, OAuth: fakeOAuth{}, Tenant: "tenant", Secret: []byte(strings.Repeat("x", 32))}
	h := a.Handler()
	call := func(method, route, form string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, route, strings.NewReader(form))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	start := call("GET", "/login", "", nil)
	u, _ := url.Parse(start.Header().Get("Location"))
	if start.Code != 303 {
		t.Fatal(start.Code)
	}
	callback := call("GET", "/oauth/callback?code=abc&state="+u.Query().Get("state"), "", start.Result().Cookies()[0])
	if callback.Code != 303 {
		t.Fatal(callback.Code)
	}
	var cookie *http.Cookie
	for _, c := range callback.Result().Cookies() {
		if c.Name == "wb_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("session missing")
	}
	rq := httptest.NewRequest("GET", "/", nil)
	rq.AddCookie(cookie)
	id, ok := a.unpack(rq, "wb_session", "session")
	if !ok {
		t.Fatal("bad session")
	}
	if w := call("POST", "/draft", "project=demo", cookie); w.Code != 403 {
		t.Fatal(w.Code)
	}
	form := url.Values{"project": {"demo"}, "csrf": {id.Nonce}, "title": {"Hello <script>"}, "description": {"description"}, "priority": {"P2"}, "due": {"不限"}, "acceptance": {"check"}}.Encode()
	w := call("POST", "/draft", form, cookie)
	if w.Code != 303 {
		t.Fatal(w.Body.String())
	}
	draft := w.Header().Get("Location")
	w = call("GET", draft, "", cookie)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Hello &lt;script&gt;") {
		t.Fatal(w.Body.String())
	}
	tickets, _ := s.List(context.Background(), "a", "demo")
	if len(tickets) != 0 {
		t.Fatal("created before confirmation")
	}
	form = url.Values{"action": {"create"}, "csrf": {id.Nonce}, "revision": {"1"}}.Encode()
	for i := 0; i < 2; i++ {
		w = call("POST", draft, form, cookie)
		if w.Header().Get("Location") != "/ticket/1" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	tickets, _ = s.List(context.Background(), "a", "demo")
	if len(tickets) != 1 {
		t.Fatal("duplicate tickets")
	}
}

func TestJSONDraftRevisionAndAuth(t *testing.T) {
	ctx := context.Background()
	s, e := core.Open(filepath.Join(t.TempDir(), "api.db"), []core.Project{{ID: "demo", Name: "Demo", Membership: "list", Members: []string{"a", "b"}}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	a := &App{Core: s, Tenant: "tenant", Secret: []byte(strings.Repeat("s", 32))}
	h := a.Handler()
	call := func(method, u, actor, csrf, b string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, u, strings.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if actor != "" {
			r.AddCookie(&http.Cookie{Name: "wb_session", Value: a.pack(signed{Kind: "session", Actor: actor, Nonce: "nonce", T: time.Now().Unix() + 120})})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	f := `{"title":"导出","description":"点击失败","priority":"P1","due":"不限","acceptance":"下载文件"}`
	if w := call("GET", "/api/v1/session", "", "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/api/v1/drafts", "a", "wrong", `{"project":"demo","fields":`+f+`}`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := call("POST", "/api/v1/drafts", "a", "nonce", `{"project":"demo","fields":`+f+`}`)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result struct{ Draft draftJSON }
	if e = json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	p := "/api/v1/drafts/" + result.Draft.ID
	if w = call("GET", p, "b", "", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w = call("PUT", p, "a", "nonce", `{"fields":`+f+`}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = call("POST", p+"/confirm", "a", "nonce", `{"revision":1}`); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	for j := 0; j < 2; j++ {
		if w = call("POST", p+"/confirm", "a", "nonce", `{"revision":2}`); w.Code != 200 || !strings.Contains(w.Body.String(), "\"ticketId\":1") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	tickets, e := s.List(ctx, "a", "demo")
	if e != nil || len(tickets) != 1 {
		t.Fatalf("%#v %v", tickets, e)
	}
}
