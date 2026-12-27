package intake

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/memory"
	"team-workbench-bot/internal/model"
)

type Messenger interface {
	SendText(context.Context, string, string) error
	SendCard(context.Context, string, feishu.Card) error
	GetMessage(context.Context, string) (feishu.Message, error)
}
type Bot struct {
	Memory                                   *memory.Service
	MemoryRedact                             []*regexp.Regexp
	Core                                     core.Workbench
	IM                                       Messenger
	Model                                    model.Adapter
	Queries                                  *WorkbenchQueries
	HelpPrivateProject                       string // Optional narrowed command example for an isolated runner.
	Tenant, OpenID, PublicURL, ReactionEmoji string
	// MVP has one worker. Serialize drafts and keep side effects out of model code.
	mu      sync.Mutex
	choices intentChoices
}

func (b *Bot) trusted(tenant, actor string) bool {
	return b.Tenant != "" && tenant == b.Tenant && actor != "" && actor != b.OpenID
}
func contains(xs []string, a string) bool {
	for _, x := range xs {
		if a == x {
			return true
		}
	}
	return false
}
func (b *Bot) workbenchURL(path string) string {
	if b.PublicURL == "" {
		return ""
	}
	return strings.TrimRight(b.PublicURL, "/") + path
}

func (b *Bot) manualTicketHelp(project string) string {
	if link := b.workbenchURL("/new?project=" + project); link != "" {
		return "可以在网页手动建单：" + link
	}
	return "内置网页未启用，可联系项目负责人处理。"
}

func (b *Bot) Message(ctx context.Context, m feishu.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.message(ctx, m, false)
}
func (b *Bot) message(ctx context.Context, m feishu.Message, forced bool) error {
	if !b.trusted(m.TenantKey, m.SenderOpenID) || m.EventID == "" || m.MessageID == "" || m.ChatID == "" || m.Text == "" {
		return nil
	}
	if handled, err := b.memoryCommand(ctx, m); handled {
		return err
	}
	if handled, err := b.discussionCommand(ctx, m, forced); handled {
		return err
	}
	if handled, err := b.helpCommand(ctx, m, forced); handled {
		return err
	}
	if handled, err := b.queryWorkbench(ctx, m, forced); handled {
		return err
	}
	if m.ChatType != "p2p" && m.ChatType != "group" {
		return nil
	}
	if handled, err := b.resumeReply(ctx, m); handled || err != nil {
		return err
	}
	text := strings.TrimSpace(m.Text)
	cmd := strings.HasPrefix(text, "/ticket ")
	var p core.Project
	var ok bool
	var draft core.Draft
	for _, anchor := range []string{m.ReplyToID, m.RootID} {
		if anchor == "" {
			continue
		}
		x, err := b.Core.Linked(ctx, m.ChatID, m.SenderOpenID, anchor)
		switch {
		case errors.Is(err, core.ErrMissing):
			continue
		case errors.Is(err, core.ErrDenied):
			return nil
		case err != nil:
			return err
		case x.TicketID == 0:
			draft = x
		}
		if draft.ID != "" {
			break
		}
	}
	if m.ChatType == "group" {
		p, ok = b.Core.ProjectForChat(m.ChatID)
		if !ok || (!forced && !cmd && !contains(m.MentionOpenIDs, b.OpenID) && !p.ListenAll && draft.ID == "") {
			return nil
		}
		if cmd {
			text = strings.TrimSpace(strings.TrimPrefix(text, "/ticket "))
		}
	} else if m.ChatType == "p2p" {
		if draft.ID != "" {
			p, ok = b.Core.Project(draft.ProjectID)
		} else if cmd {
			rest := strings.TrimSpace(strings.TrimPrefix(text, "/ticket "))
			code, tail, _ := strings.Cut(rest, " ")
			p, ok = b.Core.Project(code)
			text = tail
		} else {
			vis := b.Core.Visible(ctx, m.SenderOpenID)
			if len(vis) == 1 {
				p, ok = vis[0], true
			} else if len(vis) > 1 && !forced && !strings.HasPrefix(text, "/") {
				allow := true
				for _, project := range vis {
					if project.NoExternalModel {
						allow = false
						break
					}
				}
				if allow {
					if handled, err := b.recognizeIntent(ctx, m, vis[0]); handled || err != nil {
						return err
					}
				}
			}
		}
		if !ok {
			ids := []string{}
			for _, q := range b.Core.Visible(ctx, m.SenderOpenID) {
				ids = append(ids, q.ID)
			}
			if len(ids) == 0 {
				return b.IM.SendText(ctx, m.ChatID, "你暂时没有可建单的项目。")
			}
			return b.IM.SendText(ctx, m.ChatID, "请指定项目并带上原需求：/ticket 项目标识 内容\n可用项目："+strings.Join(ids, "、"))
		}
	} else {
		return nil
	}
	if !ok || (draft.ID != "" && draft.ProjectID != p.ID) {
		return nil
	}
	natural := !cmd && !forced && draft.ID == "" && !strings.HasPrefix(text, "/")
	if natural && (m.ChatType == "p2p" || contains(m.MentionOpenIDs, b.OpenID)) {
		if handled, err := b.recognizeIntent(ctx, m, p); handled || err != nil {
			return err
		}
	}
	return b.extractDraft(ctx, m, p, draft, text, forced || cmd || m.ChatType == "p2p" || contains(m.MentionOpenIDs, b.OpenID))
}

