// Package inbox persists only already admitted, normalized Feishu events.
// It derives its lease and deduplication model from the reference-only inbox.
package inbox

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Kind string

const (
	Text       Kind = "text"
	Reaction   Kind = "reaction"
	MaxPayload      = 16 << 10
)

var (
	ErrInvalid       = errors.New("invalid inbox input")
	ErrFull          = errors.New("inbox capacity reached")
	ErrEmpty         = errors.New("no inbox job ready")
	ErrStaleLease    = errors.New("inbox lease expired or superseded")
	ErrNotReplayable = errors.New("event is not in the required recovery state")
	ErrCiphertext    = errors.New("could not authenticate stored event")
	opaque           = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type Reference struct {
	Kind                                                         Kind
	TenantKey, EventID, MessageID, ChatID, ChatType, ActorOpenID string
	OccurredAt                                                   time.Time
}
type Config struct {
	// Key must contain 32 deployment-specific bytes, reserved for this inbox.
	Key                                           []byte
	Capacity, MaxAttempts                         int
	TTL, DedupTTL, Lease, BaseBackoff, MaxBackoff time.Duration
}
type Inbox struct {
	db   *sql.DB
	conf Config
	aead cipher.AEAD
}
type Lease struct {
	Reference Reference
	Payload   []byte
	Attempt   int
	Until     time.Time
	token     string
}

const schema = `
CREATE TABLE IF NOT EXISTS feishu_inbox_key (singleton INTEGER PRIMARY KEY CHECK(singleton=1), fingerprint BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS feishu_events (
 tenant TEXT NOT NULL,event TEXT NOT NULL,kind TEXT NOT NULL,message TEXT NOT NULL,
 chat TEXT NOT NULL,chat_type TEXT NOT NULL,actor TEXT NOT NULL,occurred INTEGER NOT NULL,
 payload BLOB, expires INTEGER NOT NULL,ready INTEGER NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
 lease_until INTEGER NOT NULL DEFAULT 0,token TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL DEFAULT 'queued',
 PRIMARY KEY(tenant,event));
CREATE INDEX IF NOT EXISTS feishu_events_schedule ON feishu_events(state,ready,lease_until);
CREATE INDEX IF NOT EXISTS feishu_events_expiry ON feishu_events(expires);
CREATE INDEX IF NOT EXISTS feishu_events_chat ON feishu_events(tenant,chat,state);
`

func (c *Config) defaults() bool {
	if c.Capacity == 0 {
		c.Capacity = 1024
	}
	if c.MaxAttempts == 0 {
		c.MaxAttempts = 4
	}
	if c.TTL == 0 {
		c.TTL = time.Hour
	}
	if c.DedupTTL == 0 {
		c.DedupTTL = 24 * time.Hour
	}
	if c.Lease == 0 {
		c.Lease = time.Minute
	}
	if c.BaseBackoff == 0 {
		c.BaseBackoff = time.Second
	}
	if c.MaxBackoff == 0 {
		c.MaxBackoff = time.Minute
	}
	return len(c.Key) == 32 && c.Capacity >= 1 && c.Capacity <= 100000 && c.MaxAttempts >= 1 && c.MaxAttempts <= 32 && c.TTL >= time.Millisecond && c.TTL <= 24*time.Hour && c.DedupTTL >= time.Millisecond && c.DedupTTL <= 7*24*time.Hour && c.Lease >= time.Millisecond && c.Lease <= c.TTL && c.BaseBackoff >= time.Millisecond && c.MaxBackoff >= c.BaseBackoff && c.MaxBackoff <= c.TTL
}
func Open(path string, conf Config) (*Inbox, error) {
	if path == "" || path == ":memory:" || !conf.defaults() {
		return nil, ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// SQLite creates journals with the database's mode. Never chmod a preexisting
	// path or silently initialize an existing symlink/world-readable database.
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err == nil {
		if err = f.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("inbox requires a private regular database file")
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	u.RawQuery = "_pragma=busy_timeout(1200)&_pragma=secure_delete(ON)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()
	b, err := aes.NewCipher(conf.Key)
	if err != nil {
		return nil, ErrInvalid
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, conf.Key)
	mac.Write([]byte("human-harness/feishu-inbox/key-check/v1"))
	fingerprint := mac.Sum(nil)
	conf.Key = nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("initialize inbox: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO feishu_inbox_key VALUES(1,?)", fingerprint); err != nil {
		return nil, err
	}
	var saved []byte
	if err = tx.QueryRowContext(ctx, "SELECT fingerprint FROM feishu_inbox_key WHERE singleton=1").Scan(&saved); err != nil {
		return nil, err
	}
	if !hmac.Equal(saved, fingerprint) {
		return nil, errors.New("inbox encryption key does not match")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	ok = true
	return &Inbox{db: db, conf: conf, aead: g}, nil
}
func (q *Inbox) Close() error { return q.db.Close() }
func valid(r Reference) bool {
	return (r.Kind == Text || r.Kind == Reaction) && opaque.MatchString(r.TenantKey) && opaque.MatchString(r.EventID) && strings.HasPrefix(r.MessageID, "om_") && opaque.MatchString(r.MessageID) && strings.HasPrefix(r.ActorOpenID, "ou_") && opaque.MatchString(r.ActorOpenID) && strings.HasPrefix(r.ChatID, "oc_") && opaque.MatchString(r.ChatID) && (r.ChatType == "p2p" || r.ChatType == "group" || r.Kind == Reaction && r.ChatType == "") && !r.OccurredAt.IsZero()
}
func associated(r Reference) []byte {
	b, _ := json.Marshal([]any{"hh.feishu.v1", r.Kind, r.TenantKey, r.EventID, r.MessageID, r.ChatID, r.ChatType, r.ActorOpenID, r.OccurredAt.UnixMilli()})
	return b
}
func (q *Inbox) seal(r Reference, p []byte) ([]byte, error) {
	n := make([]byte, q.aead.NonceSize())
	if _, e := rand.Read(n); e != nil {
		return nil, e
	}
	return q.aead.Seal(n, n, p, associated(r)), nil
}

// Enqueue returns (false,nil) for a duplicate or stale delivery. Rows,
// including terminal deduplication keys, are strictly capacity bounded.
func (q *Inbox) Enqueue(ctx context.Context, r Reference, p []byte, now time.Time) (bool, error) {
	if !valid(r) || now.IsZero() || len(p) == 0 || len(p) > MaxPayload {
		return false, ErrInvalid
	}
	// Do not resurrect an event when the platform delivers it after retention.
	if !r.OccurredAt.After(now.Add(-q.conf.TTL)) || r.OccurredAt.After(now.Add(5*time.Minute)) {
		return false, nil
	}
	if _, e := q.Cleanup(ctx, now); e != nil {
		return false, e
	}
	data, e := q.seal(r, p)
	if e != nil {
		return false, e
	}
	var exists int
	e = q.db.QueryRowContext(ctx, `INSERT INTO feishu_events(tenant,event,kind,message,chat,chat_type,actor,occurred,payload,expires,ready)
 SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE (SELECT COUNT(*) FROM feishu_events)<?
 ON CONFLICT(tenant,event) DO NOTHING RETURNING 1`, r.TenantKey, r.EventID, r.Kind, r.MessageID, r.ChatID, r.ChatType, r.ActorOpenID, r.OccurredAt.UnixMilli(), data, r.OccurredAt.Add(q.conf.TTL).UnixMilli(), now.UnixMilli(), q.conf.Capacity).Scan(&exists)
	if e == nil {
		return true, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return false, e
	}
	e = q.db.QueryRowContext(ctx, "SELECT 1 FROM feishu_events WHERE tenant=? AND event=?", r.TenantKey, r.EventID).Scan(&exists)
	if errors.Is(e, sql.ErrNoRows) {
		return false, ErrFull
	}
	return false, e
}

// Claim fences earlier jobs in the same chat during retries/uncertainty.
// A blocked chat does not prevent claims for unrelated chats.
func (q *Inbox) Claim(ctx context.Context, now time.Time) (Lease, error) {
	if now.IsZero() {
		return Lease{}, ErrInvalid
	}
	if _, e := q.Cleanup(ctx, now); e != nil {
		return Lease{}, e
	}
	var l Lease
	var occurred, until int64
	var payload []byte
	var token [16]byte
	if _, e := rand.Read(token[:]); e != nil {
		return Lease{}, e
	}
	l.token = hex.EncodeToString(token[:])
	n := now.UnixMilli()
	e := q.db.QueryRowContext(ctx, `UPDATE feishu_events SET attempts=attempts+1,lease_until=min(expires,?),token=?
 WHERE rowid=(SELECT e.rowid FROM feishu_events e WHERE e.state='queued' AND e.ready<=? AND e.lease_until<=? AND e.expires>? AND e.attempts<?
 AND NOT EXISTS(SELECT 1 FROM feishu_events prev WHERE prev.tenant=e.tenant AND prev.chat=e.chat AND prev.rowid<e.rowid AND prev.state!='done')
 ORDER BY e.rowid LIMIT 1)
 RETURNING tenant,event,kind,message,chat,chat_type,actor,occurred,payload,attempts,lease_until`, now.Add(q.conf.Lease).UnixMilli(), l.token, n, n, n, q.conf.MaxAttempts).Scan(&l.Reference.TenantKey, &l.Reference.EventID, &l.Reference.Kind, &l.Reference.MessageID, &l.Reference.ChatID, &l.Reference.ChatType, &l.Reference.ActorOpenID, &occurred, &payload, &l.Attempt, &until)
	if errors.Is(e, sql.ErrNoRows) {
		return Lease{}, ErrEmpty
	}
	if e != nil {
		return Lease{}, e
	}
	l.Reference.OccurredAt = time.UnixMilli(occurred).UTC()
	l.Until = time.UnixMilli(until).UTC()
	sz := q.aead.NonceSize()
	if len(payload) >= sz+q.aead.Overhead() {
		l.Payload, e = q.aead.Open(nil, payload[:sz], payload[sz:], associated(l.Reference))
	} else {
		e = ErrCiphertext
	}
	if e != nil {
		if err := q.Ack(ctx, l, now); err != nil {
			return Lease{}, err
		}
		return Lease{}, ErrCiphertext
	}
	return l, nil
}
