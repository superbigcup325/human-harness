package intake

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/model"
)

const choiceTTL = 5 * time.Minute

type intentChoice struct {
	message feishu.Message
	project string
	expires time.Time
	chosen  bool
}

type intentChoices struct {
	sync.Mutex
	pending map[string]intentChoice
	running int
}

func (b *Bot) askIntentChoice(ctx context.Context, m feishu.Message, p core.Project) error {
	var id [16]byte
	if _, e := rand.Read(id[:]); e != nil {
		return e
	}
	ref := hex.EncodeToString(id[:])
	now := time.Now()
	b.choices.Lock()
	if b.choices.pending == nil {
		b.choices.pending = make(map[string]intentChoice)
	}
	for id, c := range b.choices.pending {
		if !c.expires.After(now) {
			delete(b.choices.pending, id)
			continue
		}
		if c.message.ChatID == m.ChatID && c.message.SenderOpenID == m.SenderOpenID && c.message.MessageID == m.MessageID {
			b.choices.Unlock()
			return nil
		}
	}
	if len(b.choices.pending) >= 128 {
		b.choices.Unlock()
		return b.IM.SendText(ctx, m.ChatID, "暂时无法发选择卡，请直接说要总结还是起草。")
	}
	source := m
	source.Text = "根据这段讨论起草工单"
	b.choices.pending[ref] = intentChoice{message: source, project: p.ID, expires: now.Add(choiceTTL)}
	b.choices.Unlock()
	var buttons []feishu.Button
	for _, tool := range intentTools(m.ChatType) {
		if tool.choiceLabel != "" {
			buttons = append(buttons, feishu.Button{Text: tool.choiceLabel, Value: map[string]string{"kind": "intent-choice", "ref": ref, "intent": string(tool.intent)}})
		}
	}
	if e := b.sendContextCard(ctx, m, feishu.Card{Title: "你想要我做什么？", Text: "只有发起人能选择，5 分钟内有效。起草并不会建单。",
		Buttons: buttons}); e != nil {
		b.choices.Lock()
		delete(b.choices.pending, ref)
		b.choices.Unlock()
		return e
	}
	return nil
}

func (b *Bot) selectIntent(ctx context.Context, v feishu.CardAction) (string, error) {
	intent := model.Intent(v.Value["intent"])
	ref := v.Value["ref"]
	b.choices.Lock()
	c, ok := b.choices.pending[ref]
	if !ok || c.chosen || !c.expires.After(time.Now()) || c.message.TenantKey != v.TenantKey || c.message.ChatID != v.ChatID || c.message.SenderOpenID != v.OperatorOpenID {
		b.choices.Unlock()
		return "选项已过期，或你不是原发起人", nil
	}
	tool, allowed := lookupIntentTool(c.message.ChatType, intent)
	if !allowed || tool.choiceLabel == "" {
		b.choices.Unlock()
		return "无效的选项", nil
	}
	if b.choices.running >= 4 {
		b.choices.Unlock()
		return "正在处理其他请求，请稍后再选择", nil
	}
	c.chosen = true
	b.choices.pending[ref] = c
	b.choices.running++
	b.choices.Unlock()
	// Acknowledge the card promptly. Only this bounded, one-use local job runs
	// afterwards; the original authenticated event still defines its scope.
	go func() {
		defer func() { b.choices.Lock(); b.choices.running--; b.choices.Unlock() }()
		work, stop := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
		defer stop()
		b.mu.Lock()
		defer b.mu.Unlock()
		p, ok := b.Core.Project(c.project)
		if work.Err() != nil || !ok {
			return
		}
		if e := b.routeIntent(work, c.message, p, intent, true); e != nil {
			_ = b.IM.SendText(work, c.message.ChatID, "没能完成这次操作。请重新 @ 我。")
		}
	}()
	return "已选择，正在处理", nil
}
