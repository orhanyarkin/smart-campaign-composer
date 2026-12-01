package queue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

var start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

const lease = 30 * time.Second

// setup approves a campaign for users 1..n on channels and returns its queue.
func setup(t *testing.T, n int64, channels ...string) (*queue.Postgres, *pgxpool.Pool, *clock.Fake, string) {
	t.Helper()
	pool, _ := pgtest.NewDatabase(t)
	clk := clock.NewFake(start)
	sendtest.Users(t, pool, 1, n, "Ayşe")
	id, _ := sendtest.Approve(t, pool, clk, sendtest.Copy, channels...)
	return &queue.Postgres{DB: pool, Clock: clk, Lease: lease}, pool, clk, id
}

func claim(t *testing.T, q *queue.Postgres, channel string, max int) []queue.Job {
	t.Helper()
	jobs, err := q.Claim(t.Context(), channel, max)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	return jobs
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// Covers: FR-SND-01, NFR-CON-02
// Ten workers claim batches of one queue of 5,000 at once: no delivery is ever held by
// two of them, and each is claimed once.
func TestQueue_ConcurrentWorkersNeverHoldSameDelivery(t *testing.T) {
	q, pool, _, _ := setup(t, 5000, "sms")
	var (
		mu      sync.Mutex
		held    = map[int64]int{} // delivery -> worker holding it
		claimed = map[int64]int{} // delivery -> times claimed
		wg      sync.WaitGroup
		errs    = make(chan error, 10)
	)
	for w := range 10 {
		wg.Go(func() {
			for {
				jobs, err := q.Claim(context.Background(), "sms", 50)
				if err != nil {
					errs <- err
					return
				}
				if len(jobs) == 0 {
					return
				}
				mu.Lock()
				for _, j := range jobs {
					if other, ok := held[j.ID]; ok {
						mu.Unlock()
						t.Errorf("delivery %d claimed by worker %d while worker %d holds it", j.ID, w, other)
						return
					}
					held[j.ID] = w
					claimed[j.ID]++
				}
				mu.Unlock()
				for _, j := range jobs {
					mu.Lock()
					delete(held, j.ID)
					mu.Unlock()
					if err := q.Fail(context.Background(), j, queue.StatusFailed, "test"); err != nil {
						errs <- err
						return
					}
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if len(claimed) != 5000 {
		t.Fatalf("claimed %d deliveries, want 5000", len(claimed))
	}
	for id, n := range claimed {
		if n != 1 {
			t.Fatalf("delivery %d claimed %d times", id, n)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM deliveries WHERE status = 'failed'"); n != 5000 {
		t.Fatalf("%d deliveries ended, want 5000", n)
	}
}

// Covers: FR-SND-01
// A lease that ran out is taken back by the next claim, with a new token. The claim
// counts no attempt: the sender counts one when its call is about to start (A-19).
func TestQueue_ExpiredLeaseIsReclaimed(t *testing.T) {
	q, _, clk, _ := setup(t, 1, "sms")
	first := claim(t, q, "sms", 10)
	if len(first) != 1 || first[0].Attempts != 0 {
		t.Fatalf("first claim = %+v, want one job with no attempt yet", first)
	}
	if again := claim(t, q, "sms", 10); len(again) != 0 {
		t.Fatalf("a held lease was claimed again: %+v", again)
	}
	clk.Advance(lease)
	second := claim(t, q, "sms", 10)
	if len(second) != 1 || second[0].ID != first[0].ID {
		t.Fatalf("after the lease ran out the claim got %+v, want delivery %d", second, first[0].ID)
	}
	if second[0].Lease == first[0].Lease {
		t.Fatalf("reclaim = %+v, want a new token", second[0])
	}
}

// Covers: FR-SND-01
func TestQueue_DoesNotClaimBeforeNextAttemptAt(t *testing.T) {
	q, _, clk, _ := setup(t, 1, "sms")
	jobs := claim(t, q, "sms", 10)
	if err := q.Retry(t.Context(), jobs[0], clk.Now().Add(10*time.Second), "busy", false, false); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10*time.Second - time.Millisecond)
	if early := claim(t, q, "sms", 10); len(early) != 0 {
		t.Fatalf("claimed before next_attempt_at: %+v", early)
	}
	clk.Advance(time.Millisecond)
	if due := claim(t, q, "sms", 10); len(due) != 1 || due[0].ID != jobs[0].ID {
		t.Fatalf("at next_attempt_at the claim got %+v, want the delivery", due)
	}
}

// Covers: FR-SND-01
// A claim takes the channel it names and no more than it asks for (D-24); the claim
// also moves the campaign to sending (FR-SND-09).
func TestQueue_ClaimTakesAtMostTheBatchOfOneChannel(t *testing.T) {
	q, pool, _, id := setup(t, 30, "sms", "email")
	if n := count(t, pool, "SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'approved'", id); n != 1 {
		t.Fatal("the campaign is not approved before the first claim")
	}
	sms := claim(t, q, "sms", 10)
	if len(sms) != 10 {
		t.Fatalf("claimed %d, want 10", len(sms))
	}
	for _, j := range sms {
		if j.Channel != "sms" || j.CampaignID != id || len(j.Key) != 64 {
			t.Fatalf("job %+v is not an SMS of campaign %s with its key", j, id)
		}
	}
	if rest := claim(t, q, "sms", 100); len(rest) != 20 {
		t.Fatalf("second claim took %d, want the 20 left", len(rest))
	}
	if none := claim(t, q, "sms", 100); len(none) != 0 {
		t.Fatalf("claimed %d SMS from an empty channel", len(none))
	}
	if email := claim(t, q, "email", 5); len(email) != 5 || email[0].Channel != "email" {
		t.Fatalf("email claim = %+v, want 5 emails", email)
	}
	if n := count(t, pool, "SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'sending'", id); n != 1 {
		t.Fatal("the first claim did not move the campaign to sending")
	}
}

// Covers: FR-SND-01
// A worker whose lease ran out cannot write: not a result, not a retry, not a release.
func TestQueue_ReclaimedDeliveryRefusesTheOldLease(t *testing.T) {
	q, pool, clk, _ := setup(t, 1, "sms")
	old := claim(t, q, "sms", 1)[0]
	clk.Advance(lease)
	current := claim(t, q, "sms", 1)[0]

	if err := q.Fail(t.Context(), old, queue.StatusFailed, "late"); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("Fail with the old lease = %v, want ErrLeaseLost", err)
	}
	if err := q.Retry(t.Context(), old, clk.Now(), "late", false, false); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("Retry with the old lease = %v, want ErrLeaseLost", err)
	}
	if err := q.Release(t.Context(), []queue.Job{old}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM deliveries WHERE status = 'sending' AND lease_token = $1::uuid", current.Lease); n != 1 {
		t.Fatal("a write with the old lease changed the delivery the new claim holds")
	}
	if err := q.Fail(t.Context(), current, queue.StatusFailed, "done"); err != nil {
		t.Fatalf("Fail with the current lease: %v", err)
	}
}

// Covers: FR-SND-01
// A row handed back unsent (a pause, a shutdown) is queued again as before the claim,
// with no attempt counted (A-19).
func TestQueue_ReleaseReturnsUnsentDeliveriesWithoutAnAttempt(t *testing.T) {
	q, pool, _, _ := setup(t, 3, "sms")
	jobs := claim(t, q, "sms", 10)
	if len(jobs) != 3 {
		t.Fatalf("claimed %d, want 3", len(jobs))
	}
	if err := q.Release(t.Context(), jobs); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 0 AND lease_token IS NULL"); n != 3 {
		t.Fatalf("%d of 3 released deliveries are queued with no attempt", n)
	}
	again := claim(t, q, "sms", 10)
	if len(again) != 3 || again[0].Attempts != 0 {
		t.Fatalf("claim after release = %+v, want 3 jobs with no attempt", again)
	}
}
