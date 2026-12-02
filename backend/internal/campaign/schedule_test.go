package campaign_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

// The scheduled send through the API (B-1, D-29). The harness's clock is 12:00 in
// Istanbul on 2026-11-29 (09:00 UTC); its zone is Istanbul unless a test says otherwise.

// scheduleBody is approveBody with a send time, as the screen sends it.
func scheduleBody(hash string, sms, email *int, sendAt string) string {
	var req map[string]any
	_ = json.Unmarshal([]byte(approveBody(hash, sms, email)), &req)
	req["send_at"] = sendAt
	b, _ := json.Marshal(req)
	return string(b)
}

type scheduledAnswer struct {
	Approval struct {
		ID         string  `json:"id"`
		ApprovedAt string  `json:"approved_at"`
		SendAt     *string `json:"send_at"`
	} `json:"approval"`
	Campaign campaign.Campaign `json:"campaign"`
}

// schedule approves c on both channels with the fixture's counts, to go out at sendAt.
func (h *harness) schedule(c campaign.Campaign, sendAt string) scheduledAnswer {
	h.t.Helper()
	rec := h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), sendAt))
	if rec.Code != http.StatusOK {
		h.t.Fatalf("approve at %s: %d %s", sendAt, rec.Code, rec.Body)
	}
	return decode[scheduledAnswer](h.t, rec)
}

func (h *harness) cancel(id string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(h.t.Context(), http.MethodPost, "/api/campaigns/"+id+"/cancel", "")
}

// nothingApproved fails unless campaign id is still waiting for its approval, with no
// approval and no delivery.
func (h *harness) nothingApproved(id string) {
	h.t.Helper()
	if n := h.count("SELECT count(*) FROM approvals WHERE campaign_id = $1::uuid", id); n != 0 {
		h.t.Fatalf("%d approvals", n)
	}
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid", id); n != 0 {
		h.t.Fatalf("%d deliveries", n)
	}
	if got := h.campaign(id); got.Status != campaign.ContentReady {
		h.t.Fatalf("status %s, want content_ready", got.Status)
	}
}

// Covers: B-1
// A time before now, however far back, is refused with the window it missed, and
// nothing is approved, frozen or enqueued.
func TestSchedule_RejectsASendTimeInThePast(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	for _, at := range []string{"2026-11-29T11:59", "2026-11-28T12:00", "2025-11-29T12:00"} {
		rec := h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), at))
		wantError(t, rec, http.StatusUnprocessableEntity, "send_at_too_soon")
		d := errorDetails(t, rec)
		if d["earliest"] != "2026-11-29T12:05:00+03:00" || d["latest"] != "2026-12-06T12:00:00+03:00" || d["zone"] != "Europe/Istanbul" {
			t.Errorf("%s: details %v", at, d)
		}
	}
	// A few seconds into the minute, the window's bounds are named as minutes the
	// marketer can type: the earliest rounded up, never the refused 12:05 itself, and the
	// latest down (the slice-reviewer's m1).
	h.clock.Advance(3 * time.Second)
	rec := h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), "2026-11-29T12:05"))
	wantError(t, rec, http.StatusUnprocessableEntity, "send_at_too_soon")
	if d := errorDetails(t, rec); d["earliest"] != "2026-11-29T12:06:00+03:00" || d["latest"] != "2026-12-06T12:00:00+03:00" {
		t.Errorf("at 12:00:03: details %v", d)
	}
	h.nothingApproved(c.ID)
}

// Covers: B-1
// Sooner than 5 minutes or later than 7 days is refused, and so is a time that is not
// the wall time to the minute: an offset, seconds, a space, an empty string, or a time
// the zone skips. Nothing is approved.
func TestSchedule_RejectsASendTimeOutsideTheWindow(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	for at, code := range map[string]string{
		"2026-11-29T12:04": "send_at_too_soon",
		"2026-12-06T12:01": "send_at_too_late",
		"2027-01-01T12:00": "send_at_too_late",
	} {
		wantError(t, h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), at)), http.StatusUnprocessableEntity, code)
	}
	for _, at := range []string{"2026-11-29T15:00+03:00", "2026-11-29T15:00:00", "2026-11-29 15:00", "", "2026-11-29T25:00", "yarın 09:00"} {
		wantError(t, h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), at)), http.StatusBadRequest, "invalid_body")
	}
	h.nothingApproved(c.ID)

	// In a zone with clock changes, a wall time the change skips does not exist.
	ny := newHarness(t, options{zone: mustZone("America/New_York")}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	ny.clock.Advance(104 * 24 * time.Hour) // 2027-03-13, a day before the clocks go forward
	nc := ny.contentReady()
	wantError(t, ny.approve(nc.ID, scheduleBody(nc.ContentHash, n(2), n(1), "2027-03-14T02:30")), http.StatusBadRequest, "invalid_body")
	ny.nothingApproved(nc.ID)
}

