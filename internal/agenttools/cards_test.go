package agenttools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

var preview = Preview{Title: " 修好导出 ", Body: " 点击导出按钮时不应该卡住。\n验证：可下载文件。 "}
var actions = []Action{
	{Label: "确认", Ref: strings.Repeat("a", 60)},
	{Label: "返回修改", Ref: strings.Repeat("b", 24)},
}

func TestTelegramInlineKeyboardAndTextFallback(t *testing.T) {
	got, err := Render(Telegram, preview, actions)
	if err != nil {
		t.Fatal(err)
	}
	if got.Feishu != nil || got.Telegram == nil || got.Telegram.ReplyMarkup == nil {
		t.Fatal("rendered an unexpected platform")
	}
	if got.Telegram.Text != "修好导出\n\n点击导出按钮时不应该卡住。\n验证：可下载文件。" {
		t.Fatal(got.Telegram.Text)
	}
	keyboard := got.Telegram.ReplyMarkup.InlineKeyboard
	if len(keyboard) != 2 || len(keyboard[0]) != 1 || len(keyboard[1]) != 1 {
		t.Fatalf("incorrect keyboard: %+v", keyboard)
	}
	for i, row := range keyboard {
		ref, err := ParseTelegramReference(row[0].CallbackData)
		if len(row[0].CallbackData) > 64 || err != nil || ref != actions[i].Ref {
			t.Fatalf("reference mismatch: %q %v", ref, err)
		}
	}
	encoded, err := json.Marshal(got.Telegram)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "parse_mode") || !strings.Contains(string(encoded), `"callback_data":"wb1:`) {
		t.Fatal(string(encoded))
	}
	if strings.Contains(got.Fallback, actions[0].Ref) || strings.Contains(got.Fallback, actions[1].Ref) {
		t.Fatal("fallback must not carry action references")
	}
	onlyText, err := Render(Text, preview, actions)
	if err != nil || onlyText.Fallback != got.Fallback || onlyText.Feishu != nil || onlyText.Telegram != nil {
		t.Fatalf("invalid text fallback: %+v %v", onlyText, err)
	}
}

func TestFeishuUsesOnlyOpaqueReference(t *testing.T) {
	got, err := Render(Feishu, preview, actions)
	if err != nil {
		t.Fatal(err)
	}
	if got.Telegram != nil || got.Feishu == nil || len(got.Feishu.Buttons) != 2 {
		t.Fatalf("incorrect card: %+v", got)
	}
	for i, b := range got.Feishu.Buttons {
		if len(b.Value) != 1 || b.Value["agent_card_ref"] != actions[i].Ref {
			t.Fatalf("unexpected button fields: %+v", b)
		}
	}
}

func TestRenderRejectsInvalidInputs(t *testing.T) {
	for _, p := range []Preview{
		{Title: "\u202E改顺序", Body: "文本"},
		{Title: "a\nb", Body: "文本"},
		{Title: "正常", Body: strings.Repeat("🙂", 1501)},
		{Title: "正常", Body: "\x00错误"},
	} {
		if _, err := Render(Text, p, nil); !errors.Is(err, ErrInvalidPreview) {
			t.Errorf("want invalid preview, got %v", err)
		}
	}
	for _, refs := range [][]Action{
		{{Label: "确认", Ref: "17"}},
		{{Label: "确认", Ref: strings.Repeat("a", 61)}},
		{{Label: "确认", Ref: actions[0].Ref}, {Label: "重复", Ref: actions[0].Ref}},
		{{Label: "换\n行", Ref: actions[0].Ref}},
	} {
		if _, err := Render(Telegram, preview, refs); !errors.Is(err, ErrInvalidAction) {
			t.Errorf("want invalid action, got %v", err)
		}
	}
	if _, err := Render("unknown", preview, nil); !errors.Is(err, ErrPlatform) {
		t.Errorf("want unknown platform, got %v", err)
	}
	for _, data := range []string{"wb2:" + actions[0].Ref, "wb1:123", "wb1:" + strings.Repeat("a", 61), "wb1:" + strings.Repeat("中", 24)} {
		if _, err := ParseTelegramReference(data); !errors.Is(err, ErrInvalidAction) {
			t.Errorf("accepted malformed callback %q: %v", data, err)
		}
	}
}

func TestRegistryOffersOnlyInertPreview(t *testing.T) {
	r := Registry{}
	if tools := r.Tools(); len(tools) != 1 || tools[0].Name != PreviewCardTool || !json.Valid(tools[0].InputSchema) {
		t.Fatalf("unexpected tool registry: %+v", tools)
	}
	got, err := r.Invoke(PreviewCardTool, json.RawMessage(`{"title":" 修复导出 ","body":"确认前只预览。"}`))
	if err != nil || got.Title != "修复导出" {
		t.Fatalf("wrong preview: %+v %v", got, err)
	}
	for _, bad := range []string{
		`{"title":"t","body":"b","chat_id":"any"}`,
		`{"title":"t","body":"b","platform":"telegram"}`,
		`{"title":"t","body":"b","actions":[{"ref":"x","label":"执行"}]}`,
		`{"title":"t","body":"b","confirmed":true}`,
		`{"title":"t","body":"b","title":"z"}`,
		`{"Title":"t","body":"b"}`,
		`{"title":"t","body":"b"}{"title":"x","body":"y"}`,
		`["t","b"]`,
		`{"title":"t","body":null}`,
	} {
		if _, err := r.Invoke(PreviewCardTool, json.RawMessage(bad)); !errors.Is(err, ErrToolArguments) {
			t.Errorf("unsafe arguments accepted (%s): %v", bad, err)
		}
	}
	for _, tool := range []string{"send_card", "confirm_ticket", "assign_ticket", "query_projects"} {
		if _, err := r.Invoke(tool, nil); !errors.Is(err, ErrTool) {
			t.Errorf("unauthorized tool present (%s): %v", tool, err)
		}
	}
}
