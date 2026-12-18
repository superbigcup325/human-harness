package workbenchapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticRoutes(t *testing.T) {
	token := strings.Repeat("A", 32)
	q := Request{Subject: Subject{Tenant: "t", AppID: "a", OpenID: "u"}, ProjectIDs: []string{"p"}, Limit: 1}
	for _, tc := range []struct {
		name, prefix string
		paths, want  Paths
	}{
		{"default", "", Paths{}, Paths{"/workbench/v1/projects", "/workbench/v1/work"}},
		{"prefix", "/team/api", Paths{}, Paths{"/team/api/workbench/v1/projects", "/team/api/workbench/v1/work"}},
		{"custom", "/api", Paths{"/list-projects.json", "/task_items"}, Paths{"/api/list-projects.json", "/api/task_items"}},
		{"partial", "", Paths{Work: "/tasks"}, Paths{"/workbench/v1/projects", "/tasks"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records := make(chan string, 2)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("unexpected method or auth")
				}
				records <- r.URL.RequestURI()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"items":[]}`))
			}))
			defer s.Close()
			var c *Client
			var err error
			if tc.name == "default" {
				c, err = New(s.URL, token)
			} else {
				c, err = NewWithRoutes(s.URL, token, tc.prefix, tc.paths)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []struct {
				op   Operation
				path string
			}{{Projects, tc.want.Projects}, {Work, tc.want.Work}} {
				if _, err := c.Query(context.Background(), want.op, q); err != nil {
					t.Fatal(err)
				}
				if got := <-records; got != want.path {
					t.Errorf("path = %q, want %q", got, want.path)
				}
			}
		})
	}
}

func TestRejectUnsafeStaticRoutes(t *testing.T) {
	const origin = "http://127.0.0.1"
	token := strings.Repeat("A", 32)
	for _, bad := range []string{"https://example.com/a", "relative", "/", "//example.com", "/a//b", "/a/", "/a/../b", "/a/./b", "/%2f", "/a?b", "/a#b", "/a\\b", "/a\nb", "/空", "/foo;bar"} {
		for _, v := range []struct {
			prefix string
			paths  Paths
		}{{bad, Paths{}}, {"", Paths{Projects: bad}}, {"", Paths{Work: bad}}} {
			if _, err := NewWithRoutes(origin, token, v.prefix, v.paths); err == nil {
				t.Errorf("accepted invalid route input: %+v", v)
			}
		}
	}
	if _, err := NewWithRoutes(origin, token, "/api", Paths{Projects: "/workbench/v1/work"}); err == nil {
		t.Error("accepted same resolved endpoint")
	}
}

func TestCustomRouteDoesNotRedirect(t *testing.T) {
	token := strings.Repeat("A", 32)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect target was reached")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	c, err := NewWithRoutes(s.URL, token, "/api", Paths{Work: "/tasks"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(context.Background(), Work, Request{Subject: Subject{Tenant: "t", AppID: "a", OpenID: "u"}, ProjectIDs: []string{"p"}, Limit: 1}); err == nil {
		t.Fatal("redirect unexpectedly succeeded")
	}
}
