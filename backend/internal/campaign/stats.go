package campaign

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
)

// SendStats is how far a campaign's send has come (FR-SND-09, FR-OBS-01): the
// campaign's state, per selected channel the counts of its deliveries and what the
// channel is doing, and the worker's heartbeat. GET .../stats gives it once; the
// dashboard follows it on GET .../events.
type SendStats struct {
	Status   Status         `json:"status"`
	Channels []ChannelStats `json:"channels"`
	// The times the screen says the send's state with (RFC 3339 in the display zone),
	// so a send that stalls shows it: when it was approved, when a message was last
	// accepted, and when the campaign completed. A time that has not come is null.
	Zone string `json:"zone"`
	// Now is the server's time of the answer, so the screen counts waits on the server's
	// clock, not the browser's.
	Now         string  `json:"now"`
	ApprovedAt  string  `json:"approved_at"`
	LastSentAt  *string `json:"last_sent_at"`
	CompletedAt *string `json:"completed_at"`
	// SendAt is when a scheduled send starts, null for a send on approval; CancelledAt
	// is when it was cancelled, null unless it was (B-1). A send whose SendAt has passed
	// while the campaign is still approved is late (D-29).
	SendAt      *string `json:"send_at"`
	CancelledAt *string `json:"cancelled_at"`
	// Worker is the send loop's heartbeat (A-23): a stale one means nothing is sent at
	// all, for any campaign (D-26).
	Worker store.Worker `json:"worker"`
}

// ChannelStats are one channel's deliveries, each state apart (SPEC §4.3).
type ChannelStats struct {
	Channel string `json:"channel"`
	// Frozen is the audience the approval froze for the channel.
	Frozen int `json:"frozen"`
	// Queued waits for its first attempt; Retrying waits for another one.
	Queued           int `json:"queued"`
	Retrying         int `json:"retrying"`
	Sending          int `json:"sending"`
	Accepted         int `json:"accepted"`
	Failed           int `json:"failed"`
	FailedValidation int `json:"failed_validation"`
	SkippedNoConsent int `json:"skipped_no_consent"`
	// Unknown ended without an answer that settled whether it went out (FR-SND-06).
	Unknown int `json:"unknown"`
	// Cancelled was never sent: its scheduled send was cancelled before it started (B-1).
	Cancelled int `json:"cancelled"`
	// SMSSent is how many SMS went out: the parts of the accepted SMS, each counted on
	// the text that was sent (FR-SND-05). Only the SMS channel has it.
	SMSSent *int `json:"sms_sent,omitempty"`
	// Throughput is the campaign's accepted messages a second over the last 10 s.
	Throughput float64 `json:"throughput"`
	// RateLimited counts the 429 answers the campaign's messages got (FR-SND-07). A
	// channel's calls in flight can get several for one pause, so it counts answers,
	// not pauses (D-26).
	RateLimited int `json:"rate_limited"`
	// PausedUntil is when the channel's 429 pause ends, while one lasts. The pause holds
	// the channel for every campaign.
	PausedUntil *string `json:"paused_until"`
	// Ahead counts other campaigns' messages that the queue takes before this
	// campaign's next one (FR-SND-01, D-26): while it is above zero the campaign waits
	// its turn, and is not stalled.
	Ahead int `json:"ahead"`
}

// ThroughputWindow is the span the throughput is counted over (FR-OBS-01).
const ThroughputWindow = 10 * time.Second

const (
	statsFrozenSQL = "SELECT c.status, c.updated_at, a.frozen_sms, a.frozen_email, a.approved_at, a.send_at, " +
		"(SELECT max(accepted_at) FROM deliveries d WHERE d.campaign_id = c.id) " +
		"FROM campaigns c JOIN approvals a ON a.campaign_id = c.id WHERE c.id = $1::uuid"
	statsCountsSQL = `SELECT channel,
	count(*) FILTER (WHERE status = 'queued' AND attempts = 0),
	count(*) FILTER (WHERE status = 'queued' AND attempts > 0),
	count(*) FILTER (WHERE status = 'sending'),
	count(*) FILTER (WHERE status = 'accepted'),
	count(*) FILTER (WHERE status = 'failed'),
	count(*) FILTER (WHERE status = 'failed_validation'),
	count(*) FILTER (WHERE status = 'skipped_no_consent'),
	count(*) FILTER (WHERE status = 'unknown'),
	count(*) FILTER (WHERE status = 'cancelled'),
	coalesce(sum(sms_parts) FILTER (WHERE status = 'accepted'), 0),
	count(*) FILTER (WHERE status = 'accepted' AND accepted_at > $2),
	coalesce(sum(rate_limited), 0)
FROM deliveries WHERE campaign_id = $1::uuid GROUP BY channel`
	// statsAheadSQL counts, per channel, the other campaigns' rows that the claim takes
	// before this campaign's next one: queued or leased, earlier in the claim's order
	// (next_attempt_at, id). Each count runs on its channel's queue index.
	statsAheadSQL = `WITH mine AS (
	SELECT DISTINCT ON (channel) channel, next_attempt_at, id FROM deliveries
	WHERE campaign_id = $1::uuid AND status = 'queued' ORDER BY channel, next_attempt_at, id
)
SELECT m.channel,
	(SELECT count(*) FROM deliveries d WHERE d.status = 'queued' AND d.channel = m.channel
		AND (d.next_attempt_at, d.id) < (m.next_attempt_at, m.id) AND d.campaign_id <> $1::uuid) +
	(SELECT count(*) FROM deliveries d WHERE d.status = 'sending' AND d.channel = m.channel
		AND (d.next_attempt_at, d.id) < (m.next_attempt_at, m.id) AND d.campaign_id <> $1::uuid)
FROM mine m`
	// statsPausesSQL reads the channels' pauses that still last (FR-SND-07).
	statsPausesSQL = "SELECT channel, paused_until FROM channel_state WHERE paused_until > $1"
)

