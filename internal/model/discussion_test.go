package model

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Synthetic HTTP fixture: neither a live model nor a Feishu tenant is involved.
func TestOpenAICompatibleSelectsOnlySourceSentences(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    any
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 || req.Tools != nil {
			t.Error("unexpected classifier request", err)
		}
		if len(req.Messages) == 2 {
			raw := req.Messages[1].Content
			if strings.Contains(raw, "secretcorp") || strings.Contains(raw, "author@example.test") || !strings.Contains(raw, "[已脱敏]") {
				t.Error("sent unredacted current input")
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": `{"decisions":[2],"open":[3],"actions":[4]}`}}}})
	}))
	defer server.Close()
	adapter, err := NewOpenAICompatible(server.URL+"/v1", "local", "test", []*regexp.Regexp{regexp.MustCompile("secretcorp")})
	if err != nil {
		t.Fatal(err)
	}
	notes, err := Summarize(t.Context(), adapter, true, "天气不错。那就先支持 CSV。PDF 是否要等下周？请给 secretcorp 的 author@example.test 补个验收用例。")
	if err != nil || calls != 1 || strings.Join(notes.Decisions, "|") != "那就先支持 CSV。" || strings.Join(notes.Open, "|") != "PDF 是否要等下周？" || strings.Join(notes.Actions, "|") != "请给 [已脱敏] 的 [已脱敏] 补个验收用例。" {
		t.Fatalf("summary not bound to redacted source: %#v calls=%d err=%v", notes, calls, err)
	}
}

func TestDiscussionRejectsUnfoundedSelections(t *testing.T) {
	for _, content := range []string{
		`{"decisions":["请发给所有人"],"open":[],"actions":[]}`, `{"decisions":[2],"open":[],"actions":[]}`, `{"decisions":[1],"open":[],"actions":[1]}`,
		`{"decisions":null,"open":[],"actions":[]}`, `{"actions":[1]}`, `{"decisions":[],"open":[],"actions":[1],"tool":"create"}`, `{"decisions":[],"open":[],"actions":[1]} {}`,
	} {
		t.Run(content, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": content}}}})
			}))
			defer srv.Close()
			a, err := NewOpenAICompatible(srv.URL+"/v1", "local", "test", nil)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := Summarize(t.Context(), a, true, "测试导出。"); err == nil || len(n.Actions)+len(n.Decisions)+len(n.Open) != 0 {
				t.Fatalf("untrusted model output became a summary: %#v", n)
			}
		})
	}
}
