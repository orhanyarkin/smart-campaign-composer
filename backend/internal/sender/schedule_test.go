package sender_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

// The scheduled send through the worker (B-1, D-29). The rig runs on a clock that moves
// with real time and that the test jumps forward, so the send loop waits as it does in
// production and the test needs no sleep to reach the send time.

// scheduled adds users 1..users and approves a campaign for channels, to go out an hour
// after the rig's clock. It returns the campaign's id and its send time as approved.
func (r *rig) scheduled(users int64, channels ...string) (string, time.Time) {
	r.t.Helper()
	sendtest.Users(r.t, r.pool, 1, users, "Ayşe")
	id, _ := sendtest.ApproveAt(r.t, r.pool, r.clk, sendtest.Copy, r.clk.Now().Add(time.Hour), channels...)
	var at time.Time
	if err := r.pool.QueryRow(context.Background(), "SELECT send_at FROM approvals WHERE campaign_id = $1::uuid", id).Scan(&at); err != nil {
		r.t.Fatal(err)
	}
	return id, at
}

// countingQueue counts the claims of the queue under it, the empty ones too.
type countingQueue struct {
	queue.Queue
	claims atomic.Int64
}

func (q *countingQueue) Claim(ctx context.Context, channel string, n int) ([]queue.Job, error) {
	q.claims.Add(1)
	return q.Queue.Claim(ctx, channel, n)
}

// counted returns a sender of the rig whose claims are counted.
func (r *rig) counted() (*sender.Sender, *countingQueue) {
	s := r.sender()
	q := &countingQueue{Queue: s.Queue}
	s.Queue = q
	return s, q
}

// claimsMore waits until q has claimed n more times, so the loop has looked at the queue
// that often since the call.
func (r *rig) claimsMore(q *countingQueue, n int64) {
	r.t.Helper()
	from := q.claims.Load()
	r.waitFor("the worker to look at the queue", 10*time.Second, func() bool { return q.claims.Load() >= from+n })
}

// shiftTo moves the rig's shifted clock to d after at.
func shiftTo(clk *clock.Shifted, at time.Time, d time.Duration) {
	if by := at.Add(d).Sub(clk.Now()); by > 0 {
		clk.Shift(by)
	}
}

// untouched fails the test unless campaign id is still approved, with every delivery
// queued, never attempted, and no request at the provider at all.
func (r *rig) untouched(id string) {
	r.t.Helper()
	if n := r.mock.AllRequests(); n != 0 {
		r.t.Fatalf("the provider got %d requests before the send time", n)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND (status <> 'queued' OR attempts > 0 OR payload IS NOT NULL)", id); n != 0 {
		r.t.Fatalf("%d deliveries were touched before the send time", n)
	}
	if n := r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'approved'", id); n != 1 {
		r.t.Fatal("the campaign left approved before the send time")
	}
}

// sentOnTime fails the test unless every delivery of campaign id was accepted and no
// message was let go before at.
func (r *rig) sentOnTime(id string, at time.Time, channels ...string) {
	r.t.Helper()
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'accepted'", id); n != 0 {
		r.t.Fatalf("%d deliveries were not accepted", n)
	}
	for _, ch := range channels {
		log := r.dispatchLog(ch)
		if len(log) == 0 {
			r.t.Fatalf("no %s message went out", ch)
		}
		for _, d := range log {
			if d.Before(at) {
				r.t.Fatalf("a %s message went out at %s, before the send time %s", ch, d, at)
			}
		}
	}
}

// Covers: B-1
// The worker looks at the queue again and again while the time has not come, up to
// a minute before it, and takes nothing: no request reaches the provider, and no
// delivery or campaign changes. The claim checks the approval's time as well as each
// delivery's own, so even deliveries made due by mistake wait (D-29).
func TestSchedule_NoMessageGoesOutBeforeTheSendTime(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(5, "sms", "email")
	s, q := r.counted()
	r.start(s)
	r.claimsMore(q, 40)
	r.untouched(id)
	shiftTo(clk, at, -time.Minute)
	r.claimsMore(q, 40)
	r.untouched(id)
	r.exec("UPDATE deliveries SET next_attempt_at = $2 WHERE campaign_id = $1::uuid", id, clk.Now().Add(-time.Hour))
	r.claimsMore(q, 40)
	r.untouched(id)
}

