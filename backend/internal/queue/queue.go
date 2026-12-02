// Package queue is the send queue: the deliveries table, claimed with FOR UPDATE SKIP
// LOCKED under a lease (D-01, FR-SND-01). The worker claims a batch of one channel at a
// time and sends each message on its own (D-24). Every write after the claim names the
// claim's lease token, so a worker whose lease ran out cannot record a result over the
// next holder's.
package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
)

// The terminal states a delivery can end in besides accepted (SPEC §4.3).
const (
	StatusFailed           = "failed"
	StatusFailedValidation = "failed_validation"
	StatusSkippedNoConsent = "skipped_no_consent"
	// StatusUnknown ends a delivery whose outcome stayed unknown after the confirming
	// call: it may have gone out, so it is not "failed" (FR-SND-06).
	StatusUnknown = "unknown"
)

// ErrLeaseLost is a write for a claim whose lease ran out and was taken by another
// claim, or a delivery that is no longer leased at all.
var ErrLeaseLost = errors.New("the delivery's lease was lost")

// Job is one claimed delivery.
type Job struct {
	ID         int64
	CampaignID string
	UserID     int64
	Channel    string
	// Key is the idempotency key, the same on every attempt (D-05).
	Key string
	// Lease is the claim's token; every later write names it. The claim counts no
	// attempt: the sender counts one when its call is about to start (A-19).
	Lease string
}

// Queue is what the sender needs of the queue (D-01): it can move to a broker without
// the sender changing.
type Queue interface {
	// Claim leases at most max due deliveries of channel, and moves their campaigns
	// from approved to sending (FR-SND-09).
	Claim(ctx context.Context, channel string, max int) ([]Job, error)
	// Release hands claimed jobs back unsent; no attempt was counted for them (A-19).
	Release(ctx context.Context, jobs []Job) error
	// Accept records the provider's acceptance.
	Accept(ctx context.Context, job Job, providerID string) error
	// Fail ends the delivery in a terminal state other than accepted: failed,
	// failed_validation, skipped_no_consent or unknown.
	Fail(ctx context.Context, job Job, status, reason string) error
	// Retry puts the delivery back for another attempt at at. rateLimited counts the
	// attempt as a 429; unknown says the attempt ended without an answer (FR-SND-06).
	Retry(ctx context.Context, job Job, at time.Time, reason string, rateLimited, unknown bool) error
}

// DefaultLease is how long a claim holds its rows (A-19).
const DefaultLease = 30 * time.Second

// Postgres is the Queue on the deliveries table.
type Postgres struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	// Lease is how long a claim holds its rows (A-19).
	Lease time.Duration
}

var _ Queue = (*Postgres)(nil)

// claimSQL takes the due rows of one channel, oldest first: queued ones whose time has
// come and leased ones whose lease ran out (FR-SND-01). It joins the approval, so only
// approved deliveries are ever claimed (FR-APR-04), and only once the approval's send
// time has come as well as the delivery's own (B-1, D-29): a delivery written with a
// wrong time still waits. It moves their campaigns to sending in the same statement.
const claimSQL = `WITH picked AS (
	SELECT d.id FROM deliveries d
	JOIN approvals a ON a.campaign_id = d.campaign_id
	WHERE d.channel = $1
	  AND ((d.status = 'queued' AND d.next_attempt_at <= $2 AND (a.send_at IS NULL OR a.send_at <= $2))
		OR (d.status = 'sending' AND d.lease_until <= $2))
	ORDER BY d.next_attempt_at, d.id
	LIMIT $3
	FOR UPDATE OF d SKIP LOCKED
), claimed AS (
	UPDATE deliveries d SET status = 'sending', lease_token = gen_random_uuid(), lease_until = $4,
		updated_at = $2
	FROM picked WHERE d.id = picked.id
	RETURNING d.id, d.campaign_id, d.user_id, d.channel, d.idempotency_key, d.lease_token, d.next_attempt_at
), started AS (
	UPDATE campaigns c SET status = 'sending', updated_at = $2
	WHERE c.status = 'approved' AND c.id IN (SELECT campaign_id FROM claimed)
)
SELECT id, campaign_id::text, user_id, channel, idempotency_key, lease_token::text
FROM claimed ORDER BY next_attempt_at, id`

