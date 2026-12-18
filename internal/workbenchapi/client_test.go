package workbenchapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

const fakeToken = "synthetic-provider-token-not-a-production-secret"

func query() Request {
	return Request{Subject: Subject{Tenant: "demo-tenant", AppID: "demo-app", OpenID: "ou_demo"}, ProjectIDs: []string{"sample", "ops"}, Limit: PageSize}
}
func client(t *testing.T, origin string) *Client {
	t.Helper()
	c, e := New(origin, fakeToken)
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestPinnedEndpoint(t *testing.T) {
	for _, v := range []string{"https://service.invalid:8443/", "http://127.0.0.1:1911", "http://[::1]:1911"} {
		if _, e := New(v, fakeToken); e != nil {
			t.Errorf("%q: %v", v, e)
		}
	}
	for _, v := range []string{"", "service.invalid", "http://example.invalid", "http://127.0.0.1.example.invalid", "https://a@b.invalid", "https://a.invalid/path", "https://a.invalid?", "https://a.invalid#", "https://a.invalid/#text", "file:///tmp/provider", "https://a.invalid/%2f"} {
		if _, e := New(v, fakeToken); e == nil {
			t.Errorf("accepted origin %q", v)
		}
	}
	if _, e := New("https://service.invalid", "short"); e == nil {
		t.Fatal("missing dedicated credential accepted")
	}
	var follow atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { follow.Add(1) }))
	defer other.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	c := client(t, redir.URL)
	if _, e := c.Query(t.Context(), Work, query()); e == nil || follow.Load() != 0 {
		t.Fatalf("redirect followed or accepted: %v", e)
	}
	if _, e := c.Query(t.Context(), Operation(other.URL), query()); e == nil {
		t.Fatal("unexpected query operation accepted")
	}
}
func TestProviderResponseBoundary(t *testing.T) {
	work := `{"id":"A.1","project_id":"sample","assignee":"ou_demo","title":"检查","status":"todo"}`
	cases := []struct {
		name     string
		code     int
		ct, body string
		pass     bool
	}{
		{"valid", 200, "application/json; charset=utf-8", `{"items":[` + work + `],"next_cursor":"abc"}`, true},
		{"empty", 200, "application/json", `{"items":[]}`, true},
		{"missing items", 200, "application/json", `{}`, false}, {"null", 200, "application/json", `{"items":null}`, false},
		{"foreign project", 200, "application/json", `{"items":[` + strings.Replace(work, "sample", "unknown", 1) + `]}`, false},
		{"foreign assignee", 200, "application/json", `{"items":[` + strings.Replace(work, "ou_demo", "other", 1) + `]}`, false},
		{"duplicate", 200, "application/json", `{"items":[` + work + `,` + work + `]}`, false},
		{"out of page", 200, "application/json", `{"items":[` + work + `,` + strings.Replace(work, "A.1", "A.2", 1) + `]}`, false},
		{"unknown action", 200, "application/json", `{"items":[],"action":"send"}`, false},
		{"invalid status", 200, "application/json", `{"items":[` + strings.Replace(work, "todo", "other", 1) + `]}`, false},
		{"formatting", 200, "application/json", `{"items":[` + strings.Replace(work, "检查", `first\nsecond`, 1) + `]}`, false},
		{"empty continuation", 200, "application/json", `{"items":[],"next_cursor":"a"}`, false},
		{"looping cursor", 200, "application/json", `{"items":[` + work + `],"next_cursor":"page1"}`, false},
		{"trailing JSON", 200, "application/json", `{"items":[]} {}`, false}, {"too large", 200, "application/json", strings.Repeat(" ", maxResponse+1) + `{"items":[]}`, false},
		{"html response", 200, "text/html", `{"items":[]}`, false}, {"upstream failure", 503, "application/json", "sensitive upstream diagnostic", false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := query()
			q.Limit = 1
			q.Cursor = "page1"
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/workbench/v1/work" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+fakeToken {
					t.Errorf("wrong request")
				}
				var actual Request
				if e := json.NewDecoder(r.Body).Decode(&actual); e != nil || !reflect.DeepEqual(q, actual) {
					t.Errorf("wrong query: %#v %v", actual, e)
				}
				w.Header().Set("Content-Type", tc.ct)
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer s.Close()
			p, e := client(t, s.URL).Query(t.Context(), Work, q)
			if tc.pass != (e == nil) {
				t.Fatalf("unexpected result: %+v %v", p, e)
			}
			if e != nil && (strings.Contains(e.Error(), "diagnostic") || len(p.Work) > 0 || p.Next != "") {
				t.Fatal("failed page returned partial data or upstream text")
			}
		})
	}
}

func TestQueryFailureCategories(t *testing.T) {
	const privateBody = "provider private diagnostic"
	for _, tc := range []struct {
		code int
		want FailureKind
	}{
		{400, FailureQuery}, {401, FailureCredentials}, {403, FailureForbidden},
		{422, FailureQuery}, {429, FailureRateLimited}, {503, FailureUnavailable},
		{404, FailureProtocol}, {307, FailureProtocol}, {200, FailureProtocol},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(privateBody))
			}))
			defer s.Close()
			p, err := client(t, s.URL).Query(t.Context(), Projects, query())
			if err == nil || ClassifyFailure(fmt.Errorf("query: %w", err)) != tc.want || !reflect.DeepEqual(p, Result{}) {
				t.Fatalf("status %d: empty page and classified error required; got %+v %v", tc.code, p, err)
			}
			if strings.Contains(err.Error(), privateBody) || strings.Contains(err.Error(), s.URL) || strings.Contains(err.Error(), fakeToken) {
				t.Fatal("query diagnostic contains private provider data")
			}
		})
	}
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	s.Close()
	c := client(t, s.URL)
	if _, e := c.Query(t.Context(), Work, query()); ClassifyFailure(e) != FailureUnavailable || strings.Contains(e.Error(), s.URL) {
		t.Fatalf("unreachable provider: %v", e)
	}
	if _, e := c.Query(t.Context(), Work, Request{}); ClassifyFailure(e) != FailureQuery {
		t.Fatalf("invalid local request: %v", e)
	}
	if ClassifyFailure(nil) != FailureUnknown || ClassifyFailure(errors.New("other")) != FailureUnknown {
		t.Fatal("unrelated or absent error classified as provider failure")
	}
}
