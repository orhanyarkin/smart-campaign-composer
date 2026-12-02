package campaign

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
)

// A scheduled send (B-1, D-29) is an approval with a send time: the approval freezes the
// audience and enqueues it as usual, each delivery due at that time, and the campaign
// stays approved until the worker takes its first message. Until then the marketer can
// cancel it. Nothing expires by itself: a send whose time passed while the worker was
// not running goes out when it is back, unless the marketer cancels it first.

// The codes of a cancel's *ConflictError, and of an approval of a cancelled campaign.
const (
	// codeSendStarted: the worker took the first message; the send goes on.
	codeSendStarted = "send_started"
	// codeNotScheduled: the campaign has no send waiting for its time (not approved, or
	// sent on approval).
	codeNotScheduled = "not_scheduled"
	// codeCampaignCancelled: the campaign's scheduled send was cancelled; it is final.
	codeCampaignCancelled = "campaign_cancelled"
)

const (
	// lockDeliveriesSQL locks every delivery of the campaign. The claim locks deliveries
	// first and the campaign after them (queue.claimSQL); the cancel takes them in the
	// same order, so the two never wait on each other in a circle. A delivery the claim
	// holds makes the cancel wait for the claim's end, and then see it.
	lockDeliveriesSQL   = "SELECT id FROM deliveries WHERE campaign_id = $1::uuid ORDER BY id FOR UPDATE"
	sendAtSQL           = "SELECT send_at FROM approvals WHERE campaign_id = $1::uuid"
	cancelDeliveriesSQL = "UPDATE deliveries SET status = 'cancelled', updated_at = $2 " +
		"WHERE campaign_id = $1::uuid AND status = 'queued'"
	// notCancelledSQL counts what the cancel left: any is a send that started after all.
	notCancelledSQL   = "SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'cancelled'"
	cancelCampaignSQL = "UPDATE campaigns SET status = 'cancelled', updated_at = $2 " +
		"WHERE id = $1::uuid AND status = 'approved' RETURNING " + columns
)

// Cancel cancels campaign id's scheduled send before the worker took its first message
// (B-1, D-29). In one transaction it locks the campaign's deliveries, then the
// campaign, and:
//   - an approved campaign with a send time gets every delivery and itself cancelled;
//   - a cancelled one is returned as it is, so a repeat is harmless;
//   - one whose send started (the claim moved it to sending) is a *ConflictError
//     send_started, and the send goes on;
//   - one sent on approval, or not approved, is a *ConflictError not_scheduled.
//
// Either every delivery is cancelled and none was ever sent, or nothing changes.
func (s *Approvals) Cancel(ctx context.Context, id string) (Campaign, error) {
	if !uuidText.MatchString(id) {
		return Campaign{}, ErrNotFound
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return Campaign{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, lockDeliveriesSQL, id); err != nil {
		return Campaign{}, fmt.Errorf("locking the deliveries: %w", err)
	}
	c, err := scan(tx.QueryRow(ctx, lockCampaignSQL, id))
	if err != nil {
		return Campaign{}, err
	}
	switch c.Status {
	case Cancelled:
		return c, nil
	case Sending, Completed:
		return Campaign{}, &ConflictError{Code: codeSendStarted, Campaign: c}
	case Approved:
	default:
		return Campaign{}, &ConflictError{Code: codeNotScheduled, Campaign: c}
	}
	var sendAt *time.Time
	if err := tx.QueryRow(ctx, sendAtSQL, id).Scan(&sendAt); err != nil {
		return Campaign{}, fmt.Errorf("reading the send time: %w", err)
	}
	if sendAt == nil {
		return Campaign{}, &ConflictError{Code: codeNotScheduled, Campaign: c}
	}
	// The update reads the deliveries as they are now, so it also cancels any that the
	// first lock could not see: those of an approval that committed while the cancel
	// waited for the campaign (the slice-reviewer's m2). They cannot be claimed yet, since
	// a send time is at least MinSendLead away.
	now := s.Clock.Now()
	if _, err := tx.Exec(ctx, cancelDeliveriesSQL, id, now); err != nil {
		return Campaign{}, fmt.Errorf("cancelling the deliveries: %w", err)
	}
	var left int
	if err := tx.QueryRow(ctx, notCancelledSQL, id).Scan(&left); err != nil {
		return Campaign{}, fmt.Errorf("counting the deliveries left: %w", err)
	}
	if left > 0 {
		// The claim moves the campaign to sending in the statement that takes its first
		// delivery, so an approved campaign has every delivery queued. One that does not
		// has started after all: it is not cancelled in part.
		return Campaign{}, &ConflictError{Code: codeSendStarted, Campaign: c}
	}
	cancelled, err := scan(tx.QueryRow(ctx, cancelCampaignSQL, id, now))
	if err != nil {
		return Campaign{}, fmt.Errorf("cancelling the campaign: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Campaign{}, fmt.Errorf("committing the cancel: %w", err)
	}
	return cancelled, nil
}

// cancel is POST .../cancel: it takes no body, and answers with the campaign.
func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	c, err := a.Approvals.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, a.withLimits(c))
}
