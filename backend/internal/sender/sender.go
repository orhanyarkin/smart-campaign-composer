// Package sender sends the approved deliveries (FR-SND, D-01, D-05, D-24). One
// dispatcher per channel claims a batch from the queue, lets each message go when the
// channel's rate limiter allows, and sends it in its own request, with a bounded number
// of calls in flight. Each attempt checks consent again, renders and stores the payload
// at its first attempt, and sends it with the delivery's idempotency key; the answer is
// classified, and the delivery is accepted, failed, or put back with a backoff. A 429
// pauses the whole channel.
package sender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
)

// Channels are the channels the sender serves, each with its own dispatcher and limiter.
var Channels = []string{"sms", "email"}

// Sender is the send loop of the worker process.
type Sender struct {
	DB       *pgxpool.Pool
	Queue    queue.Queue
	Provider provider.Client
	Clock    clock.Clock
	Logger   *slog.Logger
	// Settings are the footers and links each message is rendered with, Identity whom it
	// comes from.
	Settings content.Settings
	Identity Identity
	// Rate is the messages a second of each channel (FR-SND-02).
	Rate   int
	Policy Policy
	// Poll is the wait before claiming again from a queue that had nothing due.
	Poll time.Duration
	// OnDispatch, if set, is told of every message the limiter let go, with the time it
	// booked: the dispatch log of FR-SND-02.
	OnDispatch func(channel string, at time.Time)
	// Metrics, if set, records the send series (FR-OBS-02).
	Metrics *Metrics
	// Heartbeat is how often the loop writes its heartbeat; zero means HeartbeatEvery.
	Heartbeat time.Duration

	limiters map[string]*Limiter
}

// The worker's settings (A-19, A-20).
const (
	// InFlight bounds the provider calls in flight per channel.
	InFlight    = 64
	DefaultPoll = 200 * time.Millisecond
	// Grace bounds the wait for the calls in flight at shutdown (NFR-REL-03).
	Grace = 10 * time.Second
	// claimRetry is the wait after a claim failed, such as while the database is down
	// (NFR-REL-05).
	claimRetry = time.Second
)

// Run sends until ctx ends. Only one sender sends at a time across the workers of a
// database: Run first takes the send lock (LockKey) and stands by while another worker
// holds it (D-01, FR-SND-02). While it sends, it checks the lock; when the lock is lost it
// stops as at shutdown and takes the lock again. A standby writes no heartbeat, so the
// dashboard's heartbeat is always the sending worker's.
func (s *Sender) Run(ctx context.Context) {
	if s.Poll <= 0 {
		s.Poll = DefaultPoll
	}
	// Once per Run, not per hold of the lock: a call still in flight from a lost hold may
	// read its channel's limiter, and a 429 pause outlives the hold it came in.
	s.limiters = map[string]*Limiter{}
	for _, ch := range Channels {
		s.limiters[ch] = NewLimiter(s.Rate)
	}
	for {
		conn := s.takeLock(ctx)
		if conn == nil {
			return
		}
		active, lost := context.WithCancel(ctx)
		var watch sync.WaitGroup
		watch.Go(func() { s.holdLock(active, lost, conn) })
		s.send(active)
		lost()
		watch.Wait()
		s.dropLock(ctx, conn)
		if ctx.Err() != nil {
			return
		}
	}
}

// send sends until ctx ends, then stops claiming, hands back what it claimed but did not
// send, and waits up to Grace for the calls in flight to finish and be recorded
// (NFR-REL-03). Whatever is still leased after that is reclaimed when the lease runs out.
func (s *Sender) send(ctx context.Context) {
	var (
		inFlight    sync.WaitGroup
		dispatchers sync.WaitGroup
	)
	for _, ch := range Channels {
		dispatchers.Go(func() { s.dispatch(ctx, ch, &inFlight) })
	}
	dispatchers.Go(func() { s.sweep(ctx) })
	dispatchers.Go(func() { s.heartbeat(ctx) })
	dispatchers.Go(func() { s.watchQueueDepth(ctx) })
	dispatchers.Wait()

	done := make(chan struct{})
	go func() { inFlight.Wait(); close(done) }()
	t := time.NewTimer(Grace)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		s.Logger.Warn("stopping with calls still in flight; their leases will run out and be reclaimed")
	}
	// The last deliveries may have ended during the wait.
	if err := s.complete(context.WithoutCancel(ctx)); err != nil {
		s.Logger.Warn("completing campaigns at shutdown", "error", err)
	}
}

