package model

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
)

func TestOpenAICompatibleLoopback(t *testing.T) {
	for _, base := range []string{"https://models.example.invalid/v1", "http://127.0.0.1:12345/v1", "http://[::1]:12345/v1"} {
		if _, err := NewOpenAICompatible(base, "fixture", "example", nil); err != nil {
			t.Fatalf("rejected allowed endpoint %q: %v", base, err)
		}
	}

	for _, base := range []string{"http://example.com:12345/v1", "http://localhost:12345/v1", "http://127.0.0.1:12345/v1?x=1", "http://127.0.0.1:12345/other"} {
		if _, err := NewOpenAICompatible(base, "local", "example", nil); err == nil {
			t.Fatal("accepted invalid endpoint")
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer local" {
			t.Error("wrong endpoint/auth")
		}
		var q struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Model != "example" || len(q.Messages) != 2 || strings.Contains(q.Messages[1].Content, "owner@example.org") || !strings.Contains(q.Messages[1].Content, "已脱敏") {
			t.Error("wrong input model/messages or private data was not redacted")
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"is_request\":true,\"fields\":{\"title\":\"验证工单\",\"priority\":\"P2\"}}"}}]}`)
	}))
	defer s.Close()
	a, err := NewOpenAICompatible(s.URL+"/v1", "local", "example", nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := a.Extract(t.Context(), "请验证工单 owner@example.org", core.Fields{})
	if err != nil || !d.IsRequest || d.Fields.Title != "验证工单" || d.Fields.Priority != "P2" {
		t.Fatalf("decision=%+v err=%v", d, err)
	}
}
func TestOpenAICompatibleFailureDoesNotFollowRedirectOrLeakBody(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected redirect")
	}))
	defer target.Close()
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusUnauthorized} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", target.URL)
			w.WriteHeader(code)
			fmt.Fprint(w, "private gateway detail")
		}))
		a, err := NewOpenAICompatible(s.URL+"/v1", "local", "example", nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Extract(t.Context(), "请建工单", core.Fields{})
		s.Close()
		if err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), fmt.Sprint(code)) {
			t.Fatal("misclassified response", err)
		}
	}
}
