package sender

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// beginSQL starts an attempt of a claimed delivery whose lease is still this claim's, in
// one write committed before anything else happens (A-19): it counts the attempt and
// marks its outcome unknown until an answer is recorded, so a worker that dies during
// the render or the call still has the attempt counted, and the next claim sees that its
// outcome is unknown. It returns what the attempt needs: the counts, whether the outcome
// was already unknown, the stored payload if there is one, whether the recipient still
// takes the channel (the audience's own channel filter, FR-SND-04, A-18), and what a
// first render needs.
const beginSQL = `UPDATE deliveries d SET attempts = d.attempts + 1, outcome_unknown = true, updated_at = $3
FROM (SELECT id, outcome_unknown AS was_unknown FROM deliveries
	WHERE id = $1 AND lease_token = $2::uuid AND status = 'sending') p,
	users u, approvals a, campaigns c
WHERE d.id = p.id AND d.lease_token = $2::uuid AND d.status = 'sending'
	AND u.id = d.user_id AND a.campaign_id = d.campaign_id AND c.id = d.campaign_id
RETURNING d.attempts, d.rate_limited, p.was_unknown, d.payload::text, ` +
	`CASE WHEN d.channel = 'sms' THEN (` + segment.SMSFilter + `) ELSE (` + segment.EmailFilter + `) END, ` +
	`u.first_name, coalesce(u.phone, ''), coalesce(u.email, ''), coalesce(d.unsubscribe_token, ''), a.content, c.short_code`

const (
	// endSQL ends a delivery before its call: skipped_no_consent, failed_validation, or
	// failed or unknown when its attempts ran out (FR-SND-06).
	endSQL = `UPDATE deliveries SET status = $3, last_error = $4, lease_token = NULL, lease_until = NULL,
	outcome_unknown = ($3 = 'unknown'), updated_at = $5
WHERE id = $1 AND lease_token = $2::uuid`
	// The payload is stored once, at the first attempt, and every retry sends it as it
	// is (FR-SND-03, A-17).
	storePayloadSQL = `UPDATE deliveries SET payload = $3::jsonb, sms_parts = $4, updated_at = $5
WHERE id = $1 AND lease_token = $2::uuid AND payload IS NULL
RETURNING payload::text`
)

// attempt is one started attempt: what it sends, or why it sends nothing.
type attempt struct {
	// tries counts the attempts that were not 429s, this one included; rateLimited the
	// 429s before it (FR-SND-06).
	tries       int
	rateLimited int
	// wasUnknown is set when an earlier attempt ended without an answer and no answer
	// since has settled it: the message may already have gone out.
	wasUnknown bool
	payload    []byte
	// done is set when the delivery ended here (no consent, over a limit, no attempt
	// left).
	done bool
}