// dispatch is the loop of one channel.
func (s *Sender) dispatch(ctx context.Context, ch string, inFlight *sync.WaitGroup) {
	lim := s.limiters[ch]
	slots := make(chan struct{}, InFlight)
	var claimed []queue.Job
	defer func() { s.release(ctx, claimed) }()
	for ctx.Err() == nil {
		now := s.Clock.Now()
		if until := lim.PausedUntil(); until.After(now) {
			// A 429 paused the channel (FR-SND-07): nothing is claimed, and what was
			// claimed goes back; it was never sent, so no attempt was counted.
			s.Metrics.pause(ch, true)
			s.release(ctx, claimed)
			claimed = nil
			sleep(ctx, until.Sub(now))
			continue
		}
		s.Metrics.pause(ch, false)
		if len(claimed) == 0 {
			// About one second of work, and no more than the free call slots (D-24).
			n := min(s.Rate, cap(slots)-len(slots))
			if n == 0 {
				sleep(ctx, s.Poll/4)
				continue
			}
			// A stop during the claim must not leave rows the database already leased
			// behind: the claim runs to its end (the statement timeout bounds it).
			jobs, err := s.Queue.Claim(context.WithoutCancel(ctx), ch, n)
			if err != nil {
				if ctx.Err() == nil {
					s.Logger.WarnContext(ctx, "claiming deliveries failed; trying again", "channel", ch, "error", err)
					sleep(ctx, claimRetry)
				}
				continue
			}
			if len(jobs) == 0 {
				sleep(ctx, s.Poll)
				continue
			}
			claimed = jobs
		}
		// The call slot first, so the time the limiter books is the time the message
		// goes, not a time it then waited past for a slot.
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		at := lim.Reserve(s.Clock.Now())
		sleep(ctx, at.Sub(s.Clock.Now()))
		if ctx.Err() != nil || lim.PausedUntil().After(s.Clock.Now()) {
			<-slots
			continue
		}
		// The message goes now, at the time the limiter booked (within the timer's
		// precision): the slot was taken first, so nothing waits between the two. The
		// dispatch log holds that time; the mock's own bucket checks the real arrivals
		// independently (FR-SND-02, FR-MCK-02).
		job := claimed[0]
		claimed = claimed[1:]
		if s.OnDispatch != nil {
			s.OnDispatch(ch, at)
		}
		inFlight.Go(func() {
			defer func() { <-slots }()
			// The attempt finishes and is recorded even when the worker is stopping.
			s.process(context.WithoutCancel(ctx), ch, job)
		})
	}
}

// release hands claimed jobs back unsent.
func (s *Sender) release(ctx context.Context, jobs []queue.Job) {
	if len(jobs) == 0 {
		return
	}
	if err := s.Queue.Release(context.WithoutCancel(ctx), jobs); err != nil {
		s.Logger.WarnContext(ctx, "handing back claimed deliveries failed; their leases will run out", "count", len(jobs), "error", err)
	}
}

// sweep completes the campaigns whose deliveries all ended (FR-SND-09).
func (s *Sender) sweep(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.complete(ctx); err != nil && ctx.Err() == nil {
			s.Logger.WarnContext(ctx, "completing campaigns failed; trying again", "error", err)
		}
		sleep(ctx, s.Poll)
	}
}

