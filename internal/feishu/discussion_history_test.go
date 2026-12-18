package feishu

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestDiscussionHistoryUsesBoundedContainerAndRejectsUnrelatedItems(t *testing.T) {
	end := time.Unix(1780123456, 0)
	for _, thread := range []string{"", "omt_topic"} {
		t.Run("container="+thread, func(t *testing.T) {
			calls := 0
			c := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/open-apis/auth/v3/tenant_access_token/internal":
					respond(w, `{"code":0,"tenant_access_token":"mock","expire":3600}`)
				case "/open-apis/im/v1/messages":
					calls++
					q := r.URL.Query()
					if q.Get("sort_type") != "ByCreateTimeDesc" || q.Get("page_size") != "30" || r.Method != "GET" {
						t.Errorf("unbounded history query: %v", q)
					}
					if thread == "" && (q.Get("container_id_type") != "chat" || q.Get("container_id") != "oc_group" || q.Get("start_time") == "" || q.Get("end_time") == "") {
						t.Errorf("wrong chat query: %v", q)
					}
					if thread != "" && (q.Get("container_id_type") != "thread" || q.Get("container_id") != thread || q.Has("start_time") || q.Has("end_time")) {
						t.Errorf("wrong topic query: %v", q)
					}
					msg := historyItem{ID: "om_wanted", Chat: "oc_group", Thread: thread, Kind: "text", Time: strconv.FormatInt(end.Add(-time.Second).UnixMilli(), 10)}
					msg.Sender.Kind = "user"
					msg.Sender.Tenant = "local"
					msg.Body.Content = `{"text":"行动：测试。"}`
					wrong := msg
					wrong.ID = "om_offscope"
					wrong.Chat = "oc_other"
					app := msg
					app.ID = "om_bot"
					app.Sender.Kind = "app"
					future := msg
					future.ID = "om_future"
					future.Time = strconv.FormatInt(end.UnixMilli(), 10)
					withdrawn := msg
					withdrawn.ID = "om_deleted"
					withdrawn.Deleted = true
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"has_more": true, "items": []historyItem{wrong, msg, app, msg, future, withdrawn}}})
				default:
					http.NotFound(w, r)
				}
			})
			m := Message{TenantKey: "local", ChatType: "group", ChatID: "oc_group", MessageID: "om_trigger", ThreadID: thread, OccurredAt: end, MentionOpenIDs: []string{"ou_bot"}}
			got, err := c.DiscussionHistory(t.Context(), m)
			if err != nil || !reflect.DeepEqual(got, []HistoryExcerpt{{"om_wanted", "行动：测试。"}}) || calls != 1 {
				t.Fatalf("unexpected history %v %v, calls=%v", got, err, calls)
			}
			m.MentionOpenIDs = nil
			if _, err := c.DiscussionHistory(t.Context(), m); err == nil || calls != 1 {
				t.Fatal("missing mention still called history")
			}
		})
	}
}
