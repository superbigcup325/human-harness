package feishu

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"team-workbench-bot/internal/richtext"
)

func TestPostBody(t *testing.T) {
	for raw, want := range map[string]string{
		`{"content":[[{"tag":"at","user_id":"@_user_1"},{"tag":"text","text":"2027年发布"}]]}`:                                                                "2027年发布",
		`{"content":[[{"tag":"text","text":"/he"},{"tag":"at","user_id":"@_user_1"},{"tag":"text","text":"lp"}]]}`:                                         "/he lp",
		`{"title":"标题","content":[[{"tag":"text","text":"一","style":["bold"]},{"tag":"a","text":"二","href":"hidden"}],[{"tag":"code_block","text":"三"}]]}`: "标题\n一二\n三",
		`{"content":[[{"tag":"text","text":"/he"},{"tag":"img","image_key":"hidden"},{"tag":"text","text":"lp"}]]}`:                                        "/he lp",
		`{"content":[[{"tag":"img","image_key":"hidden"}]]}`:                                                                                               "",
		`{"content":42}`: "",
	} {
		if got, ok := textContent("post", raw); got != want || ok != (want != "") {
			t.Errorf("%q => %q, %v", raw, got, ok)
		}
	}
}

func TestSendRich(t *testing.T) {
	c := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			respond(w, `{"code":0,"tenant_access_token":"fixture","expire":7200}`)
			return
		}
		var req map[string]string
		var payload map[string]struct {
			Content [][]postText `json:"content"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["receive_id"] != "chat" || req["msg_type"] != "post" || json.Unmarshal([]byte(req["content"]), &payload) != nil {
			t.Error(req)
			return
		}
		rows := payload["zh_cn"].Content
		if len(rows) != 2 || len(rows[1]) != 2 || rows[1][0].Text != "/help" || strings.Join(rows[1][0].Style, "") != "bold" || rows[1][1].Tag != "text" || rows[1][1].Text != "：**<at>**" || len(rows[1][1].Style) != 0 {
			t.Error(rows)
		}
		respond(w, `{"code":0}`)
	})
	if err := c.SendRich(context.Background(), "chat", richtext.Help("标题\n/help：**<at>**")); err != nil {
		t.Fatal(err)
	}
}
