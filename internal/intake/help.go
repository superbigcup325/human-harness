package intake

import (
	"context"
	"strings"

	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/richtext"
)

// helpCommand is a deterministic, read-only route with the same access checks
// as the commands it advertises. Reactions are not an invocation.
func (b *Bot) helpCommand(ctx context.Context, m feishu.Message, forced bool) (bool, error) {
	args := strings.Fields(m.Text)
	if len(args) == 0 || args[0] != "/help" {
		return false, nil
	}
	if forced {
		return true, nil
	}
	send := func(s string) (bool, error) { return true, b.sendRich(ctx, m.ChatID, richtext.Help(s)) }
	switch m.ChatType {
	case "group":
		p, ok := b.Core.ProjectForChat(m.ChatID)
		if !ok || !contains(m.MentionOpenIDs, b.OpenID) {
			return true, nil
		}
		if _, e := b.Core.Role(ctx, p.ID, m.SenderOpenID); e != nil {
			return true, nil
		}
		ticket := "@Bot /ticket 内容：提交本群项目的工单草稿，点卡片确认后才建单。"
		if p.NoExternalModel || b.Model == nil {
			ticket = "本群未启用草稿提取。" + b.manualTicketHelp(p.ID)
		}
		return send("群聊命令\n配置了模型时，可以直接 @Bot 说「刚才定了什么？」或「把这个问题记一下」。\n@Bot /help：显示帮助。\n" + ticket + "\n@Bot /summary：开启群总结时自动读取当前话题或近期群聊；也可在命令后贴要总结的文字。行动项可生成草稿，确认后才建单。\n项目与个人工作查询请在私聊使用。")
	case "p2p":
		visible := b.Core.Visible(ctx, m.SenderOpenID)
		if len(visible) == 0 {
			return true, nil
		}
		lines := []string{"私聊命令", "/help：显示帮助。"}
		project := "项目ID"
		if b.HelpPrivateProject != "" {
			project = b.HelpPrivateProject
		}
		if b.Model != nil {
			lines = append(lines, "/ticket "+project+" 内容：提交工单草稿，确认后才建单。")
		}
		if b.Queries != nil && b.Queries.directory != nil {
			lines = append(lines, "/projects：列出已绑定且你可访问的项目。", "/projects 项目ID：查询该项目。", "/work [项目ID]：查该项目指派给你的工作；多个项目时请指定一个。")
		} else if b.Queries != nil {
			lines = append(lines, "/projects：查可见项目。", "/work：查分配给你的工作。")
		} else {
			lines = append(lines, "工作台查询未接入，/projects 和 /work 暂不可用。")
		}
		return send(strings.Join(lines, "\n"))
	default:
		return true, nil
	}
}

func (b *Bot) sendRich(ctx context.Context, chat string, message richtext.Message) error {
	if sender, ok := b.IM.(interface {
		SendRich(context.Context, string, richtext.Message) error
	}); ok {
		return sender.SendRich(ctx, chat, message)
	}
	return b.IM.SendText(ctx, chat, message.String())
}
