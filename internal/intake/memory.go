package intake

import (
	"context"
	"strings"
	"unicode"

	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/memory"
	"team-workbench-bot/internal/model"
)

func (b *Bot) memoryCommand(ctx context.Context, m feishu.Message) (bool, error) {
	text := strings.TrimSpace(m.Text)
	prefix, args := text, ""
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		prefix, args = text[:i], strings.TrimSpace(text[i:])
	}
	// Only match an explicit question in a bound group. Replies may be draft edits.
	if m.ChatType == "group" && m.ReplyToID == "" && m.RootID == "" && strings.HasPrefix(text, "之前") {
		question := strings.TrimRight(strings.TrimPrefix(text, "之前"), "？?")
		if topic, ok := strings.CutSuffix(question, "怎么定的"); ok && strings.TrimSpace(topic) != "" {
			p, bound := b.Core.ProjectForChat(m.ChatID)
			if !bound || !b.Memory.Enabled(p.ID, "group.lookup") || !contains(m.MentionOpenIDs, b.OpenID) {
				return false, nil
			}
			prefix, args = "查记忆", topic
		}
	}
	if prefix != "/memory" && prefix != "查记忆" {
		return false, nil
	}
	r := memory.Request{Tenant: m.TenantKey, Actor: m.SenderOpenID, Chat: m.ChatID, Message: m.MessageID}
	switch m.ChatType {
	case "group":
		p, ok := b.Core.ProjectForChat(m.ChatID)
		if !ok || b.OpenID == "" || !contains(m.MentionOpenIDs, b.OpenID) {
			return true, nil
		}
		r.Project = p.ID
	case "p2p":
		r.Direct = true
		r.Project, args, _ = strings.Cut(strings.TrimSpace(args), " ")
		if r.Project == "" {
			return true, b.IM.SendText(ctx, m.ChatID, "用法：/memory 项目标识 find 关键词")
		}
	default:
		return true, nil
	}
	if b.Memory == nil {
		return true, b.IM.SendText(ctx, m.ChatID, "项目记忆未开启。")
	}
	if prefix == "查记忆" {
		args = "find " + args
	}
	out, err := b.Memory.Execute(ctx, r, model.Redact(args, b.MemoryRedact))
	if err != nil {
		return true, b.IM.SendText(ctx, m.ChatID, "记忆服务暂时不可用，请稍后再试。")
	}
	return true, b.IM.SendText(ctx, m.ChatID, out)
}

// References stay on the preview card, outside persisted ticket fields and model input.
func (b *Bot) memoryReference(ctx context.Context, m feishu.Message, project, title string) string {
	if m.ChatType != "group" || !contains(m.MentionOpenIDs, b.OpenID) || !b.Memory.Enabled(project, "group.ticket_draft") {
		return ""
	}
	ref := b.Memory.Reference(ctx, memory.Request{Tenant: m.TenantKey, Actor: m.SenderOpenID, Project: project, Chat: m.ChatID}, title)
	if ref == "" {
		return ""
	}
	return "\n参考记忆（不写入工单）\n" + ref
}
