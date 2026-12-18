package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"team-workbench-bot/internal/inbox"
)

func (d *durable) serve(ctx context.Context) {
	// Notifications are a latency optimization; durable recovery does not depend
	// on them, including when work arrived on the previous process.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		worked, e := d.workOne(ctx)
		if e != nil && !errors.Is(e, inbox.ErrEmpty) && ctx.Err() == nil {
			log.Print("feishu: durable event processing deferred or requires inspection")
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-d.wake:
		}
	}
}

type delivery func(context.Context) error

func (d *durable) prepare(ctx context.Context, l inbox.Lease) (delivery, error) {
	r := l.Reference
	if !d.trusted(r.TenantKey, r.ActorOpenID) {
		return nil, nil
	}
	var x eventInput
	// Check the receiving bot before even querying the caller's current policy:
	// a database reused for another app must not leak old scope identifiers.
	if err := json.Unmarshal(l.Payload, &x); err != nil || x.Receiver != d.receiver() {
		return nil, nil
	}
	ok, e := d.policy.AllowReference(ctx, r)
	if e != nil || !ok {
		return nil, e
	}
	switch r.Kind {
	case inbox.Text:
		if d.handlers.Message == nil || d.policy.AllowMessage == nil {
			return nil, nil
		}
		if x.Text == "" || !anchor(x.Parent) || !anchor(x.Root) || (x.Thread != "" && !historyID(x.Thread, "omt_")) {
			return nil, nil
		}
		m := Message{EventID: r.EventID, MessageID: r.MessageID, TenantKey: r.TenantKey, SenderOpenID: r.ActorOpenID, ChatType: r.ChatType, ChatID: r.ChatID, OccurredAt: r.OccurredAt, Text: x.Text, ReplyToID: x.Parent, RootID: x.Root, ThreadID: x.Thread}
		if x.BotMention && d.client.cfg.BotOpenID != "" {
			m.MentionOpenIDs = []string{d.client.cfg.BotOpenID}
		}
		ok, e = d.policy.AllowMessage(ctx, m)
		if e != nil || !ok {
			return nil, e
		}
		return func(c context.Context) error { return d.handlers.Message(c, m) }, nil
	case inbox.Reaction:
		if d.handlers.Reaction == nil || d.policy.ReactionChat == nil {
			return nil, nil
		}
		if x.Emoji == "" {
			return nil, nil
		}
		v := Reaction{EventID: r.EventID, MessageID: r.MessageID, TenantKey: r.TenantKey, OperatorOpenID: r.ActorOpenID, ChatID: r.ChatID, OccurredAt: r.OccurredAt, Emoji: x.Emoji}
		chat, e := d.policy.ReactionChat(ctx, v)
		if e != nil || chat != r.ChatID {
			return nil, e
		}
		return func(c context.Context) error { return d.handlers.Reaction(c, v) }, nil
	}
	return nil, nil
}
func invoke(fn delivery, ctx context.Context) (err error) {
	defer func() {
		if recover() != nil {
			err = errDeliveryUnknown
		}
	}()
	return fn(ctx)
}

var errDeliveryUnknown = errors.New("feishu: delivery outcome requires reconciliation")

func (d *durable) workOne(ctx context.Context) (bool, error) {
	l, e := d.queue.Claim(ctx, d.now())
	if e != nil {
		return false, e
	}
	// A worker must finish inside its lease; a short independent context below
	// permits resolving the fence if the caller cancelled during the handler.
	work, stop := context.WithDeadline(ctx, minTime(d.now().Add(eventWorkTimeout), l.Until))
	defer stop()
	run, e := d.prepare(work, l)
	if e != nil {
		if failErr := d.queue.Fail(ctx, l, d.now()); failErr != nil {
			return true, failErr
		}
		return true, errInboxPolicy
	}
	if run == nil {
		return true, d.queue.Ack(ctx, l, d.now())
	}
	if e = work.Err(); e != nil {
		return true, e
	}
	if e = d.queue.StartDelivery(work, l, d.now()); e != nil {
		return true, e
	}
	e = invoke(run, work)
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if e != nil {
		if fenceErr := d.queue.Uncertain(finish, l, d.now()); fenceErr != nil {
			return true, fenceErr
		}
		return true, errDeliveryUnknown
	}
	return true, d.queue.Ack(finish, l, d.now())
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
