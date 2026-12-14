package feishu

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestAsyncIntakeAcknowledgesWithoutWaitingAndSignalsBackpressure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := newAsyncIntake(ctx, 1)
	handled := make(chan []string, 2)
	var history []string
	h := q.wrap(Handlers{
		Message: func(workCtx context.Context, m Message) error {
			if _, ok := workCtx.Deadline(); !ok {
				t.Error("missing async processing deadline")
			}
			history = append(history, m.MessageID)
			handled <- append([]string(nil), history...)
			return nil
		},
		Reaction: func(_ context.Context, r Reaction) error {
			history = append(history, r.MessageID)
			handled <- append([]string(nil), history...)
			return nil
		},
	})
	if err := h.Message(ctx, Message{MessageID: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Reaction(ctx, Reaction{MessageID: "overflow"}); !errors.Is(err, errEventQueueFull) {
		t.Fatalf("full queue acknowledged: %v", err)
	}
	select {
	case <-handled:
		t.Fatal("callback ran business logic before worker started")
	default:
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		q.serve()
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Error("worker did not stop")
		}
	})
	select {
	case got := <-handled:
		if !reflect.DeepEqual(got, []string{"first"}) {
			t.Fatalf("wrong order: %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not process first event")
	}
	if err := h.Reaction(ctx, Reaction{MessageID: "second"}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-handled:
		if !reflect.DeepEqual(got, []string{"first", "second"}) {
			t.Fatalf("wrong order: %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not process reaction")
	}
	cancel()
	if err := h.Message(ctx, Message{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped worker accepted: %v", err)
	}
}