// Covers: B-1
// Both ends of the window are inside it. The approval records the time, the deliveries
// are due then, and the campaign stays approved until the worker takes a message.
func TestSchedule_AcceptsASendTimeInsideTheWindow(t *testing.T) {
	for _, tc := range []struct{ at, want string }{
		{"2026-11-29T12:05", "2026-11-29T12:05:00+03:00"},
		{"2026-12-06T12:00", "2026-12-06T12:00:00+03:00"},
	} {
		h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
		c := h.contentReady()
		got := h.schedule(c, tc.at)
		if got.Approval.SendAt == nil || *got.Approval.SendAt != tc.want || got.Campaign.Status != campaign.Approved {
			t.Fatalf("%s: send_at %v, status %s", tc.at, got.Approval.SendAt, got.Campaign.Status)
		}
		want, _ := time.Parse(time.RFC3339, tc.want)
		if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND next_attempt_at = $2 AND status = 'queued'", c.ID, want); n != 3 {
			t.Fatalf("%s: %d deliveries due at the send time, want 3", tc.at, n)
		}
		if n := h.count("SELECT count(*) FROM approvals WHERE campaign_id = $1::uuid AND send_at = $2", c.ID, want); n != 1 {
			t.Fatalf("%s: the record does not keep the send time", tc.at)
		}
		// A page reloaded after the approval gets the time too.
		var a struct {
			SendAt *string `json:"send_at"`
		}
		if err := json.Unmarshal(h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/approval", "").Body.Bytes(), &a); err != nil ||
			a.SendAt == nil || *a.SendAt != tc.want {
			t.Fatalf("%s: GET approval send_at %v (%v)", tc.at, a.SendAt, err)
		}
	}
	// Without a time the approval is the one it always was: sent on approval.
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	if a := decode[scheduledAnswer](t, rec); rec.Code != http.StatusOK || a.Approval.SendAt != nil {
		t.Fatalf("approve now: %d, send_at %v", rec.Code, a.Approval.SendAt)
	}
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND next_attempt_at = $2", c.ID, now); n != 3 {
		t.Fatalf("%d deliveries due at the approval, want 3", n)
	}
}

// insertApprovalAtSQL writes an approval of a content-ready campaign directly, past the
// API, to reach the database's own guard.
const insertApprovalAtSQL = `INSERT INTO approvals (campaign_id, content, content_hash, rule, rule_hash, channels,
	preview_sms, preview_email, frozen_sms, frozen_email, approved_at, send_at)
SELECT id, content, content_hash, audience_rule, repeat('0', 64), ARRAY['sms'], 2, NULL, 2, NULL, $2, $3
FROM campaigns WHERE id = $1::uuid`

// Covers: B-1
// The database refuses a send time outside the window, the guard behind the API's
// check, and counts the 7 days as 168 hours whatever the session's zone: across a clock
// change a calendar week is 167 hours, which would refuse a time the API took (the
// slice-reviewer's m3).
func TestSchedule_DatabaseRefusesASendTimeOutsideTheWindow(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	// A day before New York's clocks go forward, read in that zone.
	approvedAt := time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)
	insert := func(sendAt time.Time) error {
		tx, err := h.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), "SET LOCAL TIME ZONE 'America/New_York'"); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(t.Context(), insertApprovalAtSQL, c.ID, approvedAt, sendAt)
		return err
	}
	for _, tc := range []struct {
		after time.Duration
		ok    bool
	}{
		{4 * time.Minute, false},
		{5 * time.Minute, true},
		{168 * time.Hour, true},
		{168*time.Hour + time.Minute, false},
	} {
		err := insert(approvedAt.Add(tc.after))
		if tc.ok && err != nil {
			t.Errorf("%s after the approval: refused (%v), want taken", tc.after, err)
		}
		if !tc.ok && (err == nil || !strings.Contains(err.Error(), "approvals_send_at_window")) {
			t.Errorf("%s after the approval: %v, want the window's check to refuse it", tc.after, err)
		}
	}
}

