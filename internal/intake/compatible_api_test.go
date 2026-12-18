package intake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
	"testing"
)

func TestCompatibleAPIDraftRequiresConfirmation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("unexpected model request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		content := `{"is_request":true,"fields":{"title":"核验演示清单","description":"逐项核对三条示例","priority":"P2","due":"不限","acceptance":"三个虚拟条目都核对完毕"}}`
		var req struct {
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid fixture request")
		}
		if req.MaxTokens == 96 {
			content = `{"intent":"draft"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": content}}}})
	}))
	defer srv.Close()
	im := &replayIM{}
	allow := true
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "local.db"), im, &predict{}, &allow)
	a, err := model.NewOpenAICompatible(srv.URL+"/v1", "fixture", "example", nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Model = a
	m := sourceMessage()
	m.Text = "请创建一条虚拟测试工单：标题「核验演示清单」；描述「逐项核对示例清单中的三个虚拟条目」；优先级 P2；截止不限；验收标准「三个虚拟条目都核对完毕」。"
	if err = b.Message(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if len(im.cards) != 1 {
		t.Fatalf("expected one confirmation card; cards=%d manual_prompts=%d", len(im.cards), len(im.messages))
	}
	d, err := s.Linked(t.Context(), "group", "owner", "m1")
	if err != nil || !strings.Contains(d.Fields.Title, "清单") || d.Fields.Priority != "P2" || d.Fields.Due != "不限" || !strings.Contains(d.Fields.Acceptance, "三个") {
		t.Fatalf("draft not extracted: %+v %v", d.Fields, err)
	}
	before, err := s.List(t.Context(), "owner", "work")
	if err != nil || len(before) != 0 {
		t.Fatal("draft became ticket before confirmation", err)
	}
	op := feishu.CardAction{TenantKey: "t", OperatorOpenID: "owner", ChatID: "group", Value: im.cards[0].Buttons[0].Value}
	for i := 0; i < 2; i++ {
		if _, err = b.Card(t.Context(), op); err != nil {
			t.Fatal(err)
		}
	}
	after, err := s.List(t.Context(), "owner", "work")
	if err != nil || len(after) != 1 {
		t.Fatal("not exactly one ticket after confirmation", err)
	}
	_, logs, err := s.Get(t.Context(), "owner", 1)
	if err != nil || len(logs) != 1 || logs[0].Kind != "create" {
		t.Fatal("create audit not unique", err)
	}
}
