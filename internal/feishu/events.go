package feishu

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

type discardSDKLogger struct{}

func (discardSDKLogger) Debug(context.Context, ...interface{}) {}
func (discardSDKLogger) Info(context.Context, ...interface{})  {}
func (discardSDKLogger) Warn(context.Context, ...interface{})  {}
func (discardSDKLogger) Error(context.Context, ...interface{}) {}

// Run receives events via the official WebSocket SDK. An operator must enable
// long connection event and card callbacks in the Feishu console. There is no
// public webhook. Cancellation is owned by the caller and stops the SDK run.
func (c *Client) Run(ctx context.Context, handlers Handlers) error {
	if c.cfg.TenantKey == "" {
		return errors.New("feishu: WebSocket events require a configured tenant")
	}
	intakeCtx, cancelIntake := context.WithCancel(ctx)
	intake := newAsyncIntake(intakeCtx, eventQueueCapacity)
	done := make(chan struct{})
	go func() {
		defer close(done)
		intake.serve()
	}()
	defer func() {
		cancelIntake()
		<-done
	}()
	return c.runWebSocket(ctx, intake.wrap(handlers))
}

// The official SDK calls the dispatcher before writing the event response.
// Returning a callback error makes the SDK send code 500 instead of 200; it
// is not evidence that Feishu will redeliver this particular event.
func (c *Client) runWebSocket(ctx context.Context, handlers Handlers) error {
	d := c.dispatcher(handlers)
	ws := larkws.NewClient(c.cfg.AppID, c.cfg.AppSecret,
		larkws.WithDomain(c.cfg.APIBase),
		larkws.WithHttpClient(c.http),
		larkws.WithEventHandler(d),
		larkws.WithLogger(discardSDKLogger{}),
	)
	if err := ws.Start(ctx); err != nil && ctx.Err() == nil {
		return errors.New("feishu: WebSocket session failed; check app permissions and connectivity")
	}
	return ctx.Err()
}

func (c *Client) dispatcher(handlers Handlers) *dispatcher.EventDispatcher {
	d := dispatcher.NewEventDispatcher("", "")
	d.InitConfig(func(config *larkcore.Config) {
		config.Logger = discardSDKLogger{}
	})
	d.OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
		m, ok := c.normalizeMessage(event)
		if !ok || handlers.Message == nil {
			return nil
		}
		return handlers.Message(ctx, m)
	})
	d.OnP2MessageReactionCreatedV1(func(ctx context.Context, event *larkim.P2MessageReactionCreatedV1) error {
		m, ok := c.normalizeReaction(event)
		if !ok || handlers.Reaction == nil {
			return nil
		}
		return handlers.Reaction(ctx, m)
	})
	d.OnP2CardActionTrigger(func(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		m, ok := c.normalizeCard(event)
		if !ok || handlers.Card == nil {
			return nil, nil
		}
		cardCtx, cancel := context.WithTimeout(ctx, cardActionTimeout)
		defer cancel()
		toast, err := handlers.Card(cardCtx, m)
		if err != nil {
			// Never leak business errors, user input, or secrets into Feishu toasts.
			return &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: "error", Content: "无法处理这次操作，请重试。"}}, nil
		}
		if toast == "" {
			return nil, nil
		}
		return &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: "success", Content: toast}}, nil
	})
	return d
}