// Covers: B-1
// The wall time is read in the display zone, whatever zone the request came from: the
// same text is another instant in another zone, and the answers carry that zone's
// offset.
func TestSchedule_TimeInterpretedInDisplayZone(t *testing.T) {
	for _, tc := range []struct {
		zone   string
		at     string
		utc    time.Time
		answer string
	}{
		{"Europe/Istanbul", "2026-11-30T09:00", time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC), "2026-11-30T09:00:00+03:00"},
		{"America/New_York", "2026-11-30T09:00", time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC), "2026-11-30T09:00:00-05:00"},
	} {
		h := newHarness(t, options{zone: mustZone(tc.zone)}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
		c := h.contentReady()
		got := h.schedule(c, tc.at)
		if got.Approval.SendAt == nil || *got.Approval.SendAt != tc.answer {
			t.Fatalf("%s: send_at %v, want %s", tc.zone, got.Approval.SendAt, tc.answer)
		}
		if n := h.count("SELECT count(*) FROM approvals WHERE campaign_id = $1::uuid AND send_at = $2", c.ID, tc.utc); n != 1 {
			t.Fatalf("%s: the stored send time is not %s", tc.zone, tc.utc)
		}
	}
}

// Covers: B-1
// A repeat of the same approval returns it, also once its time has passed, instead of
// a 422 for a time now in the past. The same copy with another time, or with none, is
// another approval: 409 (FR-APR-03).
func TestSchedule_RepeatedApprovalReturnsTheSameScheduleAfterItsTime(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	first := h.schedule(c, "2026-11-29T13:00")
	h.clock.Advance(3 * time.Hour)
	again := h.schedule(c, "2026-11-29T13:00")
	if again.Approval.ID != first.Approval.ID || *again.Approval.SendAt != *first.Approval.SendAt {
		t.Fatalf("the repeat returned %+v, want %+v", again.Approval, first.Approval)
	}
	wantError(t, h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), "2026-11-29T14:00")), http.StatusConflict, "campaign_approved")
	wantError(t, h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1))), http.StatusConflict, "campaign_approved")
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid", c.ID); n != 3 {
		t.Fatalf("%d deliveries, want the 3 frozen once", n)
	}
}

// Covers: B-1
// A cancel before the start cancels every delivery and the campaign; a repeat returns
// the same, and the record of what was approved stays.
func TestSchedule_CancelBeforeStartCancelsEveryDelivery(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.schedule(c, "2026-11-29T18:00")
	for range 2 {
		rec := h.cancel(c.ID)
		if got := decode[campaign.Campaign](t, rec); rec.Code != http.StatusOK || got.Status != campaign.Cancelled {
			t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
		}
	}
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'cancelled'", c.ID); n != 3 {
		t.Fatalf("%d of 3 deliveries cancelled", n)
	}
	if n := h.count("SELECT count(*) FROM approvals WHERE campaign_id = $1::uuid", c.ID); n != 1 {
		t.Fatal("the approval record went with the cancel")
	}
	wantError(t, h.cancel("0b9c6c1e-1111-4222-8333-444455556666"), http.StatusNotFound, "not_found")
}

