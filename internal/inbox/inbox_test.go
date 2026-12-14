package inbox

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func setup(t *testing.T) (string, time.Time, Config, Reference) {
	t.Helper()
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	return filepath.Join(t.TempDir(), "inbox.sqlite"), now, Config{Capacity: 2, MaxAttempts: 3, TTL: time.Hour, DedupTTL: time.Minute, Lease: 5 * time.Second, BaseBackoff: 2 * time.Second, MaxBackoff: 8 * time.Second}, Reference{Kind: Text, TenantKey: "tenant", EventID: "event1", MessageID: "om_message", ChatID: "oc_chat", ActorOpenID: "ou_user", OccurredAt: now}
}
func TestRestartLeaseBackoffAndTombstone(t *testing.T) {
	p, now, c, ref := setup(t)
	ctx := context.Background()
	q, e := Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	if add, e := q.Enqueue(ctx, ref, now); e != nil || !add {
		t.Fatal(add, e)
	}
	l, e := q.Claim(ctx, now)
	if e != nil || l.Attempt != 1 {
		t.Fatal(l, e)
	}
	if e = q.Close(); e != nil {
		t.Fatal(e)
	}
	q, e = Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if _, e = q.Claim(ctx, now.Add(time.Second)); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	again, e := q.Claim(ctx, now.Add(5*time.Second))
	if e != nil || again.Attempt != 2 {
		t.Fatal(again, e)
	}
	if e = q.Ack(ctx, l, now.Add(5*time.Second)); !errors.Is(e, ErrStaleLease) {
		t.Fatal(e)
	}
	if e = q.Fail(ctx, again, now.Add(5*time.Second)); e != nil {
		t.Fatal(e)
	}
	if _, e = q.Claim(ctx, now.Add(8*time.Second)); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	last, e := q.Claim(ctx, now.Add(9*time.Second))
	if e != nil || last.Attempt != 3 {
		t.Fatal(last, e)
	}
	if e = q.Ack(ctx, last, now.Add(10*time.Second)); e != nil {
		t.Fatal(e)
	}
	if yes, e := q.Enqueue(ctx, ref, now.Add(11*time.Second)); e != nil || yes {
		t.Fatal(yes, e)
	}
	var msg, actor, chat string
	if e = q.db.QueryRow("SELECT message,actor,chat FROM feishu_inbox_v1 WHERE event=?", ref.EventID).Scan(&msg, &actor, &chat); e != nil || msg != "" || actor != "" || chat != "" {
		t.Fatal(msg, actor, chat, e)
	}
	if yes, e := q.Enqueue(ctx, ref, now.Add(71*time.Second)); e != nil || !yes {
		t.Fatal(yes, e)
	}
}
func TestCapacityAndCompetingClaims(t *testing.T) {
	p, now, c, ref := setup(t)
	ctx := context.Background()
	q, e := Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	other, e := Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	for _, id := range []string{"1", "2", "3", "2"} {
		ref.EventID = id
		yes, e := q.Enqueue(ctx, ref, now)
		if id == "3" {
			if !errors.Is(e, ErrFull) {
				t.Fatal(e)
			}
		} else if e != nil {
			t.Fatal(e)
		} else if id == "1" && !yes {
			t.Fatal("new event lost")
		}
	}
	var w sync.WaitGroup
	got := make(chan string, 10)
	for i := 0; i < 10; i++ {
		which := q
		if i%2 == 1 {
			which = other
		}
		w.Go(func() {
			l, e := which.Claim(ctx, now)
			if errors.Is(e, ErrEmpty) {
				return
			}
			if e != nil {
				t.Error(e)
				return
			}
			got <- l.Reference.EventID
		})
	}
	w.Wait()
	close(got)
	ids := map[string]bool{}
	for id := range got {
		if ids[id] {
			t.Fatalf("claimed twice %s", id)
		}
		ids[id] = true
	}
	if len(ids) != 2 {
		t.Fatal(ids)
	}
}
