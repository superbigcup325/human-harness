package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"team-workbench-bot/internal/inbox"
)

// DurablePolicy is evaluated after Feishu's application, tenant, user and
// message-type checks, before retaining an event, and again on worker pickup.
// Policy checks must be read-only. They must never invoke business handlers.
// Refuse ordinary/unrelated group traffic in AllowMessage rather than storing
// an entire group history to decide later.
type DurablePolicy struct {
	AllowMessage   func(context.Context, Message) (bool, error)
	AllowReference func(context.Context, inbox.Reference) (bool, error)
	// A reaction has no trusted ChatID on ingress. Return an authorized source chat
	// (or "" to ignore). During replay ChatID is the authenticated stored binding.
	// If no safe source binding is available, leave this nil to ignore reactions.
	ReactionChat func(context.Context, Reaction) (string, error)
	// Optional existing application redaction rules; applied BEFORE encryption.
	ScrubText func(string) string
}

var (
	errInboxUnavailable = errors.New("feishu: durable intake unavailable")
	errInboxPolicy      = errors.New("feishu: durable intake policy unavailable")
	errOversizedEvent   = errors.New("feishu: normalized event exceeds durable intake limits")
)

type durable struct {
	client   *Client
	queue    *inbox.Inbox
	handlers Handlers
	policy   DurablePolicy
	wake     chan struct{}
	now      func() time.Time
}

// No names, third-party mention IDs, headers, private credentials, or raw SDK
// envelopes. The strict size bound applies both before and after JSON encoding.
type receiver struct {
	App string `json:"app"`
	Bot string `json:"bot,omitempty"`
}

func (d *durable) receiver() receiver { return receiver{d.client.cfg.AppID, d.client.cfg.BotOpenID} }

type eventInput struct {
	Receiver   receiver `json:"receiver"`
	Text       string   `json:"text,omitempty"`
	Parent     string   `json:"parent,omitempty"`
	Root       string   `json:"root,omitempty"`
	Thread     string   `json:"thread,omitempty"`
	BotMention bool     `json:"bot_mention,omitempty"`
	Emoji      string   `json:"emoji,omitempty"`
}

func newDurable(c *Client, q *inbox.Inbox, h Handlers, p DurablePolicy) (*durable, error) {
	if c == nil || q == nil || c.cfg.TenantKey == "" || p.AllowReference == nil || h.Message != nil && p.AllowMessage == nil {
		return nil, errInboxPolicy
	}
	return &durable{client: c, queue: q, handlers: h, policy: p, wake: make(chan struct{}, 1), now: time.Now}, nil
}

// RunDurable replaces the volatile message queue. Interactive card responses
// remain synchronous and retain their existing ownership and revision checks.
func (c *Client) RunDurable(ctx context.Context, handlers Handlers, q *inbox.Inbox, p DurablePolicy) error {
	d, e := newDurable(c, q, handlers, p)
	if e != nil {
		return e
	}
	life, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); d.serve(life) }()
	defer func() { stop(); <-done }()
	return c.runWebSocket(ctx, d.ingress())
}
func (d *durable) trusted(tenant, actor string) bool {
	return tenant == d.client.cfg.TenantKey && actor != "" && actor != d.client.cfg.BotOpenID
}
func (d *durable) ingress() Handlers {
	out := Handlers{Card: d.handlers.Card}
	if d.handlers.Message != nil {
		out.Message = d.admitMessage
	}
	if d.handlers.Reaction != nil && d.policy.ReactionChat != nil {
		out.Reaction = d.admitReaction
	}
	return out
}
func (d *durable) admitMessage(ctx context.Context, m Message) error {
	if !d.trusted(m.TenantKey, m.SenderOpenID) || m.Text == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok, e := d.policy.AllowMessage(ctx, m)
	if e != nil {
		return errInboxPolicy
	}
	if !ok {
		return nil
	}
	r := inbox.Reference{Kind: inbox.Text, TenantKey: m.TenantKey, EventID: m.EventID, MessageID: m.MessageID, ChatID: m.ChatID, ChatType: m.ChatType, ActorOpenID: m.SenderOpenID, OccurredAt: m.OccurredAt}
	ok, e = d.policy.AllowReference(ctx, r)
	if e != nil {
		return errInboxPolicy
	}
	if !ok {
		return nil
	}
	// Optional reply anchors must be opaque Feishu message IDs, not arbitrary text.
	if len(m.Text) > 12000 || !anchor(m.RootID) || !anchor(m.ReplyToID) || (m.ThreadID != "" && !historyID(m.ThreadID, "omt_")) {
		return errOversizedEvent
	}
	text := m.Text
	if d.policy.ScrubText != nil {
		text = d.policy.ScrubText(text)
	}
	return d.put(ctx, r, eventInput{Receiver: d.receiver(), Text: text, Parent: m.ReplyToID, Root: m.RootID, Thread: m.ThreadID, BotMention: d.client.cfg.BotOpenID != "" && slices.Contains(m.MentionOpenIDs, d.client.cfg.BotOpenID)})
}
func anchor(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 128 || !strings.HasPrefix(s, "om_") {
		return false
	}
	for _, c := range s[3:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return len(s) > 3
}
func (d *durable) admitReaction(ctx context.Context, v Reaction) error {
	if !d.trusted(v.TenantKey, v.OperatorOpenID) || v.Emoji == "" || len(v.Emoji) > 128 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	chat, e := d.policy.ReactionChat(ctx, v)
	if e != nil {
		return errInboxPolicy
	}
	if chat == "" {
		return nil
	}
	r := inbox.Reference{Kind: inbox.Reaction, TenantKey: v.TenantKey, EventID: v.EventID, MessageID: v.MessageID, ChatID: chat, ActorOpenID: v.OperatorOpenID, OccurredAt: v.OccurredAt}
	ok, e := d.policy.AllowReference(ctx, r)
	if e != nil {
		return errInboxPolicy
	}
	if !ok {
		return nil
	}
	return d.put(ctx, r, eventInput{Receiver: d.receiver(), Emoji: v.Emoji})
}
func (d *durable) put(ctx context.Context, r inbox.Reference, body eventInput) error {
	b, e := json.Marshal(body)
	if e != nil || len(b) > inbox.MaxPayload {
		return errOversizedEvent
	}
	added, e := d.queue.Enqueue(ctx, r, b, d.now())
	if e != nil {
		return errInboxUnavailable
	}
	if added {
		select {
		case d.wake <- struct{}{}:
		default:
		}
	}
	return nil
}