// Covers: B-1
// Once the worker took a message the send goes on: the cancel is refused with the
// campaign as it is, and nothing is cancelled.
func TestSchedule_CancelAfterStartReturns409(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.schedule(c, "2026-11-29T13:00")
	h.clock.Advance(time.Hour)
	q := &queue.Postgres{DB: h.pool, Clock: h.clock, Lease: queue.DefaultLease}
	if jobs, err := q.Claim(t.Context(), "sms", 1); err != nil || len(jobs) != 1 {
		t.Fatalf("Claim: %d jobs, %v", len(jobs), err)
	}
	rec := h.cancel(c.ID)
	wantError(t, rec, http.StatusConflict, "send_started")
	if cur := errorDetails(t, rec)["campaign"].(map[string]any); cur["status"] != "sending" {
		t.Errorf("409 details %v", cur)
	}
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'cancelled'", c.ID); n != 0 {
		t.Fatalf("%d deliveries cancelled after the start", n)
	}
	// Completed is as started.
	h.exec("UPDATE deliveries SET status = 'failed', lease_token = NULL, lease_until = NULL WHERE campaign_id = $1::uuid", c.ID)
	h.exec("UPDATE campaigns SET status = 'completed' WHERE id = $1::uuid", c.ID)
	wantError(t, h.cancel(c.ID), http.StatusConflict, "send_started")
}

// Covers: B-1
// Only a send that waits for its time can be cancelled: not one sent on approval, and
// not a campaign that is not approved.
func TestSchedule_CancelRefusesACampaignSentOnApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	wantError(t, h.cancel(c.ID), http.StatusConflict, "not_scheduled")
	h.approved(c)
	rec := h.cancel(c.ID)
	wantError(t, rec, http.StatusConflict, "not_scheduled")
	if n := h.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'queued'", c.ID); n != 3 {
		t.Fatalf("%d of 3 deliveries still queued", n)
	}
}

// Covers: B-1
// A send whose time passed while no worker ran has not started: the state says it is
// late and that the worker is not signalling, and the marketer can still cancel it.
func TestSchedule_LateSendCanStillBeCancelled(t *testing.T) {
	b := newBoard(t)
	id, at := b.approveAt(3, b.clk.Now().Add(time.Hour), "sms")
	b.clk.Advance(3 * time.Hour)
	st := b.stats(id)
	if st.Status != campaign.Approved || st.SendAt == nil || *st.SendAt != at || !st.Worker.Stale {
		t.Fatalf("late send: status %s, send_at %v, worker %+v", st.Status, st.SendAt, st.Worker)
	}
	if late, _ := time.Parse(time.RFC3339, *st.SendAt); !late.Before(b.clk.Now()) {
		t.Fatalf("send_at %s is not before now %s", *st.SendAt, b.clk.Now())
	}
	rec := b.post("/api/campaigns/" + id + "/cancel")
	if rec.Code != http.StatusOK || b.stats(id).Status != campaign.Cancelled {
		t.Fatalf("cancel of a late send: %d %s", rec.Code, rec.Body)
	}
}

