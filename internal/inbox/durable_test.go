package inbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Inbox, Config, string, time.Time, Reference) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "events.db")
	c := Config{Key: bytes.Repeat([]byte{51}, 32), Capacity: 3, MaxAttempts: 2, TTL: time.Hour, DedupTTL: time.Minute, Lease: time.Second, BaseBackoff: time.Second, MaxBackoff: 2 * time.Second}
	q, e := Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	return q, c, p, time.Now().UTC().Truncate(time.Millisecond), Reference{TenantKey: "test_t", Kind: Text, ChatType: "group", EventID: "evt_1", MessageID: "om_1", ChatID: "oc_a", ActorOpenID: "ou_a", OccurredAt: time.Now().UTC()}
}
func TestCipherBeforeAckRestartScopeOrderingAndErase(t *testing.T) {
	q, c, p, n, r := fixture(t)
	ctx := context.Background()
	payload := []byte("private fixture message NEVER in file")
	if added, e := q.Enqueue(ctx, r, payload, n); !added || e != nil {
		t.Fatal(added, e)
	}
	if added, e := q.Enqueue(ctx, r, []byte("changed"), n); added || e != nil {
		t.Fatal(added, e)
	}
	r2 := r
	r2.EventID = "next"
	r3 := r
	r3.EventID = "third"
	r3.ChatID = "oc_b"
	for _, r := range []Reference{r2, r3} {
		if _, e := q.Enqueue(ctx, r, payload, n); e != nil {
			t.Fatal(e)
		}
	}
	r4 := r
	r4.EventID = "overflow"
	if _, e := q.Enqueue(ctx, r4, payload, n); !errors.Is(e, ErrFull) {
		t.Fatal(e)
	}
	l, e := q.Claim(ctx, n)
	if e != nil || l.Reference.EventID != r.EventID || !bytes.Equal(l.Payload, payload) {
		t.Fatal(e, l.Reference.EventID)
	}
	if e = q.Close(); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil || bytes.Contains(b, payload) {
		t.Fatal("plaintext on disk", e)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0600 {
		t.Fatal(st.Mode())
	}
	wrong := c
	wrong.Key = bytes.Repeat([]byte{91}, 32)
	if _, e := Open(p, wrong); e == nil {
		t.Fatal("wrong key accepted")
	}
	q, e = Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	other, e := q.Claim(ctx, n)
	if e != nil || other.Reference.EventID != r3.EventID {
		t.Fatal("same chat overtook first", e, other.Reference.EventID)
	}
	if e = q.Ack(ctx, other, n); e != nil {
		t.Fatal(e)
	}
	if _, e = q.Claim(ctx, n); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	again, e := q.Claim(ctx, n.Add(time.Second))
	if e != nil || again.Attempt != 2 || again.Reference.EventID != r.EventID {
		t.Fatal(e)
	}
	if e = q.Ack(ctx, l, n.Add(time.Second)); !errors.Is(e, ErrStaleLease) {
		t.Fatal(e)
	}
	if e = q.Ack(ctx, again, n.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	var body []byte
	var chat, actor string
	e = q.db.QueryRow("SELECT payload,chat,actor FROM feishu_events WHERE tenant=? AND event=?", r.TenantKey, r.EventID).Scan(&body, &chat, &actor)
	if e != nil || len(body) != 0 || chat != "" || actor != "" {
		t.Fatal("terminal data not erased", e)
	}
	if l, e := q.Claim(ctx, n.Add(time.Second)); e != nil || l.Reference.EventID != r2.EventID {
		t.Fatal("second did not run", e)
	}
}
func TestFenceAfterDispatchCrashAndExplicitRecovery(t *testing.T) {
	q, c, p, n, r := fixture(t)
	ctx := context.Background()
	q.Enqueue(ctx, r, []byte("test"), n)
	l, e := q.Claim(ctx, n)
	if e != nil {
		t.Fatal(e)
	}
	if e = q.StartDelivery(ctx, l, n); e != nil {
		t.Fatal(e)
	}
	q.Close()
	q, e = Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	n = n.Add(2 * time.Second)
	if _, e := q.Claim(ctx, n); !errors.Is(e, ErrEmpty) {
		t.Fatal("uncertain delivery ran again", e)
	}
	if e = q.Replay(ctx, r.TenantKey, r.EventID, n); !errors.Is(e, ErrNotReplayable) {
		t.Fatal("blind replay", e)
	}
	if e = q.ResolveUncertain(ctx, r.TenantKey, r.EventID, true, n); e != nil {
		t.Fatal(e)
	}
	l, e = q.Claim(ctx, n)
	if e != nil || l.Attempt != 1 {
		t.Fatal(e)
	}
	if e = q.Fail(ctx, l, n); e != nil {
		t.Fatal(e)
	}
	n = n.Add(time.Second)
	l, e = q.Claim(ctx, n)
	if e != nil {
		t.Fatal(e)
	}
	if e = q.Fail(ctx, l, n); e != nil {
		t.Fatal(e)
	}
	if _, e := q.Claim(ctx, n); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	if e = q.Replay(ctx, r.TenantKey, r.EventID, n); e != nil {
		t.Fatal(e)
	}
	l, e = q.Claim(ctx, n)
	if e != nil {
		t.Fatal(e)
	}
	if e = q.StartDelivery(ctx, l, n); e != nil {
		t.Fatal(e)
	}
	if e = q.Uncertain(ctx, l, n); e != nil {
		t.Fatal(e)
	}
	if e = q.ResolveUncertain(ctx, r.TenantKey, r.EventID, false, n); e != nil {
		t.Fatal(e)
	}
	if _, e := q.Claim(ctx, n); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	_, _ = q.Cleanup(ctx, n.Add(c.TTL))
	var count int
	q.db.QueryRow("SELECT count(*) FROM feishu_events").Scan(&count)
	if count != 0 {
		t.Fatal(count)
	}
}

func TestAuthenticatedScopePayloadLimitsAndOperationalViews(t *testing.T) {
	q, _, p, n, r := fixture(t)
	defer q.Close()
	ctx := context.Background()
	bad := r
	bad.ChatID = ""
	if _, e := q.Enqueue(ctx, bad, []byte("x"), n); !errors.Is(e, ErrInvalid) {
		t.Fatal("missing trusted chat accepted", e)
	}
	if _, e := q.Enqueue(ctx, r, bytes.Repeat([]byte("a"), MaxPayload+1), n); !errors.Is(e, ErrInvalid) {
		t.Fatal("oversize accepted", e)
	}
	old := r
	old.OccurredAt = n.Add(-2 * time.Hour)
	if added, e := q.Enqueue(ctx, old, []byte("x"), n); e != nil || added {
		t.Fatal("expired delivery retained", e)
	}
	if _, e := q.Enqueue(ctx, r, []byte("classified"), n); e != nil {
		t.Fatal(e)
	}
	if _, e := q.db.ExecContext(ctx, "UPDATE feishu_events SET actor='ou_other' WHERE event=?", r.EventID); e != nil {
		t.Fatal(e)
	}
	if _, e := q.Claim(ctx, n); !errors.Is(e, ErrCiphertext) {
		t.Fatal("scope tampering failed open", e)
	}
	l, e := q.List(ctx, "test_t", 20)
	if e != nil || len(l) != 0 {
		t.Fatal("operational list exposed terminal row", l, e)
	}
	if _, e := q.List(ctx, "test_t", 0); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if e := os.Chmod(p, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := Open(p, Config{Key: bytes.Repeat([]byte{51}, 32)}); e == nil {
		t.Fatal("permissive DB accepted")
	}
}
func TestTwoConnectionsOnlyClaimChatHeadOnce(t *testing.T) {
	q, c, p, n, r := fixture(t)
	defer q.Close()
	q2, e := Open(p, c)
	if e != nil {
		t.Fatal(e)
	}
	defer q2.Close()
	ctx := context.Background()
	for _, id := range []string{"e1", "e2"} {
		r.EventID = id
		if _, e := q.Enqueue(ctx, r, []byte("x"), n); e != nil {
			t.Fatal(e)
		}
	}
	start := make(chan struct{})
	out := make(chan string, 10)
	for i := 0; i < 10; i++ {
		db := q
		if i%2 == 0 {
			db = q2
		}
		go func() {
			<-start
			l, e := db.Claim(ctx, n)
			switch {
			case errors.Is(e, ErrEmpty):
				out <- ""
			case e != nil:
				out <- e.Error()
			default:
				out <- l.Reference.EventID
			}
		}()
	}
	close(start)
	wins := 0
	for i := 0; i < 10; i++ {
		s := <-out
		if s == "e1" {
			wins++
		} else if s != "" {
			t.Fatal(s)
		}
	}
	if wins != 1 {
		t.Fatal(wins)
	}
}