// prepare starts an attempt right before its call (FR-SND-04, FR-SND-05, A-18, A-19):
// it counts the attempt, checks consent, enforces the attempt caps, and at the first
// attempt renders the message, checks its limits and stores the payload with its SMS
// parts.
func (s *Sender) prepare(ctx context.Context, job queue.Job) (attempt, error) {
	var (
		a        attempt
		attempts int
		stored   *string
		consent  bool
		r        Recipient
		copyJSON []byte
		code     string
		now      = s.Clock.Now()
	)
	err := s.DB.QueryRow(ctx, beginSQL, job.ID, job.Lease, now).Scan(&attempts, &a.rateLimited, &a.wasUnknown, &stored,
		&consent, &r.FirstName, &r.Phone, &r.Email, &r.UnsubscribeToken, &copyJSON, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return attempt{}, queue.ErrLeaseLost
	}
	if err != nil {
		return attempt{}, fmt.Errorf("starting an attempt of delivery %d: %w", job.ID, err)
	}
	a.tries = attempts - a.rateLimited
	// No call goes out without the stored payload, so an attempt that died before it was
	// stored sent nothing (the slice-reviewer's B).
	a.wasUnknown = a.wasUnknown && stored != nil
	end := func(status, reason string) (attempt, error) {
		a.done = true
		tag, err := s.DB.Exec(ctx, endSQL, job.ID, job.Lease, status, reason, now)
		if err != nil {
			return a, fmt.Errorf("ending delivery %d: %w", job.ID, err)
		}
		if tag.RowsAffected() == 1 {
			s.Metrics.ended(job.Channel, status)
		}
		return a, nil
	}
	if !consent {
		if a.wasUnknown {
			// An earlier attempt may have gone out: withdrawn consent settles nothing
			// about it, so it is not "skipped" (the slice-reviewer's A).
			return end(queue.StatusUnknown, "consent was withdrawn after an attempt whose outcome is unknown")
		}
		return end(queue.StatusSkippedNoConsent, "the recipient no longer takes this channel")
	}
	// A worker that dies again and again on this delivery runs its attempts out here,
	// without a call (A-19). One call past the cap is allowed only to confirm an unknown
	// outcome.
	if a.tries > s.Policy.MaxAttempts+1 || a.tries == s.Policy.MaxAttempts+1 && !a.wasUnknown {
		if a.wasUnknown {
			return end(queue.StatusUnknown, "no answer settled whether the message went out")
		}
		return end(queue.StatusFailed, "gave up: the delivery's attempts ran out")
	}
	if stored != nil {
		a.payload = []byte(*stored)
		return a, nil
	}

	var c content.Content
	if err := json.Unmarshal(copyJSON, &c); err != nil {
		return attempt{}, fmt.Errorf("reading the approved copy of delivery %d: %w", job.ID, err)
	}
	m, err := Build(job.Channel, c, code, r, s.Settings, s.Identity)
	if err != nil {
		return attempt{}, err
	}
	if m.Problem != "" {
		return end(queue.StatusFailedValidation, m.Problem)
	}
	var parts *int
	if job.Channel == "sms" {
		parts = &m.SMSParts
	}
	var payload string
	if err := s.DB.QueryRow(ctx, storePayloadSQL, job.ID, job.Lease, m.Payload, parts, now).Scan(&payload); err != nil {
		return attempt{}, fmt.Errorf("storing the payload of delivery %d: %w", job.ID, err)
	}
	a.payload = []byte(payload)
	return a, nil
}

// completeSQL completes every sending campaign with no delivery left to send
// (FR-SND-09). It runs on its own, after the deliveries' writes, so two deliveries that
// end at the same moment cannot both miss that they were the last.
const completeSQL = `UPDATE campaigns c SET status = 'completed', updated_at = $1
WHERE c.status = 'sending'
  AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.campaign_id = c.id AND d.status IN ('queued', 'sending'))
RETURNING c.id::text`

// complete completes the campaigns whose deliveries all ended.
func (s *Sender) complete(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, completeSQL, s.Clock.Now())
	if err != nil {
		return fmt.Errorf("completing campaigns: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		s.Logger.InfoContext(ctx, "campaign completed", "campaign_id", id)
	}
	return rows.Err()
}

// pauseSQL records a channel's pause for the dashboard (FR-SND-07, FR-OBS-01); a
// shorter pause never cuts a longer one.
const pauseSQL = `INSERT INTO channel_state (channel, paused_until, updated_at) VALUES ($1, $2, $3)
ON CONFLICT (channel) DO UPDATE SET paused_until = GREATEST(channel_state.paused_until, EXCLUDED.paused_until),
	updated_at = EXCLUDED.updated_at`

func (s *Sender) recordPause(ctx context.Context, channel string, until time.Time) {
	if _, err := s.DB.Exec(ctx, pauseSQL, channel, until, s.Clock.Now()); err != nil {
		s.Logger.WarnContext(ctx, "recording the channel's pause", "channel", channel, "error", err)
	}
}