// Covers: B-1
// A cancelled campaign is final: the API refuses a new approval and every change, and
// the database refuses taking it out of cancelled.
func TestSchedule_CancelledCampaignRefusesChanges(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.schedule(c, "2026-11-29T18:00")
	if rec := h.cancel(c.ID); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	wantError(t, h.approve(c.ID, scheduleBody(c.ContentHash, n(2), n(1), "2026-11-29T18:00")), http.StatusConflict, "campaign_cancelled")
	wantError(t, h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1))), http.StatusConflict, "campaign_cancelled")
	wantError(t, h.do(t.Context(), http.MethodPut, "/api/campaigns/"+c.ID+"/brief", briefJSON("Yeni")), http.StatusConflict, "campaign_approved")
	wantError(t, h.audience(c.ID), http.StatusConflict, "campaign_approved")
	wantError(t, h.generate(t.Context(), c.ID), http.StatusConflict, "campaign_approved")
	wantError(t, h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %30 indirim! {{campaign_url}}"))),
		http.StatusConflict, "campaign_approved")
	for _, stmt := range []string{
		"UPDATE campaigns SET status = 'approved' WHERE id = $1::uuid",
		"UPDATE campaigns SET status = 'sending' WHERE id = $1::uuid",
		"UPDATE campaigns SET status = 'content_ready' WHERE id = $1::uuid",
		"UPDATE campaigns SET brief = 'Başka brief' WHERE id = $1::uuid",
	} {
		if _, err := h.pool.Exec(t.Context(), stmt, c.ID); err == nil || !strings.Contains(err.Error(), "cannot change") {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	// Nor can a send that started be called cancelled.
	h2 := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c2 := h2.contentReady()
	h2.approved(c2)
	h2.exec("UPDATE campaigns SET status = 'sending' WHERE id = $1::uuid", c2.ID)
	if _, err := h2.pool.Exec(t.Context(), "UPDATE campaigns SET status = 'cancelled' WHERE id = $1::uuid", c2.ID); err == nil {
		t.Error("a sending campaign became cancelled")
	}
}

// Covers: B-1
// The send's state carries the send time while it waits, with nothing counted ahead of
// it, and after a cancel the cancel's time, the cancelled count of each channel and the
// approval's counts unchanged.
func TestSchedule_StatsShowTheSendTimeAndTheCancel(t *testing.T) {
	b := newBoard(t)
	id, at := b.approveAt(3, b.clk.Now().Add(2*time.Hour), "sms", "email")
	// Another campaign's messages are due now, ahead in the queue of today, not of the
	// scheduled send's time.
	sendtest.Approve(t, b.pool, b.clk, sendtest.Copy, "sms")
	st := b.stats(id)
	if st.Status != campaign.Approved || st.SendAt == nil || *st.SendAt != at || st.CancelledAt != nil {
		t.Fatalf("scheduled: %+v", st)
	}
	if c := channelOf(t, st, "sms"); c.Queued != 3 || c.Ahead != 0 || c.Cancelled != 0 {
		t.Fatalf("sms while it waits: %+v", c)
	}
	b.clk.Advance(time.Minute)
	if rec := b.post("/api/campaigns/" + id + "/cancel"); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	st = b.stats(id)
	if st.Status != campaign.Cancelled || st.CancelledAt == nil || *st.CancelledAt != b.clk.Now().Format(time.RFC3339) ||
		st.CompletedAt != nil || *st.SendAt != at {
		t.Fatalf("cancelled: %+v", st)
	}
	for _, ch := range []string{"sms", "email"} {
		if c := channelOf(t, st, ch); c.Frozen != 3 || c.Cancelled != 3 || c.Queued != 0 || c.Accepted != 0 {
			t.Fatalf("%s after the cancel: %+v", ch, c)
		}
	}
}

// Covers: B-1
// The dashboard's stream ends once the send is cancelled, with the cancelled state its
// last event, and a stream opened on a cancelled send sends it once and ends.
func TestSchedule_StreamEndsWhenTheSendIsCancelled(t *testing.T) {
	b := newBoard(t)
	id, _ := b.approveAt(2, b.clk.Now().Add(time.Hour), "email")
	s := b.open(id)
	if st, ok := s.next(time.Second); !ok || st.Status != campaign.Approved || st.SendAt == nil {
		t.Fatalf("first event %+v", st)
	}
	if rec := b.post("/api/campaigns/" + id + "/cancel"); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	var last campaign.SendStats
	for {
		st, ok := s.next(time.Second)
		if !ok {
			break
		}
		last = st
	}
	if last.Status != campaign.Cancelled || channelOf(t, last, "email").Cancelled != 2 {
		t.Fatalf("the last event before the end = %+v; want the cancelled state", last)
	}
	s = b.open(id)
	if st, ok := s.next(time.Second); !ok || st.Status != campaign.Cancelled {
		t.Fatalf("on a cancelled send: %+v", st)
	}
	if _, ok := s.next(time.Second); ok {
		t.Fatal("the stream of a cancelled send goes on")
	}
}

// approveAt adds users 1..users and approves a campaign for channels to go out at
// sendAt (B-1); it returns its id and the send time as the stats give it.
func (b *board) approveAt(users int64, sendAt time.Time, channels ...string) (string, string) {
	b.t.Helper()
	sendtest.Users(b.t, b.pool, 1, users, "Ayşe")
	id, _ := sendtest.ApproveAt(b.t, b.pool, b.clk, sendtest.Copy, sendAt, channels...)
	return id, sendAt.UTC().Truncate(time.Minute).Format(time.RFC3339)
}

// post makes a POST without a body to the board's handler.
func (b *board) post(path string) *httptest.ResponseRecorder {
	b.t.Helper()
	rec := httptest.NewRecorder()
	b.handler.ServeHTTP(rec, httptest.NewRequestWithContext(b.t.Context(), http.MethodPost, path, nil))
	return rec
}