func (b *Bot) extractDraft(ctx context.Context, m feishu.Message, p core.Project, draft core.Draft, text string, explicit bool) error {
	if _, e := b.Core.Role(ctx, p.ID, m.SenderOpenID); e != nil {
		return nil
	}
	if p.NoExternalModel || b.Model == nil {
		if explicit || draft.ID != "" {
			return b.IM.SendText(ctx, m.ChatID, "这个项目未配置可用的模型提取。"+b.manualTicketHelp(p.ID))
		}
		return nil
	}
	if model.Suspicious(text) {
		if e := b.Core.AuditIntake(ctx, m.EventID, m.SenderOpenID, p.ID); e != nil {
			return e
		}
		if explicit {
			return b.IM.SendText(ctx, m.ChatID, "这条消息未自动处理。"+b.manualTicketHelp(p.ID))
		}
		return nil
	}
	result, e := b.Model.Extract(ctx, text, draft.Fields)
	if e != nil {
		if explicit || draft.ID != "" {
			return b.IM.SendText(ctx, m.ChatID, "没能解析这条需求，请稍后重试。"+b.manualTicketHelp(p.ID))
		}
		return nil
	}
	if !result.IsRequest {
		return nil
	}
	source := core.Source{Platform: "feishu", ChatID: m.ChatID, MessageID: m.MessageID}
	if err := b.Core.ApplyFeishuMessage(ctx, m.SenderOpenID, p.ID, source, m.EventID, draft, result.Fields); err != nil {
		return err
	}
	_, e = b.resumeReply(ctx, m)
	return e
}

func (b *Bot) resumeReply(ctx context.Context, m feishu.Message) (bool, error) {
	draft, pending, err := b.Core.FeishuReply(ctx, m.ChatID, m.SenderOpenID, m.MessageID)
	switch {
	case errors.Is(err, core.ErrMissing):
		return false, nil
	case errors.Is(err, core.ErrDenied):
		return true, nil
	case err != nil || !pending:
		return true, err
	}
	if m.ChatType == "group" {
		if p, ok := b.Core.ProjectForChat(m.ChatID); !ok || p.ID != draft.ProjectID {
			return true, nil
		}
	}
	if err := b.sendPrompt(ctx, m, draft); err != nil {
		return true, err
	}
	return true, b.Core.MarkFeishuReplySent(ctx, draft, m.MessageID)
}

