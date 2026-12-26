package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"team-workbench-bot/internal/agenttools"
	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/richtext"
)

const help = `私聊工单助手
/projects 查看可用项目
/list demo 查看最近的工单
/new demo 标题 | 描述 | P2 | 不限 | 验收标准
/append demo 123 标题 | 描述 | 验收标准
截止日期也可填 YYYY-MM-DD。核对预览后点击按钮提交。`

type card = agenttools.TelegramCard

func helpCard(actor string) card {
	text := help
	if actor != "" {
		text += "\n你的成员 ID：" + actor
	}
	return agenttools.TelegramMessage(richtext.Help(text))
}

func plain(text string) card { return card{Text: text} }
func private(m message, u user) bool {
	return !u.Bot && u.ID > 0 && m.Chat.Type == "private" && m.Chat.ID == u.ID && m.ID > 0
}

func (b *Bot) handle(ctx context.Context, u update) error {
	var chat int64
	var reply card
	if q := u.Callback; q != nil {
		if err := b.call(ctx, "answerCallbackQuery", map[string]string{"callback_query_id": q.ID}, nil); err != nil {
			slog.Warn("telegram_callback_ack_failed", "error", err)
		}
		if !private(q.Message, q.From) || !q.Message.From.Bot || strconv.FormatInt(q.Message.From.ID, 10) != b.id {
			return nil
		}
		chat = q.From.ID
		reply = b.confirm(ctx, actorID(chat), q.Data)
	} else if m := u.Message; m != nil && private(*m, m.From) && m.Text != "" {
		chat = m.From.ID
		reply = b.command(ctx, actorID(chat), *m)
	} else {
		return nil
	}
	return b.call(ctx, "sendMessage", struct {
		Chat int64 `json:"chat_id"`
		card
		NoPreview bool `json:"disable_web_page_preview"`
	}{chat, reply, true}, nil)
}

func actorID(id int64) string                   { return fmt.Sprintf("telegram:%d", id) }
func (b *Bot) conversation(actor string) string { return actor + ":" + b.id }

func (b *Bot) confirm(ctx context.Context, actor, data string) card {
	invalid := plain("无法确认，请检查权限、工单状态或重新提交草稿。")
	ref, err := agenttools.ParseTelegramReference(data)
	if err != nil {
		return invalid
	}
	d, err := b.service.Draft(ctx, ref, actor)
	if err != nil || d.Source.Platform != "telegram" || d.Source.ChatID != b.conversation(actor) || d.Revision != 1 {
		return invalid
	}
	id, err := b.service.Confirm(ctx, actor, d.ID, d.Source.AppendTo, 1)
	if err != nil {
		return invalid
	}
	return plain(fmt.Sprintf("已提交至 %s 工单 #%d", d.ProjectID, id))
}

func split(text string) (string, string) {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	return first, strings.TrimSpace(rest)
}

func (b *Bot) command(ctx context.Context, actor string, m message) card {
	cmd, args := split(m.Text)
	project, body := split(args)
	switch cmd {
	case "/start", "/help":
		return helpCard(actor)
	case "/projects":
		ids := []string{}
		for _, p := range b.service.Visible(ctx, actor) {
			if len(ids) == 40 {
				ids = append(ids, "…")
				break
			}
			ids = append(ids, p.ID)
		}
		if len(ids) == 0 {
			return plain("暂无可用项目，请联系管理员。")
		}
		return plain(strings.Join(ids, "\n"))
	case "/list":
		tickets, err := b.service.List(ctx, actor, project)
		if err != nil {
			return plain("无法读取该项目。")
		}
		lines := []string{project + " 最近的工单"}
		for _, t := range tickets {
			if len(lines) > 10 {
				break
			}
			lines = append(lines, fmt.Sprintf("#%d [%s] %s", t.ID, t.Status, t.Fields.Title))
		}
		if len(tickets) == 0 {
			return plain("该项目暂无工单。")
		}
		return agenttools.TelegramMessage(richtext.Headed(strings.Join(lines, "\n")))
	case "/new", "/append":
		return b.preview(ctx, actor, m.ID, project, body, cmd == "/append")
	default:
		return helpCard("")
	}
}

func (b *Bot) preview(ctx context.Context, actor string, messageID int64, project, body string, appendMode bool) card {
	source := core.Source{Platform: "telegram", ChatID: b.conversation(actor), MessageID: strconv.FormatInt(messageID, 10)}
	label := "确认新建"
	if appendMode {
		raw, rest := split(body)
		target, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || target <= 0 {
			return helpCard("")
		}
		t, _, err := b.service.Get(ctx, actor, target)
		if err != nil || t.ProjectID != project || t.Status == "done" {
			return plain("无法追加到该工单。")
		}
		source.AppendTo = target
		label = fmt.Sprintf("确认追加到 #%d", target)
		body = rest
	}
	parts := strings.Split(body, "|")
	if appendMode && len(parts) == 3 {
		parts = []string{parts[0], parts[1], "P2", "不限", parts[2]}
	} else if appendMode || len(parts) != 5 {
		return helpCard("")
	}
	f := core.Fields{Title: parts[0], Description: parts[1], Priority: parts[2], Due: parts[3], Acceptance: parts[4]}.Normal()
	if missing := f.Missing(); len(missing) > 0 {
		return plain("请检查：" + strings.Join(missing, "、"))
	}
	summary := f.Description + "\n验收：" + f.Acceptance
	if !appendMode {
		summary += "\n优先级：" + f.Priority + "  截止：" + f.Due
	}
	p := agenttools.Preview{Title: project + " · " + label, Body: f.Title + "\n" + summary}
	if _, err := agenttools.Render(agenttools.Telegram, p, nil); err != nil {
		return plain("预览过长或包含特殊控制字符，请精简后重试。")
	}
	d, err := b.service.Begin(ctx, actor, project, source, f, source.ChatID+":"+source.MessageID)
	if err != nil || d.Source != source || d.Fields != f || d.Revision != 1 {
		return plain("无法生成草稿，请检查项目和权限。")
	}
	rendered, err := agenttools.Render(agenttools.Telegram, p, []agenttools.Action{{Label: label, Ref: d.ID}})
	if err != nil {
		return plain("无法生成确认按钮。")
	}
	return *rendered.Telegram
}
