package intake

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

// IsDiscussionCommand is shared by the ingress allowlist and the handler;
// matching the text is never a substitute for an actual bot mention.
func IsDiscussionCommand(text string) bool { _, ok := discussionBody(text); return ok }
func discussionBody(text string) (string, bool) {
	text = strings.TrimSpace(text)
	for _, cmd := range []string{"/summary", "帮我总结一下", "总结一下刚才的讨论", "总结一下这段讨论", "总结一下", "总结讨论", "总结"} {
		body, ok := strings.CutPrefix(text, cmd)
		if !ok {
			continue
		}
		if body == "" {
			return "", true
		}
		r, _ := utf8.DecodeRuneInString(body)
		if r == ':' || r == '：' || unicode.IsSpace(r) {
			return strings.TrimLeftFunc(body, func(c rune) bool { return unicode.IsSpace(c) || c == ':' || c == '：' }), true
		}
	}
	return "", false
}
func (b *Bot) discussionCommand(ctx context.Context, m feishu.Message, forced bool) (bool, error) {
	input, ok := discussionBody(m.Text)
	if !ok {
		return false, nil
	}
	if forced || b.OpenID == "" || m.ChatType != "group" || !contains(m.MentionOpenIDs, b.OpenID) {
		return true, nil
	}
	p, ok := b.Core.ProjectForChat(m.ChatID)
	if !ok {
		return true, nil
	}
	if _, err := b.Core.Role(ctx, p.ID, m.SenderOpenID); err != nil {
		if errors.Is(err, core.ErrDenied) {
			return true, nil
		}
		return true, err
	}
	args := strings.Fields(input)
	if len(args) > 0 && args[0] == "fill" {
		if len(args) < 3 {
			return true, b.IM.SendText(ctx, m.ChatID, "用法：@Bot /summary fill 草稿标识 补充内容。")
		}
		d, err := b.Core.Draft(ctx, args[1], m.SenderOpenID)
		if errors.Is(err, core.ErrMissing) || errors.Is(err, core.ErrDenied) {
			return true, b.IM.SendText(ctx, m.ChatID, "没有可补充的本群草稿。")
		}
		if err != nil {
			return true, err
		}
		if d.Source.DiscussionID == "" || d.ProjectID != p.ID || d.Source.ChatID != m.ChatID || d.TicketID != 0 {
			return true, b.IM.SendText(ctx, m.ChatID, "没有可补充的本群草稿。")
		}
		if _, err = b.Core.DiscussionInChat(ctx, m.SenderOpenID, p.ID, m.TenantKey, m.ChatID, d.Source.DiscussionID); err != nil {
			if errors.Is(err, core.ErrMissing) || errors.Is(err, core.ErrDenied) {
				return true, b.IM.SendText(ctx, m.ChatID, "没有可补充的本群草稿。")
			}
			return true, err
		}
		if processed, e := b.resumeReply(ctx, m); processed || e != nil {
			return true, e
		}
		if p.NoExternalModel || b.Model == nil {
			return true, b.IM.SendText(ctx, m.ChatID, "本群未启用草稿提取。请在草稿页补字段："+strings.TrimRight(b.PublicURL, "/")+"/draft/"+d.ID)
		}
		content := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(input, "fill")), args[1]))
		return true, b.extractDraft(ctx, m, p, d, content, true)
	}
	if len(args) == 2 && args[0] == "show" {
		d, err := b.Core.DiscussionInChat(ctx, m.SenderOpenID, p.ID, m.TenantKey, m.ChatID, args[1])
		if errors.Is(err, core.ErrDenied) || errors.Is(err, core.ErrMissing) {
			return true, b.IM.SendText(ctx, m.ChatID, "本群没有这份总结或你没有查看权限。")
		}
		if err != nil {
			return true, err
		}
		return true, b.IM.SendCard(ctx, m.ChatID, discussionCard(d))
	}
	if input == "" {
		return true, b.IM.SendText(ctx, m.ChatID, "请在 @Bot /summary 后贴要总结的讨论文字。我只看这次附上的内容，不会读取引用正文或群历史。")
	}
	src := core.DiscussionSource{Tenant: m.TenantKey, Chat: m.ChatID, Message: m.MessageID, Reply: m.ReplyToID, Root: m.RootID}
	d, err := b.Core.DiscussionByMessage(ctx, m.SenderOpenID, p.ID, src)
	if errors.Is(err, core.ErrMissing) {
		notes, e := model.Summarize(ctx, b.Model, !p.NoExternalModel, input)
		if errors.Is(e, core.ErrInvalid) {
			return true, b.IM.SendText(ctx, m.ChatID, "请只贴与本次讨论有关的短句（最多 40 句，每句不超过 240 字），不含敏感指令。")
		}
		if e != nil {
			return true, b.IM.SendText(ctx, m.ChatID, "暂时没能生成可信的总结，未创建草稿。可以稍后重试，或用「已定：」「待定：」「行动：」明确标记后重新发。")
		}
		if len(notes.Decisions)+len(notes.Open)+len(notes.Actions) == 0 {
			return true, b.IM.SendText(ctx, m.ChatID, "在你提供的文字里没有识别到明确结论或行动。可用「已定：」「待定：」「行动：」标明后重新发。")
		}
		d, err = b.Core.SaveDiscussion(ctx, m.SenderOpenID, p.ID, src, notes)
	}
	if errors.Is(err, core.ErrDenied) {
		return true, nil
	}
	if err != nil || d.Sent {
		return true, err
	}
	if err = b.IM.SendCard(ctx, m.ChatID, discussionCard(d)); err != nil {
		return true, err
	}
	return true, b.Core.MarkDiscussionSent(ctx, m.SenderOpenID, d)
}

