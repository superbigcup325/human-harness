package inbox

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const cleared = `state='done',kind='',message='',chat='',chat_type='',actor='',occurred=0,payload=NULL,
 ready=0,attempts=0,lease_until=0,token='',expires=?`

func changed(result sql.Result, err, none error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return none
	}
	return err
}
func (q *Inbox) update(ctx context.Context, l Lease, now time.Time, stages, set string, args ...any) error {
	if now.IsZero() || l.token == "" {
		return ErrInvalid
	}
	args = append(args, l.Reference.TenantKey, l.Reference.EventID, l.token, l.Attempt, now.UnixMilli(), now.UnixMilli())
	res, e := q.db.ExecContext(ctx, `UPDATE feishu_events SET `+set+` WHERE tenant=? AND event=? AND token=? AND attempts=? AND lease_until>? AND expires>? AND state IN(`+stages+`)`, args...)
	return changed(res, e, ErrStaleLease)
}

// StartDelivery is a durable fence immediately before a possibly effectful handler.
// A process death after this point needs reconciliation, never blind redelivery.
func (q *Inbox) StartDelivery(ctx context.Context, l Lease, now time.Time) error {
	return q.update(ctx, l, now, "'queued'", "state='dispatching'")
}
func (q *Inbox) Ack(ctx context.Context, l Lease, now time.Time) error {
	return q.update(ctx, l, now, "'queued','dispatching'", cleared, now.Add(q.conf.DedupTTL).UnixMilli())
}

// Fail is only legal BEFORE StartDelivery; exhausting safe attempts retains
// the encrypted job for explicit replay within its original retention window.
func (q *Inbox) Fail(ctx context.Context, l Lease, now time.Time) error {
	if l.Attempt >= q.conf.MaxAttempts {
		return q.update(ctx, l, now, "'queued'", "state='failed',token='',lease_until=0")
	}
	delay := q.conf.BaseBackoff
	for i := 1; i < l.Attempt && delay < q.conf.MaxBackoff; i++ {
		delay = min(delay*2, q.conf.MaxBackoff)
	}
	return q.update(ctx, l, now, "'queued'", "ready=min(expires,?),token='',lease_until=0", now.Add(delay).UnixMilli())
}
func (q *Inbox) Uncertain(ctx context.Context, l Lease, now time.Time) error {
	return q.update(ctx, l, now, "'dispatching'", "state='uncertain',token='',lease_until=0")
}

// Cleanup forgets expired input, handles interrupted safe attempts, and
// distinguishes crashes inside effectful handlers from failures before dispatch.
func (q *Inbox) Cleanup(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		return 0, ErrInvalid
	}
	n := now.UnixMilli()
	tx, e := q.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "UPDATE feishu_events SET state='uncertain',token='',lease_until=0 WHERE state='dispatching' AND lease_until<=? AND expires>?", n, n); e != nil {
		return 0, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE feishu_events SET state='failed',token='',lease_until=0 WHERE state='queued' AND attempts>=? AND lease_until<=? AND expires>?", q.conf.MaxAttempts, n, n); e != nil {
		return 0, e
	}
	res, e := tx.ExecContext(ctx, "DELETE FROM feishu_events WHERE expires<=?", n)
	if e != nil {
		return 0, e
	}
	rows, e := res.RowsAffected()
	if e != nil {
		return 0, e
	}
	return rows, tx.Commit()
}
func (q *Inbox) recover(ctx context.Context, tenant, event, stage string, retry bool, now time.Time) error {
	if !opaque.MatchString(tenant) || !opaque.MatchString(event) || now.IsZero() {
		return ErrInvalid
	}
	if _, e := q.Cleanup(ctx, now); e != nil {
		return e
	}
	set := "state='queued',ready=?,attempts=0,token='',lease_until=0"
	ts := now.UnixMilli()
	if !retry {
		set = cleared
		ts = now.Add(q.conf.DedupTTL).UnixMilli()
	}
	res, e := q.db.ExecContext(ctx, "UPDATE feishu_events SET "+set+" WHERE tenant=? AND event=? AND state=? AND expires>?", ts, tenant, event, stage, now.UnixMilli())
	return changed(res, e, ErrNotReplayable)
}
func (q *Inbox) Replay(ctx context.Context, tenant, event string, now time.Time) error {
	return q.recover(ctx, tenant, event, "failed", true, now)
}

// ResolveUncertain requires an operator to verify that no side effect occurred
// before setting retry=true. false removes the payload without re-dispatching.
func (q *Inbox) ResolveUncertain(ctx context.Context, tenant, event string, retry bool, now time.Time) error {
	return q.recover(ctx, tenant, event, "uncertain", retry, now)
}

// Status exposes operational data only. No chat ID, actor or recoverable message.
type Status struct {
	EventID, State string
	Attempts       int
	ExpiresAt      time.Time
}

func scanStatus(scan func(...any) error) (Status, error) {
	var s Status
	var t int64
	e := scan(&s.EventID, &s.State, &s.Attempts, &t)
	if e != nil {
		return Status{}, e
	}
	s.ExpiresAt = time.UnixMilli(t).UTC()
	return s, nil
}
func (q *Inbox) Status(ctx context.Context, tenant, event string) (Status, error) {
	if !opaque.MatchString(tenant) || !opaque.MatchString(event) {
		return Status{}, ErrInvalid
	}
	if _, e := q.Cleanup(ctx, time.Now()); e != nil {
		return Status{}, e
	}
	s, e := scanStatus(q.db.QueryRowContext(ctx, "SELECT event,state,attempts,expires FROM feishu_events WHERE tenant=? AND event=?", tenant, event).Scan)
	if errors.Is(e, sql.ErrNoRows) {
		return Status{}, ErrEmpty
	}
	return s, e
}
func (q *Inbox) List(ctx context.Context, tenant string, limit int) ([]Status, error) {
	if !opaque.MatchString(tenant) || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	if _, e := q.Cleanup(ctx, time.Now()); e != nil {
		return nil, e
	}
	rows, e := q.db.QueryContext(ctx, "SELECT event,state,attempts,expires FROM feishu_events WHERE tenant=? AND state IN('failed','uncertain') ORDER BY rowid LIMIT ?", tenant, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Status{}
	for rows.Next() {
		s, e := scanStatus(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
