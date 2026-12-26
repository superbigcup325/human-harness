package feishu

import (
	"context"
	"encoding/json"
	"strings"

	"team-workbench-bot/internal/richtext"
)

type postText struct {
	Tag   string   `json:"tag"`
	Text  string   `json:"text"`
	Style []string `json:"style,omitempty"`
}

func (c *Client) SendRich(ctx context.Context, chatID string, m richtext.Message) error {
	rows := make([][]postText, len(m))
	for i, line := range m {
		for _, s := range line {
			node := postText{Tag: "text", Text: s.Text}
			if s.Bold {
				node.Style = []string{"bold"}
			}
			rows[i] = append(rows[i], node)
		}
	}
	return c.send(ctx, chatID, "post", map[string]any{"zh_cn": map[string]any{"content": rows}})
}

// readPost extracts visible text only. Never expand a link target or pass
// media keys and user IDs into the ticket or discussion pipeline.
func readPost(content string) (string, bool) {
	var post struct {
		Title   string `json:"title"`
		Content [][]struct {
			Tag    string `json:"tag"`
			Text   string `json:"text"`
			UserID string `json:"user_id"`
		} `json:"content"`
	}
	if json.Unmarshal([]byte(content), &post) != nil || post.Content == nil {
		return "", false
	}
	var out strings.Builder
	out.WriteString(post.Title)
	for _, row := range post.Content {
		out.WriteByte('\n')
		for _, node := range row {
			switch node.Tag {
			case "text", "a", "code_block":
				out.WriteString(node.Text)
			case "at":
				if mentionPattern.FindString(node.UserID) == node.UserID && node.UserID != "" {
					out.WriteString(node.UserID)
				} else {
					out.WriteByte(' ')
				}
			default:
				// Do not join command fragments across an unsupported element.
				out.WriteByte(' ')
			}
		}
	}
	text := strings.TrimSpace(out.String())
	return text, text != ""
}
