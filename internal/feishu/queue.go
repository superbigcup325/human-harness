package feishu

import (
	"context"
	"errors"
	"log"
	"time"
)

const (
	eventQueueCapacity = 128
	eventWorkTimeout   = 40 * time.Second
	cardActionTimeout  = 2300 * time.Millisecond
)

var errEventQueueFull = errors.New("feishu: incoming event queue is full")

type workItem struct {
	kind string // constant operation name, never user input
	run  func(context.Context) error
}

// asyncIntake acknowledges accepted delivery before model/network work. This
// bounded queue is in-memory; accepted events not processed before restart may
// be lost. Durable delivery is separate from business write idempotency.
type asyncIntake struct {
	ctx   context.Context
	items chan workItem
}

func newAsyncIntake(ctx context.Context, capacity int) *asyncIntake {
	return &asyncIntake{ctx: ctx, items: make(chan workItem, capacity)}
}

func (q *asyncIntake) enqueue(item workItem) error {
	if err := q.ctx.Err(); err != nil {
		return err
	}
	select {
	case <-q.ctx.Done():
		return q.ctx.Err()
	case q.items <- item:
		return nil
	default:
		// Return a non-success response; the platform can redeliver.
		return errEventQueueFull
	}
}

func (q *asyncIntake) serve() {
	for {
		select {
		case <-q.ctx.Done():
			return
		case item := <-q.items:
			if q.ctx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(q.ctx, eventWorkTimeout)
			err := item.run(ctx)
			cancel()
			if err != nil && q.ctx.Err() == nil {
				log.Printf("feishu: queued %s handling failed", item.kind)
			}
		}
	}
}

func (q *asyncIntake) wrap(in Handlers) Handlers {
	out := Handlers{Card: in.Card}
	if in.Message != nil {
		out.Message = func(_ context.Context, message Message) error {
			return q.enqueue(workItem{kind: "message", run: func(ctx context.Context) error {
				return in.Message(ctx, message)
			}})
		}
	}
	if in.Reaction != nil {
		out.Reaction = func(_ context.Context, reaction Reaction) error {
			return q.enqueue(workItem{kind: "reaction", run: func(ctx context.Context) error {
				return in.Reaction(ctx, reaction)
			}})
		}
	}
	return out
}
