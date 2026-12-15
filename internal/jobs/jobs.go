// Package jobs is a durable, leased, at-least-once job queue stored in PostgreSQL.
//
// Why not Redis/Asynq: jobs are enqueued in the same database transaction that records the
// business state (staged items, search tasks, cursors), so there is no DB/queue dual-write to
// compensate for. Claiming uses FOR UPDATE SKIP LOCKED; leases expire and are reaped, so a
// crashed worker never leaves a job "running" forever.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	LaneBackground  = "background"
	LaneDHT         = "native_dht"
	LaneInteractive = "interactive"
	LaneCheck       = "check"
	LaneMaintenance = "maintenance"
)

type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Job struct {
	ID          int64
	Kind        string
	Lane        string
	Priority    int
	Payload     json.RawMessage
	DedupeKey   *string
	Attempts    int
	MaxAttempts int
	CreatedAt   time.Time
}

type Spec struct {
	Kind        string
	Lane        string
	Priority    int
	Payload     any
	DedupeKey   string
	RunAfter    time.Time
	MaxAttempts int
}

// Enqueue inserts a job. With a DedupeKey, an identical queued/running job suppresses the
// insert and its id is returned with created=false.
func Enqueue(ctx context.Context, q Querier, s Spec) (id int64, created bool, err error) {
	if s.Lane == "" {
		s.Lane = LaneBackground
	}
	if s.MaxAttempts <= 0 {
		s.MaxAttempts = 5
	}
	payload, err := json.Marshal(s.Payload)
	if err != nil {
		return 0, false, err
	}
	if s.Payload == nil {
		payload = []byte("{}")
	}
	// Use the database clock unless an explicit time was given (app and DB clocks may differ).
	var runAfter *time.Time
	if !s.RunAfter.IsZero() {
		runAfter = &s.RunAfter
	}
	var dk *string
	if s.DedupeKey != "" {
		dk = &s.DedupeKey
	}
	err = q.QueryRow(ctx, `INSERT INTO jobs (kind, lane, priority, payload, dedupe_key, run_after, max_attempts)
		VALUES ($1,$2,$3,$4,$5,COALESCE($6::timestamptz, now()),$7)
		ON CONFLICT (dedupe_key) WHERE state IN ('queued','running') AND dedupe_key IS NOT NULL DO NOTHING
		RETURNING id`, s.Kind, s.Lane, s.Priority, payload, dk, runAfter, s.MaxAttempts).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = q.QueryRow(ctx, `SELECT id FROM jobs WHERE dedupe_key=$1 AND state IN ('queued','running') LIMIT 1`, s.DedupeKey).Scan(&id)
		return id, false, err
	}
	return id, err == nil, err
}

type Queue struct {
	Pool  *pgxpool.Pool
	Owner string
	Lease time.Duration
}

// Claim leases the next ready job of a lane.
func (q *Queue) Claim(ctx context.Context, lane string) (*Job, error) {
	var j Job
	err := q.Pool.QueryRow(ctx, `UPDATE jobs SET state='running', lease_owner=$2, lease_until=now() + $3 * interval '1 second',
			attempts=attempts+1, started_at=now(), updated_at=now()
		WHERE id = (SELECT id FROM jobs WHERE state='queued' AND lane=$1 AND run_after <= now()
			ORDER BY priority DESC, run_after, id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, kind, lane, priority, payload, dedupe_key, attempts, max_attempts, created_at`,
		lane, q.Owner, int(q.Lease.Seconds())).Scan(&j.ID, &j.Kind, &j.Lane, &j.Priority, &j.Payload, &j.DedupeKey, &j.Attempts, &j.MaxAttempts, &j.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// Heartbeat extends the lease; it fails if the lease was lost (reaped and re-claimed).
func (q *Queue) Heartbeat(ctx context.Context, id int64) error {
	tag, err := q.Pool.Exec(ctx, `UPDATE jobs SET lease_until=now() + $3 * interval '1 second', updated_at=now()
		WHERE id=$1 AND state='running' AND lease_owner=$2`, id, q.Owner, int(q.Lease.Seconds()))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("lease lost")
	}
	return nil
}

// Complete marks a job finished with state succeeded or partial.
func (q *Queue) Complete(ctx context.Context, id int64, state string, result any) error {
	if state != "partial" {
		state = "succeeded"
	}
	b, _ := json.Marshal(result)
	_, err := q.Pool.Exec(ctx, `UPDATE jobs SET state=$3, result=$4, finished_at=now(), lease_until=NULL, updated_at=now(), last_error=''
		WHERE id=$1 AND lease_owner=$2 AND state='running'`, id, q.Owner, state, b)
	return err
}

// Backoff returns the retry delay for an attempt (capped exponential).
func Backoff(attempt int) time.Duration {
	d := time.Duration(math.Pow(2, float64(attempt))) * 15 * time.Second
	if d > 2*time.Hour {
		d = 2 * time.Hour
	}
	return d
}

// Fail records an error. Retryable errors are re-queued with backoff until max attempts,
// then the job becomes "dead" (visible and manually retryable). Non-retryable -> "failed".
func (q *Queue) Fail(ctx context.Context, j *Job, cause error, retryable bool, retryAfter time.Duration) error {
	msg := cause.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	if retryable && j.Attempts < j.MaxAttempts {
		d := Backoff(j.Attempts)
		if retryAfter > d {
			d = retryAfter
		}
		_, err := q.Pool.Exec(ctx, `UPDATE jobs SET state='queued', last_error=$3, run_after=now() + $4 * interval '1 second',
			lease_owner='', lease_until=NULL, updated_at=now() WHERE id=$1 AND lease_owner=$2`, j.ID, q.Owner, msg, int(d.Seconds()))
		return err
	}
	state := "failed"
	if retryable {
		state = "dead"
	}
	_, err := q.Pool.Exec(ctx, `UPDATE jobs SET state=$3, last_error=$4, finished_at=now(), lease_owner='', lease_until=NULL, updated_at=now()
		WHERE id=$1 AND lease_owner=$2`, j.ID, q.Owner, state, msg)
	return err
}

// Reap returns jobs whose lease expired (crashed/stalled worker) to the queue.
func Reap(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx, `UPDATE jobs SET
			state = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'queued' END,
			last_error = 'lease expired (worker crashed or stalled); ' || last_error,
			run_after = now() + interval '5 seconds', lease_owner='', lease_until=NULL, updated_at=now(),
			finished_at = CASE WHEN attempts >= max_attempts THEN now() ELSE NULL END
		WHERE state='running' AND lease_until < now()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Retry re-queues a failed/dead/partial job (admin action).
func Retry(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	tag, err := pool.Exec(ctx, `UPDATE jobs SET state='queued', attempts=0, run_after=now(), updated_at=now(), finished_at=NULL
		WHERE id=$1 AND state IN ('failed','dead','partial','cancelled')`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("job %d not retryable (only failed/dead/partial/cancelled)", id)
	}
	return nil
}

// Cancel cancels a queued job.
func Cancel(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	_, err := pool.Exec(ctx, `UPDATE jobs SET state='cancelled', finished_at=now(), updated_at=now() WHERE id=$1 AND state='queued'`, id)
	return err
}