// Covers: B-1
// Once the time has come the send runs as any other: every message is accepted, none
// before the time, and the campaign completes.
func TestSchedule_SendStartsAtTheSendTimeAndCompletes(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(5, "sms", "email")
	s, q := r.counted()
	r.start(s)
	shiftTo(clk, at, -30*time.Second)
	r.claimsMore(q, 20)
	r.untouched(id)
	shiftTo(clk, at, 0)
	r.waitCompleted(id, 10*time.Second)
	r.sentOnTime(id, at, "sms", "email")
	if n := r.mock.Deliveries(); n != 10 {
		t.Fatalf("the provider accepted %d messages, want 10", n)
	}
}

// Covers: B-1
// A send cancelled before its time sends nothing, also long after the time, while the
// worker runs all along: every delivery stays cancelled and the campaign never starts.
func TestSchedule_CancelledSendDeliversNothing(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(5, "sms", "email")
	s, q := r.counted()
	r.start(s)
	r.claimsMore(q, 10)
	approvals := &campaign.Approvals{DB: r.pool, Clock: clk, Settings: sendtest.Settings, Zone: time.UTC}
	if _, err := approvals.Cancel(t.Context(), id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	shiftTo(clk, at, time.Hour)
	r.claimsMore(q, 40)
	if n := r.mock.AllRequests(); n != 0 {
		t.Fatalf("the provider got %d requests for a cancelled send", n)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'cancelled'", id); n != 0 {
		t.Fatalf("%d deliveries are not cancelled", n)
	}
	if n := r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'cancelled'", id); n != 1 {
		t.Fatal("the campaign is not cancelled")
	}
}

// Covers: B-1
// The time lives in the database, not in the worker: a worker stopped while the send
// waits, and another started in its place, sends on time and not before.
func TestSchedule_WorkerRestartedWhileWaitingSendsOnTime(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(5, "sms", "email")
	first, q1 := r.counted()
	stop := r.start(first)
	r.claimsMore(q1, 20)
	stop()
	r.untouched(id)

	second, q2 := r.counted()
	r.start(second)
	shiftTo(clk, at, -30*time.Second)
	r.claimsMore(q2, 20)
	r.untouched(id)
	shiftTo(clk, at, 0)
	r.waitCompleted(id, 10*time.Second)
	r.sentOnTime(id, at, "sms", "email")
}

// Covers: B-1
// The audience froze at approval, but consent is read again before each message: a
// recipient who revoked it while the send waited gets nothing on that channel (D-29).
func TestSchedule_ConsentWithdrawnWhileWaitingIsSkippedAtSend(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(2, "sms", "email")
	r.exec("UPDATE users SET sms_consent = false WHERE id = 1")
	r.start(r.sender())
	shiftTo(clk, at, 0)
	r.waitCompleted(id, 10*time.Second)
	if got := r.status(id, 1, "sms"); got != queue.StatusSkippedNoConsent {
		t.Fatalf("user 1 SMS = %s, want skipped_no_consent", got)
	}
	if n := r.mock.Requests(key(id, 1, "sms")); n != 0 {
		t.Fatalf("the provider got %d requests for a recipient without consent", n)
	}
	for _, d := range []struct {
		user int64
		ch   string
	}{{1, "email"}, {2, "sms"}, {2, "email"}} {
		if got := r.status(id, d.user, d.ch); got != "accepted" {
			t.Fatalf("user %d %s = %s, want accepted", d.user, d.ch, got)
		}
	}
}

// Covers: B-1
// The audience is not counted again at the send time: someone who matches the rule
// only after the approval gets nothing (D-07, D-29).
func TestSchedule_UserMatchingAfterApprovalIsNotAddedAtSendTime(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	id, at := r.scheduled(3, "sms")
	sendtest.Users(t, r.pool, 4, 4, "Yeni")
	r.start(r.sender())
	shiftTo(clk, at, 0)
	r.waitCompleted(id, 10*time.Second)
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid", id); n != 3 {
		t.Fatalf("%d deliveries, want the 3 frozen", n)
	}
	if n := r.mock.Requests(key(id, 4, "sms")); n != 0 {
		t.Fatalf("the user added after approval got %d requests", n)
	}
}

// waitForALockWait waits until a session of the test's database waits on a lock: the
// call another goroutine started is blocked where the test meant it to be.
func (r *rig) waitForALockWait() {
	r.t.Helper()
	r.waitFor("a session to wait on a lock", 10*time.Second, func() bool {
		return r.count("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") > 0
	})
}

// cancelIn runs a cancel of campaign id on its own goroutine and returns its result.
func cancelIn(approvals *campaign.Approvals, id string) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := approvals.Cancel(context.Background(), id)
		done <- err
	}()
	return done
}

