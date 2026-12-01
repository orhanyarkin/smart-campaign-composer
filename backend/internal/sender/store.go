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

// prepareSQL reads, for a claimed delivery whose lease is still this claim's, what the
// attempt needs: the stored payload if there is one, whether the recipient still takes
// the channel (the audience's own channel filter, FR-SND-04, A-18), and what a first
// render needs. It locks the delivery row for the rest of the transaction.
const prepareSQL = `SELECT d.payload::text, ` +
	`CASE WHEN d.channel = 'sms' THEN (` + segment.SMSFilter + `) ELSE (` + segment.EmailFilter + `) END, ` +
	`u.first_name, coalesce(u.phone, ''), coalesce(u.email, ''), coalesce(d.unsubscribe_token, ''), a.content, c.short_code
FROM deliveries d
JOIN users u ON u.id = d.user_id
JOIN approvals a ON a.campaign_id = d.campaign_id
JOIN campaigns c ON c.id = d.campaign_id
WHERE d.id = $1 AND d.lease_token = $2::uuid AND d.status = 'sending'
FOR UPDATE OF d`

const (
	// endSQL ends a delivery before its call: skipped_no_consent or failed_validation.
	endSQL = `UPDATE deliveries SET status = $3, last_error = $4, lease_token = NULL, lease_until = NULL, updated_at = $5
WHERE id = $1 AND lease_token = $2::uuid`
	// The payload is stored once, at the first attempt, and every retry sends it as it
	// is (FR-SND-03, A-17).
	storePayloadSQL = `UPDATE deliveries SET payload = $3::jsonb, sms_parts = $4, updated_at = $5
WHERE id = $1 AND lease_token = $2::uuid AND payload IS NULL
RETURNING payload::text`
)

// prepared is what an attempt sends, or why it sends nothing.
type prepared struct {
	payload []byte
	// done is set when the delivery ended here (no consent, over a limit).
	done bool
}

// prepare runs the steps before a provider call in one short transaction, right before
// the call (FR-SND-04, FR-SND-05, A-18): the consent check, and at the first attempt the
// render, its limits, and the stored payload with its SMS parts.
func (s *Sender) prepare(ctx context.Context, job queue.Job) (prepared, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return prepared{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var (
		stored   *string
		consent  bool
		r        Recipient
		copyJSON []byte
		code     string
		now      = s.Clock.Now()
		ended    = func(status, reason string) (prepared, error) {
			if _, err := tx.Exec(ctx, endSQL, job.ID, job.Lease, status, reason, now); err != nil {
				return prepared{}, err
			}
			return prepared{done: true}, tx.Commit(ctx)
		}
	)
	err = tx.QueryRow(ctx, prepareSQL, job.ID, job.Lease).Scan(&stored, &consent, &r.FirstName, &r.Phone, &r.Email, &r.UnsubscribeToken, &copyJSON, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return prepared{}, queue.ErrLeaseLost
	}
	if err != nil {
		return prepared{}, fmt.Errorf("reading delivery %d: %w", job.ID, err)
	}
	if !consent {
		return ended(queue.StatusSkippedNoConsent, "the recipient no longer takes this channel")
	}
	if stored != nil {
		return prepared{payload: []byte(*stored)}, tx.Commit(ctx)
	}

	var c content.Content
	if err := json.Unmarshal(copyJSON, &c); err != nil {
		return prepared{}, fmt.Errorf("reading the approved copy of delivery %d: %w", job.ID, err)
	}
	m, err := Build(job.Channel, c, code, r, s.Settings, s.Identity)
	if err != nil {
		return prepared{}, err
	}
	if m.Problem != "" {
		return ended(queue.StatusFailedValidation, m.Problem)
	}
	var parts *int
	if job.Channel == "sms" {
		parts = &m.SMSParts
	}
	var payload string
	if err := tx.QueryRow(ctx, storePayloadSQL, job.ID, job.Lease, m.Payload, parts, now).Scan(&payload); err != nil {
		return prepared{}, fmt.Errorf("storing the payload of delivery %d: %w", job.ID, err)
	}
	return prepared{payload: []byte(payload)}, tx.Commit(ctx)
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
