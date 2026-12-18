package intake

import (
	"context"
	"errors"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

func (b *Bot) recognizeIntent(ctx context.Context, m feishu.Message, p core.Project) (bool, error) {
	classifier, ok := b.Model.(model.IntentClassifier)
	if !ok || p.NoExternalModel {
		return false, nil
	}
	p, authorized := b.intentProject(ctx, m, p)
	if !authorized || p.NoExternalModel {
		return true, nil
	}
	if model.Suspicious(m.Text) {
		if e := b.Core.AuditIntake(ctx, m.EventID, m.SenderOpenID, p.ID); e != nil {
			return true, e
		}
		return true, b.IM.SendText(ctx, m.ChatID, "这条消息未自动处理。")
	}
	intent, e := classifier.ClassifyIntent(ctx, m.Text)
	if e != nil {
		return true, b.IM.SendText(ctx, m.ChatID, "暂时没能识别你的意思，可以稍后重试或用 /help。")
	}
	return true, b.routeIntent(ctx, m, p, intent, false)
}

// intentProject derives authority only from the authenticated message and
// existing project binding. Call before classification and again before tools.
func (b *Bot) intentProject(ctx context.Context, m feishu.Message, p core.Project) (core.Project, bool) {
	if !b.trusted(m.TenantKey, m.SenderOpenID) {
		return core.Project{}, false
	}
	switch m.ChatType {
	case "group":
		bound, ok := b.Core.ProjectForChat(m.ChatID)
		if !ok || bound.ID != p.ID || !contains(m.MentionOpenIDs, b.OpenID) {
			return core.Project{}, false
		}
		p = bound
	case "p2p":
		current, ok := b.Core.Project(p.ID)
		if !ok {
			return core.Project{}, false
		}
		p = current
	default:
		return core.Project{}, false
	}
	_, err := b.Core.Role(ctx, p.ID, m.SenderOpenID)
	return p, err == nil
}

func (b *Bot) routeIntent(ctx context.Context, m feishu.Message, p core.Project, intent model.Intent, fromChoice bool) error {
	p, authorized := b.intentProject(ctx, m, p)
	if !authorized || p.NoExternalModel {
		return nil
	}
	tool, ok := lookupIntentTool(m.ChatType, intent)
	if !ok {
		return b.IM.SendText(ctx, m.ChatID, unavailableIntentText(m.ChatType, intent))
	}
	return tool.run(b, ctx, intentInvocation{message: m, project: p, fromChoice: fromChoice})
}

func (b *Bot) sendContextCard(ctx context.Context, m feishu.Message, card feishu.Card) error {
	if m.ThreadID != "" {
		if reply, ok := b.IM.(discussionThreadReplier); ok {
			return reply.ReplyDiscussionCard(ctx, m.MessageID, card)
		}
		return errors.New("feishu: topic replies are unavailable")
	}
	return b.IM.SendCard(ctx, m.ChatID, card)
}