// process makes one attempt of one claimed delivery. A panic here must not take the
// worker down: it is logged, and the delivery's lease runs out with its attempt counted
// (A-19).
func (s *Sender) process(ctx context.Context, ch string, job queue.Job) {
	log := s.Logger.With("delivery_id", job.ID, "campaign_id", job.CampaignID, "channel", ch)
	defer func() {
		if v := recover(); v != nil {
			log.ErrorContext(ctx, "the attempt panicked; its lease will run out", "panic", fmt.Sprint(v))
		}
	}()
	p, err := s.prepare(ctx, job)
	switch {
	case errors.Is(err, queue.ErrLeaseLost):
		log.InfoContext(ctx, "the lease ran out before the attempt; another claim has the delivery")
		return
	case err != nil:
		// The lease runs out and the delivery is claimed again.
		log.WarnContext(ctx, "preparing the attempt failed", "error", err)
		return
	case p.done:
		return
	}
	log = log.With("attempt", p.tries)

	start := s.Clock.Now()
	a := s.Provider.Send(ctx, ch, job.Key, p.payload)
	now := s.Clock.Now()
	class := Classify(a)
	s.Metrics.called(ch, class, now.Sub(start))
	// An outcome that is unknown stays unknown until an answer settles it: a 2xx or a 4xx
	// does, a 5xx or a 429 does not (the message of the earlier attempt may have gone).
	unknown := p.wasUnknown || class == Unknown
	switch class {
	case Accepted:
		if s.write(ctx, log, s.Queue.Accept(ctx, job, a.MessageID)) {
			s.Metrics.ended(ch, statusAccepted)
		}
	case Permanent:
		s.end(ctx, log, job, queue.StatusFailed, Reason(a))
	case RateLimited:
		wait := a.RetryAfter
		if wait <= 0 {
			wait = s.Policy.Backoff(p.rateLimited + 1)
		}
		until := now.Add(wait)
		s.limiters[ch].Pause(until)
		s.recordPause(ctx, ch, until)
		log.InfoContext(ctx, "the provider answered 429; the channel pauses", "until", until)
		if p.rateLimited+1 >= s.Policy.MaxRateLimited {
			s.end(ctx, log, job, s.lastStatus(unknown), Reason(a)+", the last of the 429s it may get")
			return
		}
		s.write(ctx, log, s.Queue.Retry(ctx, job, until, Reason(a), true, unknown))
	case Retryable, Unknown:
		switch {
		case p.tries < s.Policy.MaxAttempts:
			s.write(ctx, log, s.Queue.Retry(ctx, job, now.Add(s.Policy.Backoff(p.tries)), Reason(a), false, unknown))
		case p.tries == s.Policy.MaxAttempts && unknown:
			// The last attempt left the outcome unknown: one confirming call with the same
			// key and payload settles it (D-05, FR-SND-06).
			s.write(ctx, log, s.Queue.Retry(ctx, job, now.Add(s.Policy.Backoff(p.tries)), Reason(a), false, true))
		default:
			s.end(ctx, log, job, s.lastStatus(unknown), Reason(a))
		}
	}
}

// lastStatus is how a delivery ends when its attempts ran out: failed when every answer
// said the message did not go out, unknown when one may have (FR-SND-06).
func (s *Sender) lastStatus(unknown bool) string {
	if unknown {
		return queue.StatusUnknown
	}
	return queue.StatusFailed
}

func (s *Sender) end(ctx context.Context, log *slog.Logger, job queue.Job, status, reason string) {
	log.InfoContext(ctx, "delivery ended", "status", status, "reason", reason)
	if s.write(ctx, log, s.Queue.Fail(ctx, job, status, reason)) {
		s.Metrics.ended(job.Channel, status)
	}
}

// write logs a failed write; the lease then runs out and the delivery is claimed again,
// and the key keeps a repeat from delivering twice. It reports whether the write held.
func (s *Sender) write(ctx context.Context, log *slog.Logger, err error) bool {
	if err != nil {
		log.WarnContext(ctx, "recording the attempt failed", "error", err)
		return false
	}
	return true
}

// sleep waits d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
