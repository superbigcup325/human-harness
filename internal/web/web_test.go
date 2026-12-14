package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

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
