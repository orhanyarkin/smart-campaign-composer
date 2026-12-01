package sender_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

const standingBy = "another worker holds the send lock; standing by"

// startHolder starts a sender and waits until it holds the send lock: only the holder
// writes the heartbeat.
func (r *rig) startHolder() (stop func()) {
	r.t.Helper()
	stop = r.start(r.sender())
	r.waitFor("the first worker to take the send lock", 5*time.Second, func() bool { return !r.beatAt().IsZero() })
	return stop
}

// startStandby starts a second sender, counts what it dispatches, and waits until it
// stands by.
func (r *rig) startStandby() *atomic.Int64 {
	r.t.Helper()
	var sent atomic.Int64
	s := r.sender()
	s.OnDispatch = func(string, time.Time) { sent.Add(1) }
	r.start(s)
	r.waitFor("the second worker to stand by", 5*time.Second, func() bool { return strings.Contains(r.logs.String(), standingBy) })
	return &sent
}

// Covers: FR-SND-02
// Two workers on one database: the limiter is per process, so if both sent, each
// channel would get twice the rate. The second stands by and sends nothing while the
// first holds the send lock (the code tour's B4).
func TestSend_SecondWorkerSendsNothingWhileTheFirstHoldsTheLock(t *testing.T) {
	r := newRig(t, rigOptions{})
	r.startHolder()
	second := r.startStandby()

	id := r.approve(sendtest.Copy, 150, "sms", "email")
	r.waitCompleted(id, 30*time.Second)
	if n := second.Load(); n != 0 {
		t.Fatalf("the standby worker dispatched %d messages", n)
	}
	if n := r.mock.Deliveries(); n == 0 {
		t.Fatal("nothing was delivered")
	}
}

// Covers: FR-SND-02, NFR-REL-03
// When the worker that sends stops, the standby takes the lock and sends the rest.
func TestSend_StandbyWorkerTakesOverWhenTheSenderStops(t *testing.T) {
	r := newRig(t, rigOptions{})
	stopFirst := r.startHolder()
	second := r.startStandby()
	stopFirst()

	id := r.approve(sendtest.Copy, 50, "sms")
	r.waitCompleted(id, 15*time.Second)
	if sent, delivered := second.Load(), r.mock.Deliveries(); sent == 0 || int(sent) != delivered {
		t.Fatalf("the standby dispatched %d, the provider got %d; want all of them from the standby", sent, delivered)
	}
}

// Covers: FR-OBS-01
// A worker that stands by writes no heartbeat, so the dashboard's heartbeat is always
// the sending worker's: a standby beside a stalled sender cannot hide the stall.
func TestSender_StandbyWritesNoHeartbeat(t *testing.T) {
	r := newRig(t, rigOptions{})
	ctx := context.Background()
	holder, err := pgx.ConnectConfig(ctx, r.pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close(context.Background()) })
	var took bool
	if err := holder.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", sender.LockKey).Scan(&took); err != nil || !took {
		t.Fatalf("the test could not take the send lock: %v", err)
	}

	s := r.sender()
	s.Heartbeat = 20 * time.Millisecond
	r.start(s)
	r.waitFor("the worker to stand by", 5*time.Second, func() bool { return strings.Contains(r.logs.String(), standingBy) })
	time.Sleep(200 * time.Millisecond) // ten heartbeats' worth
	if at := r.beatAt(); !at.IsZero() {
		t.Fatalf("the standby wrote a heartbeat at %v", at)
	}

	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", sender.LockKey); err != nil {
		t.Fatal(err)
	}
	r.waitFor("the heartbeat once the worker holds the lock", 5*time.Second, func() bool { return !r.beatAt().IsZero() })
}

// Covers: FR-SND-02, NFR-REL-05
// The lock lives in a session of its own. When that session ends (a database restart,
// or a connection cut), the lock is free for another worker: the sender notices, stops
// sending, and takes the lock again before it sends any more.
func TestSend_WorkerThatLosesTheLockStopsSendingUntilItTakesItAgain(t *testing.T) {
	r := newRig(t, rigOptions{})
	r.startHolder()
	ctx := context.Background()

	var pid int
	if err := r.pool.QueryRow(ctx, `SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&pid); err != nil {
		t.Fatalf("finding the session of the send lock: %v", err)
	}
	other, err := pgx.ConnectConfig(ctx, r.pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close(context.Background()) })

	// End the lock's session, and take the lock in another before the worker can.
	r.exec("SELECT pg_terminate_backend($1)", pid)
	r.waitFor("another session to take the freed lock", 2*time.Second, func() bool {
		var took bool
		_ = other.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", sender.LockKey).Scan(&took)
		return took
	})
	r.waitFor("the worker to notice", 5*time.Second, func() bool {
		return strings.Contains(r.logs.String(), "lost the send lock")
	})
	r.waitFor("the worker to stand by", 5*time.Second, func() bool {
		return strings.Contains(r.logs.String(), standingBy)
	})

	id := r.approve(sendtest.Copy, 20, "sms")
	time.Sleep(time.Second)
	if n := r.mock.Deliveries(); n != 0 {
		t.Fatalf("%d messages went out while another session held the send lock", n)
	}
	if _, err := other.Exec(ctx, "SELECT pg_advisory_unlock($1)", sender.LockKey); err != nil {
		t.Fatal(err)
	}
	r.waitCompleted(id, 15*time.Second)
	if n := r.mock.Deliveries(); n != 20 {
		t.Fatalf("%d delivered after the worker took the lock again, want 20", n)
	}
}