func (b *Bot) sendPrompt(ctx context.Context, m feishu.Message, draft core.Draft) error {
	chat := m.ChatID
	if missing := draft.Fields.Missing(); len(missing) > 0 {
		hint := "还缺：" + strings.Join(missing, "、") + "。请直接回复你刚才的那条消息补充。"
		if link := b.workbenchURL("/draft/" + draft.ID); link != "" {
			hint += "也可在网页打开草稿：" + link
		}
		return b.IM.SendText(ctx, chat, hint)
	}
	matches, e := b.Core.Suggest(ctx, draft)
	if e != nil {
		return e
	}
	action := func(label, kind string, n int64) feishu.Button {
		return feishu.Button{Text: label, Value: map[string]string{"draft": draft.ID, "kind": kind, "ticket": strconv.FormatInt(n, 10), "revision": strconv.FormatInt(draft.Revision, 10)}}
	}
	f := draft.Fields
	text := fmt.Sprintf("%s\n优先级：%s；截止：%s\n描述：%s\n验收：%s", clip(f.Title, 160), f.Priority, f.Due, clip(f.Description, 900), clip(f.Acceptance, 500))
	text += b.memoryReference(ctx, m, draft.ProjectID, f.Title)
	if len(matches) > 0 {
		text += "\n疑似重复："
	}
	for _, t := range matches {
		text += fmt.Sprintf("\n#%d %s", t.ID, clip(t.Fields.Title, 120))
	}
	buttons := []feishu.Button{action("确认新建", "create", 0)}
	for _, t := range matches {
		buttons = append(buttons, action(fmt.Sprintf("追加到 #%d", t.ID), "append", t.ID))
	}
	// Full draft and edits are available in the authenticated workbench; only owner can confirm.
	if link := b.workbenchURL("/draft/" + draft.ID); link != "" {
		text += "\n查看或改字段：" + link
	}
	return b.sendContextCard(ctx, m, feishu.Card{Title: "确认工单", Text: model.Redact(text, nil), Buttons: buttons})
}
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
func (b *Bot) Reaction(ctx context.Context, r feishu.Reaction) error {
	if !b.trusted(r.TenantKey, r.OperatorOpenID) || b.ReactionEmoji == "" || r.Emoji != b.ReactionEmoji || r.EventID == "" || r.MessageID == "" {
		return nil
	}
	m, e := b.IM.GetMessage(ctx, r.MessageID)
	if e != nil {
		return e
	}
	// The reactor can only trigger a draft for their own message.
	if m.SenderOpenID != r.OperatorOpenID {
		return nil
	}
	m.EventID = r.EventID
	if m.TenantKey != "" && m.TenantKey != r.TenantKey {
		return nil
	}
	m.TenantKey = r.TenantKey
	if m.ChatType == "" {
		if _, ok := b.Core.ProjectForChat(m.ChatID); ok {
			m.ChatType = "group"
		} else {
			return nil
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.message(ctx, m, true)
}
func (b *Bot) Card(ctx context.Context, v feishu.CardAction) (string, error) {
	if !b.trusted(v.TenantKey, v.OperatorOpenID) {
		return "没有操作权限", nil
	}
	if v.Value["kind"] == "intent-choice" {
		return b.selectIntent(ctx, v)
	}
	if v.Value["kind"] == "discussion-draft" {
		return b.discussionAction(ctx, v)
	}
	x, e := b.Core.Draft(ctx, v.Value["draft"], v.OperatorOpenID)
	if errors.Is(e, core.ErrDenied) || errors.Is(e, core.ErrMissing) {
		return "仅提出者能确认这张草稿", nil
	}
	if e != nil {
		return "", e
	}
	if x.Source.Platform != "feishu" || x.Source.ChatID != v.ChatID {
		return "仅能在原会话确认", nil
	}
	if x.Source.DiscussionID != "" {
		_, err := b.Core.DiscussionInChat(ctx, v.OperatorOpenID, x.ProjectID, v.TenantKey, v.ChatID, x.Source.DiscussionID)
		if errors.Is(err, core.ErrDenied) || errors.Is(err, core.ErrMissing) {
			return "仅能在原项目、原会话确认", nil
		}
		if err != nil {
			return "", err
		}
	}
	var to int64
	switch v.Value["kind"] {
	case "create":
	case "append":
		to, e = strconv.ParseInt(v.Value["ticket"], 10, 64)
		if e != nil || to < 1 {
			return "无效的追加项", nil
		}
	default:
		return "无效的操作", nil
	}
	revision, e := strconv.ParseInt(v.Value["revision"], 10, 64)
	if e != nil {
		return "草稿确认已过期，请重新打开", nil
	}
	id, e := b.Core.Confirm(ctx, v.OperatorOpenID, x.ID, to, revision)
	if errors.Is(e, core.ErrInvalid) {
		return "草稿已变更、未填全，或目标工单已经关闭，请重新核对", nil
	}
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("已记录到 #%d", id), nil
}