func value(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (c *Client) trustedHeader(base *larkevent.EventV2Base) (*larkevent.EventHeader, bool) {
	if base == nil || base.Header == nil {
		return nil, false
	}
	h := base.Header
	return h, h.EventID != "" && h.AppID == c.cfg.AppID &&
		c.cfg.TenantKey != "" && h.TenantKey == c.cfg.TenantKey
}

func eventTime(values ...string) time.Time {
	for _, raw := range values {
		millis, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && millis > 0 {
			return time.UnixMilli(millis).UTC()
		}
	}
	return time.Time{}
}

// Only Feishu-provided mention metadata can mark a message as mentioning the
// bot. Remove its placeholder from text without replacing user mentions.
var mentionPattern = regexp.MustCompile(`@_user_[0-9]+`)

func (c *Client) normalizeMessage(e *larkim.P2MessageReceiveV1) (Message, bool) {
	if e == nil || e.Event == nil || e.Event.Sender == nil || e.Event.Message == nil {
		return Message{}, false
	}
	h, ok := c.trustedHeader(e.EventV2Base)
	sender, msg := e.Event.Sender, e.Event.Message
	if !ok || value(sender.SenderType) != "user" || sender.SenderId == nil ||
		(value(sender.TenantKey) != "" && value(sender.TenantKey) != h.TenantKey) {
		return Message{}, false
	}
	text, isText := textContent(value(msg.MessageType), value(msg.Content))
	m := Message{EventID: h.EventID, TenantKey: h.TenantKey,
		OccurredAt: eventTime(value(msg.CreateTime), h.CreateTime),
		MessageID:  value(msg.MessageId), ChatID: value(msg.ChatId), ChatType: value(msg.ChatType),
		SenderOpenID: value(sender.SenderId.OpenId), Text: text,
		ReplyToID: value(msg.ParentId), RootID: value(msg.RootId), ThreadID: value(msg.ThreadId),
	}
	if m.MessageID == "" || m.ChatID == "" || m.SenderOpenID == "" || !isText ||
		(m.ChatType != "group" && m.ChatType != "p2p") {
		return Message{}, false
	}
	remove := map[string]bool{}
	for _, mention := range msg.Mentions {
		if mention == nil || mention.Id == nil || value(mention.Id.OpenId) == "" {
			continue
		}
		openID := value(mention.Id.OpenId)
		m.MentionOpenIDs = append(m.MentionOpenIDs, openID)
		if openID == c.cfg.BotOpenID {
			remove[value(mention.Key)] = true
		}
	}
	if len(remove) > 0 {
		m.Text = strings.TrimSpace(mentionPattern.ReplaceAllStringFunc(m.Text, func(token string) string {
			if remove[token] {
				return ""
			}
			return token
		}))
	}
	return m, true
}

func (c *Client) normalizeReaction(e *larkim.P2MessageReactionCreatedV1) (Reaction, bool) {
	if e == nil || e.Event == nil || e.Event.UserId == nil || e.Event.ReactionType == nil {
		return Reaction{}, false
	}
	h, ok := c.trustedHeader(e.EventV2Base)
	if !ok || value(e.Event.OperatorType) != "user" {
		return Reaction{}, false
	}
	// The official reaction payload has no chat ID. The caller may obtain the
	// authoritative source chat reference with GetMessage after tenant checks.
	m := Reaction{EventID: h.EventID, TenantKey: h.TenantKey,
		OccurredAt: eventTime(value(e.Event.ActionTime), h.CreateTime),
		MessageID:  value(e.Event.MessageId), OperatorOpenID: value(e.Event.UserId.OpenId),
		Emoji: value(e.Event.ReactionType.EmojiType),
	}
	return m, m.MessageID != "" && m.OperatorOpenID != "" && m.Emoji != ""
}

func (c *Client) normalizeCard(e *callback.CardActionTriggerEvent) (CardAction, bool) {
	if e == nil || e.Event == nil || e.Event.Action == nil || e.Event.Operator == nil || e.Event.Context == nil {
		return CardAction{}, false
	}
	h, ok := c.trustedHeader(e.EventV2Base)
	op := e.Event.Operator
	if !ok || (value(op.TenantKey) != "" && value(op.TenantKey) != h.TenantKey) {
		return CardAction{}, false
	}
	m := CardAction{EventID: h.EventID, TenantKey: h.TenantKey,
		OccurredAt: eventTime(h.CreateTime),
		MessageID:  e.Event.Context.OpenMessageID, ChatID: e.Event.Context.OpenChatID,
		OperatorOpenID: op.OpenID, Value: map[string]string{},
	}
	for key, v := range e.Event.Action.Value {
		s, ok := v.(string)
		if !ok {
			return CardAction{}, false
		}
		m.Value[key] = s
	}
	return m, m.MessageID != "" && m.ChatID != "" && m.OperatorOpenID != "" && len(m.Value) > 0
}