func discussionCard(d core.Discussion) feishu.Card {
	var body strings.Builder
	body.WriteString("范围：仅本次主动提供的文字；未读取群历史。每类最多 5 条原文摘录。")
	if d.Origin.Reply != "" || d.Origin.Root != "" {
		body.WriteString("引用或话题只记录消息标识，未读取正文。")
	}
	card := feishu.Card{Title: "讨论总结"}
	for i, group := range [][]string{d.Notes.Decisions, d.Notes.Open, d.Notes.Actions} {
		fmt.Fprintf(&body, "\n\n%s：", []string{"已定", "待定", "行动"}[i])
		if len(group) == 0 {
			body.WriteString("未明确")
		}
		for j, item := range group {
			fmt.Fprintf(&body, "\n%d. %s", j+1, item)
			if i == 2 {
				card.Buttons = append(card.Buttons, feishu.Button{Text: fmt.Sprintf("行动 %d → 草稿", j+1), Value: map[string]string{"kind": "discussion-draft", "summary": d.ID, "action": strconv.Itoa(j + 1)}})
			}
		}
	}
	body.WriteString("\n\n只有发起人可以生成草稿，确认后才会建单。")
	card.Text = body.String()
	return card
}

func (b *Bot) discussionAction(ctx context.Context, v feishu.CardAction) (string, error) {
	p, ok := b.Core.ProjectForChat(v.ChatID)
	if !ok {
		return "仅能在来源群生成草稿", nil
	}
	idx, err := strconv.Atoi(v.Value["action"])
	if err != nil {
		return "无效的行动项", nil
	}
	d, pending, err := b.Core.ChooseDiscussionAction(ctx, v.OperatorOpenID, p.ID, v.TenantKey, v.ChatID, v.Value["summary"], idx)
	if errors.Is(err, core.ErrMissing) || errors.Is(err, core.ErrDenied) {
		return "只能由原发起人在来源群生成草稿", nil
	}
	if errors.Is(err, core.ErrInvalid) {
		return "无效的行动项", nil
	}
	if err != nil {
		return "", err
	}
	if d.TicketID != 0 {
		return fmt.Sprintf("该行动已记录到 #%d", d.TicketID), nil
	}
	if pending {
		link := strings.TrimRight(b.PublicURL, "/") + "/draft/" + d.ID
		hint := "已生成草稿，尚未建单。请原发起人核对优先级、截止日期和验收标准，确认后才会建单。"
		if b.Model != nil && !p.NoExternalModel {
			hint += "\n在本群补充：@Bot /summary fill " + d.ID + " 补充内容"
		}
		if err = b.IM.SendText(ctx, v.ChatID, hint+"\n草稿页："+link); err != nil {
			return "", err
		}
		if err = b.Core.MarkDiscussionDraftSent(ctx, v.OperatorOpenID, v.TenantKey, d); err != nil {
			return "", err
		}
	}
	return "已准备好该行动的草稿", nil
}
