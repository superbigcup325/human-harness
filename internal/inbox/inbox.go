// Package inbox is an opt-in, reference-only queue for verified Feishu events.
package inbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Kind string

const (
	Text     Kind = "text"
	Reaction Kind = "reaction"
)

var (
	ErrInvalid    = errors.New("invalid inbox input")
	ErrFull       = errors.New("inbox capacity reached")
	ErrEmpty      = errors.New("no inbox job ready")
	ErrStaleLease = errors.New("inbox lease expired or superseded")
	opaque        = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// Reference must be derived from a verified, allowlisted event. It intentionally
// cannot carry message text, reaction bodies, credentials, or arbitrary attributes.
// ActorOpenID is the message sender (Text) or reactor (Reaction). ChatID is
// mandatory for Text; Reaction has no chat ID in some verified event schemas.
type Reference struct {
	Kind                                               Kind
	TenantKey, EventID, MessageID, ChatID, ActorOpenID string
	OccurredAt                                         time.Time
}

type Config struct {
	Capacity                                      int
	MaxAttempts                                   int
	TTL, DedupTTL, Lease, BaseBackoff, MaxBackoff time.Duration
}

// Inbox owns one file-backed SQLite connection; multiple process instances use
// SQLite's atomic write statements for claiming and admission.
type Inbox struct {
	db   *sql.DB
	conf Config
}

type Lease struct {
	Reference Reference
	Attempt   int
	Until     time.Time
	token     string
}

const schema = `
CREATE TABLE IF NOT EXISTS feishu_inbox_v1 (
 tenant TEXT NOT NULL, event TEXT NOT NULL,
 kind TEXT NOT NULL, message TEXT NOT NULL, chat TEXT NOT NULL, actor TEXT NOT NULL,
 occurred INTEGER NOT NULL, expires INTEGER NOT NULL, ready INTEGER NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0, lease_until INTEGER NOT NULL DEFAULT 0,
 token TEXT NOT NULL DEFAULT '', done INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(tenant,event)
);
CREATE INDEX IF NOT EXISTS feishu_inbox_v1_schedule
ON feishu_inbox_v1(done,ready,lease_until);
CREATE INDEX IF NOT EXISTS feishu_inbox_v1_expiry ON feishu_inbox_v1(expires);
`

func Open(path string, c Config) (*Inbox, error) {
	if path == "" || path == ":memory:" {
		return nil, ErrInvalid
	}
	if c.Capacity == 0 {
		c.Capacity = 1024
	}
	if c.MaxAttempts == 0 {
		c.MaxAttempts = 4
	}
	if c.TTL == 0 {
		c.TTL = 24 * time.Hour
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
	if c.Capacity < 1 || c.Capacity > 100_000 || c.MaxAttempts < 1 || c.MaxAttempts > 32 ||
		c.TTL < time.Millisecond || c.TTL > 7*24*time.Hour ||
		c.DedupTTL < time.Millisecond || c.DedupTTL > 7*24*time.Hour ||
		c.Lease < time.Millisecond || c.Lease > c.TTL ||
		c.BaseBackoff < time.Millisecond || c.MaxBackoff < c.BaseBackoff || c.MaxBackoff > c.TTL {
		return nil, ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	u.RawQuery = "_pragma=busy_timeout(3000)&_pragma=secure_delete(ON)"
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize inbox: %w", err)
	}
	return &Inbox{db: db, conf: c}, nil
}

func (q *Inbox) Close() error { return q.db.Close() }

func valid(r Reference) bool {
	return (r.Kind == Text || r.Kind == Reaction) && opaque.MatchString(r.TenantKey) &&
		opaque.MatchString(r.EventID) && strings.HasPrefix(r.MessageID, "om_") && opaque.MatchString(r.MessageID) &&
		(strings.HasPrefix(r.ActorOpenID, "ou_") && opaque.MatchString(r.ActorOpenID)) &&
		((r.Kind == Reaction && r.ChatID == "") || (strings.HasPrefix(r.ChatID, "oc_") && opaque.MatchString(r.ChatID))) &&
		!r.OccurredAt.IsZero()
}

// Enqueue returns added=false,nil for an existing event in the deduplication
// window. Completed rows count towards capacity until their expiry; duplicates
// still succeed at capacity. Callers must pass a trusted current clock value.
func (q *Inbox) Enqueue(ctx context.Context, r Reference, now time.Time) (added bool, err error) {
	if !valid(r) || now.IsZero() {
		return false, ErrInvalid
	}
	if _, err = q.Cleanup(ctx, now); err != nil {
		return false, err
	}
	var found int
	err = q.db.QueryRowContext(ctx, `INSERT INTO feishu_inbox_v1(tenant,event,kind,message,chat,actor,occurred,expires,ready)
SELECT ?,?,?,?,?,?,?,?,? WHERE (SELECT COUNT(*) FROM feishu_inbox_v1) < ?
ON CONFLICT(tenant,event) DO NOTHING RETURNING 1`, r.TenantKey, r.EventID, r.Kind, r.MessageID, r.ChatID, r.ActorOpenID,
		r.OccurredAt.UnixMilli(), now.Add(q.conf.TTL).UnixMilli(), now.UnixMilli(), q.conf.Capacity).Scan(&found)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	err = q.db.QueryRowContext(ctx, `SELECT 1 FROM feishu_inbox_v1 WHERE tenant=? AND event=?`, r.TenantKey, r.EventID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrFull
	}
	return false, err
}

// Claim atomically reserves one ready job. Attempts include interrupted workers;
// expired leases become eligible again when budget and TTL allow.
func (q *Inbox) Claim(ctx context.Context, now time.Time) (Lease, error) {
	if now.IsZero() {
		return Lease{}, ErrInvalid
	}
	if _, err := q.Cleanup(ctx, now); err != nil {
		return Lease{}, err
	}
	var l Lease
	var occurred, until int64
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return l, err
	}
	l.token = hex.EncodeToString(b[:])
	ms := now.UnixMilli()
	err := q.db.QueryRowContext(ctx, `UPDATE feishu_inbox_v1
SET attempts=attempts+1,lease_until=min(expires,?),token=?
WHERE rowid=(SELECT rowid FROM feishu_inbox_v1
 WHERE done=0 AND ready<=? AND lease_until<=? AND expires>? AND attempts<?
 ORDER BY ready,rowid LIMIT 1)
RETURNING tenant,event,kind,message,chat,actor,occurred,attempts,lease_until`,
		now.Add(q.conf.Lease).UnixMilli(), l.token, ms, ms, ms, q.conf.MaxAttempts).Scan(
		&l.Reference.TenantKey, &l.Reference.EventID, &l.Reference.Kind, &l.Reference.MessageID, &l.Reference.ChatID,
		&l.Reference.ActorOpenID, &occurred, &l.Attempt, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return Lease{}, ErrEmpty
	}
	if err != nil {
		return Lease{}, err
	}
	l.Reference.OccurredAt = time.UnixMilli(occurred).UTC()
	l.Until = time.UnixMilli(until).UTC()
	return l, nil
}

// Ack retains only the event key as a short deduplication tombstone.
func (q *Inbox) Ack(ctx context.Context, l Lease, now time.Time) error {
	return q.complete(ctx, l, now)
}

// Fail schedules a capped exponential retry without storing error contents.
// A final failure leaves a key-only deduplication tombstone.
func (q *Inbox) Fail(ctx context.Context, l Lease, now time.Time) error {
	if l.Attempt >= q.conf.MaxAttempts {
		return q.complete(ctx, l, now)
	}
	delay := q.conf.BaseBackoff
	for i := 1; i < l.Attempt && delay < q.conf.MaxBackoff; i++ {
		delay = min(delay*2, q.conf.MaxBackoff)
	}
	return q.resolve(ctx, l, now, `ready=min(expires,?),lease_until=0,token=''`, now.Add(delay).UnixMilli())
}

func (q *Inbox) complete(ctx context.Context, l Lease, now time.Time) error {
	return q.resolve(ctx, l, now, `done=1,kind='',message='',chat='',actor='',occurred=0,ready=0,attempts=0,
 lease_until=0,token='',expires=?`, now.Add(q.conf.DedupTTL).UnixMilli())
}

func (q *Inbox) resolve(ctx context.Context, l Lease, now time.Time, set string, arg int64) error {
	if now.IsZero() || l.token == "" {
		return ErrInvalid
	}
	r, e := q.db.ExecContext(ctx, `UPDATE feishu_inbox_v1 SET `+set+`
 WHERE tenant=? AND event=? AND token=? AND attempts=? AND done=0 AND lease_until>? AND expires>?`,
		arg, l.Reference.TenantKey, l.Reference.EventID, l.token, l.Attempt, now.UnixMilli(), now.UnixMilli())
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e == nil && n != 1 {
		return ErrStaleLease
	}
	return e
}

// Cleanup deletes expired rows and strips message/actor references from jobs
// that exhausted their attempt budget in an interrupted final lease.
func (q *Inbox) Cleanup(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		return 0, ErrInvalid
	}
	ms := now.UnixMilli()
	_, err := q.db.ExecContext(ctx, `UPDATE feishu_inbox_v1 SET done=1,kind='',message='',chat='',actor='',occurred=0,
 ready=0,attempts=0,lease_until=0,token='',expires=?
 WHERE done=0 AND attempts>=? AND lease_until<=? AND expires>?`, now.Add(q.conf.DedupTTL).UnixMilli(), q.conf.MaxAttempts, ms, ms)
	if err != nil {
		return 0, err
	}
	r, err := q.db.ExecContext(ctx, `DELETE FROM feishu_inbox_v1 WHERE expires<=?`, ms)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