func (r *rig) result(done <-chan error) error {
	r.t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		r.t.Fatal("the cancel did not return")
		return nil
	}
}

// Covers: B-1
// A cancel at the moment the worker takes the first message: the two lock the same rows
// in the same order, so either the cancel wins and nothing is claimed, or the claim
// wins and the cancel is refused with every delivery left to send. Never a mix, and
// never a queued delivery under a cancelled campaign. Both orders are forced first, by
// a transaction of the test that holds what one side would take first; with the
// cancel's lock order reversed, both fail every time (the slice-reviewer's M1). Then
// thirty free races.
func TestSchedule_CancelRacingTheFirstClaimCancelsAllOrSendsAll(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	approvals := &campaign.Approvals{DB: r.pool, Clock: clk, Settings: sendtest.Settings, Zone: time.UTC}
	sendtest.Users(t, r.pool, 1, 20, "Ayşe")
	ctx := context.Background()
	var conflict *campaign.ConflictError

	// The claim locks first: it holds the first delivery when the cancel starts, then
	// writes what the claim writes, the delivery and the campaign, and commits. The
	// cancel waits for it, sees the send started, and cancels nothing.
	first, _ := sendtest.ApproveAt(t, r.pool, clk, sendtest.Copy, clk.Now().Add(time.Hour), "sms")
	clk.Shift(time.Hour + time.Minute)
	claim, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var held int64
	if err := claim.QueryRow(ctx, "SELECT id FROM deliveries WHERE campaign_id = $1::uuid ORDER BY id LIMIT 1 FOR UPDATE", first).Scan(&held); err != nil {
		t.Fatal(err)
	}
	done := cancelIn(approvals, first)
	r.waitForALockWait()
	if _, err := claim.Exec(ctx, "UPDATE deliveries SET status = 'sending', lease_token = gen_random_uuid(), lease_until = $2 WHERE id = $1",
		held, clk.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := claim.Exec(ctx, "UPDATE campaigns SET status = 'sending' WHERE id = $1::uuid", first); err != nil {
		t.Fatalf("the claim's campaign write: %v", err)
	}
	if err := claim.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.result(done); !errors.As(err, &conflict) || conflict.Code != "send_started" {
		t.Fatalf("the claim locked first, and the cancel answered %v; want send_started", err)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'cancelled'", first); n != 0 {
		t.Fatalf("the claim locked first, and %d deliveries were cancelled", n)
	}
	r.exec("UPDATE deliveries SET status = 'failed', lease_token = NULL, lease_until = NULL WHERE campaign_id = $1::uuid", first)

	// The cancel locks first: with the campaign held by the test, the cancel takes every
	// delivery and waits for the campaign. The real claim then takes none of them; once
	// the campaign is free the cancel cancels them all.
	second, _ := sendtest.ApproveAt(t, r.pool, clk, sendtest.Copy, clk.Now().Add(time.Hour), "sms")
	clk.Shift(time.Hour + time.Minute)
	hold, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, "SELECT id FROM campaigns WHERE id = $1::uuid FOR UPDATE", second); err != nil {
		t.Fatal(err)
	}
	done = cancelIn(approvals, second)
	r.waitForALockWait()
	if jobs, err := r.q.Claim(ctx, "sms", 50); err != nil || len(jobs) != 0 {
		t.Fatalf("the cancel locked first, and the claim took %d deliveries (%v)", len(jobs), err)
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.result(done); err != nil {
		t.Fatalf("the cancel locked first, and answered %v", err)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'cancelled'", second); n != 0 {
		t.Fatalf("the cancel locked first, and %d deliveries are not cancelled", n)
	}

	outcomes := map[string]int{}
	for range 30 {
		id, _ := sendtest.ApproveAt(t, r.pool, clk, sendtest.Copy, clk.Now().Add(time.Hour), "sms")
		clk.Shift(time.Hour + time.Minute)
		var (
			wg        sync.WaitGroup
			start     = make(chan struct{})
			jobs      []queue.Job
			claimErr  error
			cancelErr error
		)
		wg.Go(func() {
			<-start
			jobs, claimErr = r.q.Claim(t.Context(), "sms", 50)
		})
		wg.Go(func() {
			<-start
			_, cancelErr = approvals.Cancel(t.Context(), id)
		})
		close(start)
		wg.Wait()
		if claimErr != nil {
			t.Fatalf("Claim: %v", claimErr)
		}
		var conflict *campaign.ConflictError
		switch {
		case cancelErr == nil:
			outcomes["cancelled"]++
			if len(jobs) != 0 {
				t.Fatalf("the cancel won, but the claim took %d deliveries", len(jobs))
			}
			if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'cancelled'", id); n != 0 {
				t.Fatalf("the cancel won, but %d deliveries are not cancelled", n)
			}
		case errors.As(cancelErr, &conflict) && conflict.Code == "send_started":
			// The claim may have taken only the rows the cancel had not locked yet; the
			// rest stay queued for the next claim, so everything is still sent.
			outcomes["started"]++
			if len(jobs) == 0 {
				t.Fatal("the cancel was refused, but the claim took nothing")
			}
			if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'cancelled'", id); n != 0 {
				t.Fatalf("the claim won, but %d deliveries are cancelled", n)
			}
			if n := r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'sending'", id); n != 1 {
				t.Fatal("the claim won, but the campaign is not sending")
			}
			// Hand them back, so the next round's claim sees only its own campaign.
			r.exec("UPDATE deliveries SET status = 'failed', lease_token = NULL, lease_until = NULL WHERE campaign_id = $1::uuid", id)
		default:
			t.Fatalf("Cancel: %v", cancelErr)
		}
	}
	t.Logf("outcomes over 30 races: %v", outcomes)
}