// Stats reads campaign id's send, its times in zone, as of now. A campaign that is not approved
// has none (ErrNoApproval).
func Stats(ctx context.Context, db *pgxpool.Pool, id string, zone *time.Location, now time.Time) (SendStats, error) {
	if !uuidText.MatchString(id) {
		return SendStats{}, ErrNotFound
	}
	var (
		st            SendStats
		frozenSMS     *int
		frozenEmail   *int
		campaignState string
		updatedAt     time.Time
		approvedAt    time.Time
		sendAt        *time.Time
		lastSent      *time.Time
	)
	err := db.QueryRow(ctx, statsFrozenSQL, id).Scan(&campaignState, &updatedAt, &frozenSMS, &frozenEmail, &approvedAt, &sendAt,
		&lastSent)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := Get(ctx, db, id); err != nil {
			return SendStats{}, err
		}
		return SendStats{}, ErrNoApproval
	}
	if err != nil {
		return SendStats{}, fmt.Errorf("reading the frozen counts: %w", err)
	}
	at := func(t time.Time) string { return t.In(zone).Format(time.RFC3339) }
	st.Status = Status(campaignState)
	st.Zone, st.ApprovedAt, st.Now = zone.String(), at(approvedAt), at(now)
	if lastSent != nil {
		s := at(*lastSent)
		st.LastSentAt = &s
	}
	if sendAt != nil {
		s := at(*sendAt)
		st.SendAt = &s
	}
	// The sweeper completes the campaign, and the cancel cancels it, setting updated_at
	// in the same write (FR-SND-09, B-1); nothing changes the row after either.
	switch st.Status {
	case Completed:
		s := at(updatedAt)
		st.CompletedAt = &s
	case Cancelled:
		s := at(updatedAt)
		st.CancelledAt = &s
	}
	byChannel := map[string]*ChannelStats{}
	for _, ch := range []struct {
		name   string
		frozen *int
	}{{"sms", frozenSMS}, {"email", frozenEmail}} {
		if ch.frozen == nil {
			continue
		}
		st.Channels = append(st.Channels, ChannelStats{Channel: ch.name, Frozen: *ch.frozen})
	}
	for i := range st.Channels {
		byChannel[st.Channels[i].Channel] = &st.Channels[i]
	}
	if err := readCounts(ctx, db, id, now, byChannel); err != nil {
		return SendStats{}, err
	}
	for i := range st.Channels {
		if st.Channels[i].Channel == "sms" && st.Channels[i].SMSSent == nil {
			zero := 0
			st.Channels[i].SMSSent = &zero
		}
	}
	// A send that ended, or whose time has not come, waits for nothing in the queue: the
	// messages ahead of it now are not ahead of it at its time (B-1).
	if !st.Status.Final() && (sendAt == nil || !sendAt.After(now)) {
		if err := readQueue(ctx, db, id, now, at, byChannel); err != nil {
			return SendStats{}, err
		}
	}
	if st.Worker, err = store.Heartbeat(ctx, db, now, zone); err != nil {
		return SendStats{}, err
	}
	return st, nil
}

// readCounts fills each channel's counts of its deliveries, its SMS that went out, its
// throughput and its 429s.
func readCounts(ctx context.Context, db *pgxpool.Pool, id string, now time.Time, byChannel map[string]*ChannelStats) error {
	rows, err := db.Query(ctx, statsCountsSQL, id, now.Add(-ThroughputWindow))
	if err != nil {
		return fmt.Errorf("counting the deliveries: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			ch     string
			c      ChannelStats
			sent   int
			recent int
		)
		if err := rows.Scan(&ch, &c.Queued, &c.Retrying, &c.Sending, &c.Accepted, &c.Failed, &c.FailedValidation,
			&c.SkippedNoConsent, &c.Unknown, &c.Cancelled, &sent, &recent, &c.RateLimited); err != nil {
			return err
		}
		s, ok := byChannel[ch]
		if !ok {
			continue
		}
		c.Channel, c.Frozen = s.Channel, s.Frozen
		if ch == "sms" {
			c.SMSSent = &sent
		}
		c.Throughput = float64(recent) / ThroughputWindow.Seconds()
		*s = c
	}
	return rows.Err()
}

// readQueue fills what each channel of a send that has not completed waits for: other
// campaigns' messages ahead of it, and a 429 pause (D-26).
func readQueue(ctx context.Context, db *pgxpool.Pool, id string, now time.Time, at func(time.Time) string, byChannel map[string]*ChannelStats) error {
	rows, err := db.Query(ctx, statsAheadSQL, id)
	if err != nil {
		return fmt.Errorf("counting the messages ahead: %w", err)
	}
	for rows.Next() {
		var (
			ch    string
			ahead int
		)
		if err := rows.Scan(&ch, &ahead); err != nil {
			rows.Close()
			return err
		}
		if s, ok := byChannel[ch]; ok {
			s.Ahead = ahead
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = db.Query(ctx, statsPausesSQL, now)
	if err != nil {
		return fmt.Errorf("reading the channels' pauses: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			ch    string
			until time.Time
		)
		if err := rows.Scan(&ch, &until); err != nil {
			return err
		}
		if s, ok := byChannel[ch]; ok {
			u := at(until)
			s.PausedUntil = &u
		}
	}
	return rows.Err()
}

// stats is GET /api/campaigns/{id}/stats.
func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	st, err := Stats(r.Context(), a.DB, r.PathValue("id"), a.Approvals.Zone, a.Clock.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, st)
}