// Claim implements Queue.
func (q *Postgres) Claim(ctx context.Context, channel string, max int) ([]Job, error) {
	if max <= 0 {
		return nil, nil
	}
	now := q.Clock.Now()
	rows, err := q.DB.Query(ctx, claimSQL, channel, now, max, now.Add(q.Lease))
	if err != nil {
		return nil, fmt.Errorf("claiming %s deliveries: %w", channel, err)
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.CampaignID, &j.UserID, &j.Channel, &j.Key, &j.Lease); err != nil {
			return nil, fmt.Errorf("reading a claimed delivery: %w", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("claiming %s deliveries: %w", channel, err)
	}
	return jobs, nil
}

// releaseSQL puts claimed rows back as they were before the claim: queued, unleased.
// They were never sent, so no attempt was counted (A-19).
const releaseSQL = `UPDATE deliveries d SET status = 'queued', lease_token = NULL, lease_until = NULL,
	updated_at = $3
FROM unnest($1::bigint[], $2::text[]) AS r (id, token)
WHERE d.id = r.id AND d.lease_token = r.token::uuid`

// Release implements Queue. A job whose lease was already lost is left alone.
func (q *Postgres) Release(ctx context.Context, jobs []Job) error {
	if len(jobs) == 0 {
		return nil
	}
	ids, tokens := make([]int64, len(jobs)), make([]string, len(jobs))
	for i, j := range jobs {
		ids[i], tokens[i] = j.ID, j.Lease
	}
	if _, err := q.DB.Exec(ctx, releaseSQL, ids, tokens, q.Clock.Now()); err != nil {
		return fmt.Errorf("releasing %d deliveries: %w", len(jobs), err)
	}
	return nil
}

const acceptSQL = `UPDATE deliveries SET status = 'accepted', accepted_at = $3, provider_message_id = $4,
	lease_token = NULL, lease_until = NULL, last_error = NULL, outcome_unknown = false, updated_at = $3
WHERE id = $1 AND lease_token = $2::uuid`

// Accept implements Queue.
func (q *Postgres) Accept(ctx context.Context, job Job, providerID string) error {
	tag, err := q.DB.Exec(ctx, acceptSQL, job.ID, job.Lease, q.Clock.Now(), providerID)
	return leased("accepting", job.ID, tag, err)
}

const failSQL = `UPDATE deliveries SET status = $3, last_error = $4, lease_token = NULL, lease_until = NULL,
	outcome_unknown = ($3 = 'unknown'), updated_at = $5
WHERE id = $1 AND lease_token = $2::uuid`

// Fail implements Queue.
func (q *Postgres) Fail(ctx context.Context, job Job, status, reason string) error {
	switch status {
	case StatusFailed, StatusFailedValidation, StatusSkippedNoConsent, StatusUnknown:
	default:
		return fmt.Errorf("failing delivery %d: %q is not a failure state", job.ID, status)
	}
	tag, err := q.DB.Exec(ctx, failSQL, job.ID, job.Lease, status, reason, q.Clock.Now())
	return leased("failing", job.ID, tag, err)
}

const retrySQL = `UPDATE deliveries SET status = 'queued', next_attempt_at = $3, last_error = $4,
	rate_limited = rate_limited + $5, outcome_unknown = $7, lease_token = NULL, lease_until = NULL, updated_at = $6
WHERE id = $1 AND lease_token = $2::uuid`

// Retry implements Queue.
func (q *Postgres) Retry(ctx context.Context, job Job, at time.Time, reason string, rateLimited, unknown bool) error {
	n := 0
	if rateLimited {
		n = 1
	}
	tag, err := q.DB.Exec(ctx, retrySQL, job.ID, job.Lease, at, reason, n, q.Clock.Now(), unknown)
	return leased("retrying", job.ID, tag, err)
}

// leased reads the outcome of one guarded update of one delivery: no row means the
// lease was lost.
func leased(what string, id int64, tag pgconn.CommandTag, err error) error {
	if err != nil {
		return fmt.Errorf("%s delivery %d: %w", what, id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%s delivery %d: %w", what, id, ErrLeaseLost)
	}
	return nil
}
