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
)

// SendStats is how far a campaign's send has come (FR-SND-09): the campaign's state,
// and per selected channel the counts of its deliveries. The campaign view asks for it
// while the campaign sends; the dashboard (slice 7) streams it.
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
	// SMSSent is how many SMS went out: the parts of the accepted SMS, each counted on
	// the text that was sent (FR-SND-05). Only the SMS channel has it.
	SMSSent *int `json:"sms_sent,omitempty"`
}

const (
	statsFrozenSQL = "SELECT c.status, c.updated_at, a.frozen_sms, a.frozen_email, a.approved_at, " +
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
	coalesce(sum(sms_parts) FILTER (WHERE status = 'accepted'), 0)
FROM deliveries WHERE campaign_id = $1::uuid GROUP BY channel`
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
		lastSent      *time.Time
	)
	err := db.QueryRow(ctx, statsFrozenSQL, id).Scan(&campaignState, &updatedAt, &frozenSMS, &frozenEmail, &approvedAt, &lastSent)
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
	if st.Status == Completed {
		// The sweeper completes the campaign and sets updated_at in the same write
		// (FR-SND-09); nothing changes an approved campaign's row after that.
		s := at(updatedAt)
		st.CompletedAt = &s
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
	rows, err := db.Query(ctx, statsCountsSQL, id)
	if err != nil {
		return SendStats{}, fmt.Errorf("counting the deliveries: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			ch   string
			c    ChannelStats
			sent int
		)
		if err := rows.Scan(&ch, &c.Queued, &c.Retrying, &c.Sending, &c.Accepted, &c.Failed, &c.FailedValidation, &c.SkippedNoConsent, &c.Unknown, &sent); err != nil {
			return SendStats{}, err
		}
		s, ok := byChannel[ch]
		if !ok {
			continue
		}
		c.Channel, c.Frozen = s.Channel, s.Frozen
		if ch == "sms" {
			c.SMSSent = &sent
		}
		*s = c
	}
	if err := rows.Err(); err != nil {
		return SendStats{}, err
	}
	for i := range st.Channels {
		if st.Channels[i].Channel == "sms" && st.Channels[i].SMSSent == nil {
			zero := 0
			st.Channels[i].SMSSent = &zero
		}
	}
	return st, nil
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