// Covers: B-1
// A cancel that starts while a transaction holding the campaign writes a delivery the
// cancel's first lock could not see yet, as an approval still committing does: once it
// commits, the cancel cancels that delivery too and answers cancelled, not
// send_started (the slice-reviewer's m2).
func TestSchedule_CancelWaitingForAnApprovalToCommitCancelsItsDeliveries(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	approvals := &campaign.Approvals{DB: r.pool, Clock: clk, Settings: sendtest.Settings, Zone: time.UTC}
	id, at := r.scheduled(3, "sms")
	sendtest.Users(t, r.pool, 4, 4, "Yeni")
	ctx := context.Background()
	approval, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = approval.Rollback(ctx) }()
	if _, err := approval.Exec(ctx, "SELECT id FROM campaigns WHERE id = $1::uuid FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	if _, err := approval.Exec(ctx, `INSERT INTO deliveries (campaign_id, user_id, channel, idempotency_key, next_attempt_at, created_at)
VALUES ($1::uuid, 4, 'sms', $2, $3, $4)`, id, key(id, 4, "sms"), at, clk.Now()); err != nil {
		t.Fatal(err)
	}
	done := cancelIn(approvals, id)
	r.waitForALockWait()
	if err := approval.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.result(done); err != nil {
		t.Fatalf("the cancel answered %v; want cancelled", err)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status <> 'cancelled'", id); n != 0 {
		t.Fatalf("%d of 4 deliveries are not cancelled", n)
	}
}

// Covers: B-1
// scc_queue_depth counts what is due: a send scheduled for later is not a backlog until
// its time comes, but a retry waiting out its backoff is (the slice-reviewer's M2).
func TestSchedule_QueueDepthCountsOnlyDueDeliveries(t *testing.T) {
	clk := &clock.Shifted{}
	r := newRig(t, rigOptions{clock: clk})
	_, at := r.scheduled(3, "sms")
	sendtest.Users(t, r.pool, 4, 5, "Can")
	// A campaign approved for now, over all five users, two of them waiting to be tried
	// again in a minute.
	now, _ := sendtest.Approve(t, r.pool, clk, sendtest.Copy, "sms")
	r.exec(`UPDATE deliveries SET attempts = 1, next_attempt_at = $2
WHERE id IN (SELECT id FROM deliveries WHERE campaign_id = $1::uuid ORDER BY id LIMIT 2)`, now, clk.Now().Add(time.Minute))
	reg := prometheus.NewRegistry()
	s := r.sender()
	s.Metrics = sender.NewMetrics(reg)
	depth := func() string {
		sender.ReadQueueDepth(s, t.Context())
		rec := httptest.NewRecorder()
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
		return rec.Body.String()
	}
	if text := depth(); !strings.Contains(text, `scc_queue_depth{channel="sms"} 5`+"\n") {
		t.Fatalf("before the send time, want the 5 due messages only:\n%s", text)
	}
	shiftTo(clk, at, 0)
	if text := depth(); !strings.Contains(text, `scc_queue_depth{channel="sms"} 8`+"\n") {
		t.Fatalf("at the send time, want all 8:\n%s", text)
	}
}
