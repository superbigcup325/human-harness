package agenttools

import (
	"testing"

	"team-workbench-bot/internal/richtext"
)

func TestTelegramOffsets(t *testing.T) {
	const text = "🙂标题\n/help：**文字**\n<at>"
	c := TelegramMessage(richtext.Help(text))
	if c.Text != text || len(c.Entities) != 2 || c.Entities[0] != (TelegramEntity{"bold", 0, 4}) || c.Entities[1] != (TelegramEntity{"bold", 5, 5}) {
		t.Fatal(c)
	}
}
