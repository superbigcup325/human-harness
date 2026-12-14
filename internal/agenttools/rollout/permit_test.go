package rollout

import (
	"bytes"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"team-workbench-bot/internal/agenttools"
)

func fixture(t *testing.T) (*Gate, Binding, Callback, *time.Time) {
	t.Helper()
	d := Destination{"telegram", "bot-test", "local", "test-chat"}
	g, err := New(bytes.Repeat([]byte{2}, 32), map[Destination][]string{d: {"pilot", "other"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	g.now = func() time.Time { return now }
	return g, Binding{d, "pilot", "draft-a", "actor-a", 3}, Callback{d, "pilot", "draft-a", "actor-a", 3, true}, &now
}

func TestAllowlistAndTrustedBindings(t *testing.T) {
	g, b, callback, _ := fixture(t)
	bad := b
	bad.Destination.Chat = "unregistered"
	if _, err := g.Mint(bad, time.Minute); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("allowlist: %v", err)
	}
	bad = b
	bad.Project = "unregistered"
	if _, err := g.Mint(bad, time.Minute); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("project allowlist: %v", err)
	}
	ref, err := g.Mint(b, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := agenttools.Render(agenttools.Telegram, agenttools.Preview{Title: "Preview", Body: "Synthetic draft"}, []agenttools.Action{{Label: "Open", Ref: ref}})
	if err != nil {
		t.Fatal(err)
	}
	payload := rendered.Telegram.ReplyMarkup.InlineKeyboard[0][0].CallbackData
	if len(payload) > 64 {
		t.Fatalf("oversize payload %d", len(payload))
	}
	alternate, err := agenttools.ParseTelegramReference(payload)
	if err != nil || alternate != ref {
		t.Fatalf("cannot unpack %q: %v", payload, err)
	}

	for _, mutate := range []func(*Callback){
		func(c *Callback) { c.Destination.Chat = "another" },
		func(c *Callback) { c.Project = "other" },
		func(c *Callback) { c.Actor = "another" },
		func(c *Callback) { c.Draft = "another" },
		func(c *Callback) { c.CurrentRevision++ },
		func(c *Callback) { c.CanAccessDraft = false },
	} {
		bad := callback
		mutate(&bad)
		if _, err := g.Redeem(ref, bad); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("incorrectly authorized %+v: %v", bad, err)
		}
	}
	char := "A"
	if ref[:1] == char {
		char = "B"
	}
	if _, err := g.Redeem(char+ref[1:], callback); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("tamper: %v", err)
	}
	got, err := g.Redeem(ref, callback)
	if err != nil || got != b {
		t.Fatalf("got %+v: %v", got, err)
	}
	if _, err := g.Redeem(ref, callback); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("replay: %v", err)
	}
}

func TestTTLAndConcurrentSingleUse(t *testing.T) {
	g, b, callback, now := fixture(t)
	if _, err := g.Mint(b, MaxTTL+time.Nanosecond); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("long TTL: %v", err)
	}
	ref, err := g.Mint(b, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	if _, err := g.Redeem(ref, callback); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expiry boundary: %v", err)
	}
	ref, err = g.Mint(b, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := g.Redeem(ref, callback); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if n := wins.Load(); n != 1 {
		t.Fatalf("got %d successful redemptions", n)
	}
}
