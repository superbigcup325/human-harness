package intake

import (
	"os"
	"path/filepath"
	"strings"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
	"testing"
)

func TestRealLocalWB2APIDraft(t *testing.T) {
	if os.Getenv("HH_TEST_REAL_WB2API") != "1" {
		t.Skip("explicit local gateway smoke only")
	}
	im := &replayIM{}
	allow := true
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "local.db"), im, &predict{}, &allow)
	a, err := model.NewWB2API("http://127.0.0.1:8788/v1", os.Getenv("WB2API_API_KEY"), "deepseek-v4.1-flash", nil)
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
