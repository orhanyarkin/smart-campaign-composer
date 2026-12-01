package sender

import (
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
)

// Class is what an answer of the provider means for its delivery (FR-SND-06, D-05).
type Class int

// The classes.
const (
	// Accepted: the provider took the message.
	Accepted Class = iota
	// Permanent: the provider refused it, and asking again will not change that.
	Permanent
	// Retryable: the outcome is unknown or the provider failed; the same key may go again.
	Retryable
	// RateLimited: the provider is under load; the whole channel waits (FR-SND-07).
	RateLimited
)

func (c Class) String() string {
	switch c {
	case Accepted:
		return "accepted"
	case Permanent:
		return "permanent"
	case Retryable:
		return "retryable"
	case RateLimited:
		return "rate_limited"
	}
	return "class(" + strconv.Itoa(int(c)) + ")"
}

// Classify reads one answer: 2xx is accepted; 429 rate-limited; 408, 5xx, a timeout and
// a network error retryable, since the message may or may not have gone and the key
// makes another try safe; any other status permanent, a redirect included, since the
// adapter follows none.
func Classify(a provider.Answer) Class {
	switch {
	case a.Err != nil:
		return Retryable
	case a.Status >= 200 && a.Status < 300:
		return Accepted
	case a.Status == http.StatusTooManyRequests:
		return RateLimited
	case a.Status == http.StatusRequestTimeout, a.Status >= 500:
		return Retryable
	}
	return Permanent
}

// Reason says why an answer did not end accepted, for the delivery's last_error and the
// logs. It names no recipient.
func Reason(a provider.Answer) string {
	switch {
	case a.Err != nil && provider.IsTimeout(a.Err):
		return "the provider call timed out"
	case a.Err != nil:
		return "the provider could not be reached or closed the connection"
	case a.Status == http.StatusTooManyRequests && a.Reason != "":
		return "the provider answered 429 (" + a.Reason + ")"
	}
	return "the provider answered " + strconv.Itoa(a.Status)
}

// Policy is the retry policy (FR-SND-06, A-38).
type Policy struct {
	// Backoff of the nth retryable failure: full jitter over Base·2^(n-1), at most Cap.
	Base, Cap time.Duration
	// MaxAttempts bounds the attempts that were not 429s; MaxRateLimited the 429s.
	MaxAttempts    int
	MaxRateLimited int
	// Jitter returns a duration in [0, max]; nil uses a seeded generator of its own.
	Jitter func(max time.Duration) time.Duration
}

// DefaultPolicy is D-05's: 1 s doubling to 30 s with full jitter, 5 attempts, 20 429s.
func DefaultPolicy(seed uint64) Policy {
	return Policy{Base: time.Second, Cap: 30 * time.Second, MaxAttempts: 5, MaxRateLimited: 20, Jitter: NewJitter(seed)}
}

// NewJitter returns a Jitter from a generator seeded with seed (NFR-TST-03), safe for
// concurrent use.
func NewJitter(seed uint64) func(time.Duration) time.Duration {
	var mu sync.Mutex
	rnd := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) //nolint:gosec // G404: jitter, not a secret
	return func(maxWait time.Duration) time.Duration {
		if maxWait <= 0 {
			return 0
		}
		mu.Lock()
		defer mu.Unlock()
		return time.Duration(rnd.Int64N(int64(maxWait) + 1))
	}
}

// Backoff is the wait after the nth retryable failure, n from 1: a random time from 0 to
// the exponential bound (full jitter), so many deliveries that failed together do not
// come back together.
func (p Policy) Backoff(n int) time.Duration {
	bound := p.Cap
	if n < 1 {
		n = 1
	}
	if n <= 32 {
		if d := p.Base << (n - 1); d > 0 && d < p.Cap {
			bound = d
		}
	}
	return p.Jitter(bound)
}
