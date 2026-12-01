package sender

import (
	"sync"
	"time"
)

// Limiter spaces the dispatches of one channel (FR-SND-02, A-20): a token bucket at
// rate a second with a burst of 1, so two dispatches are always at least 1/rate apart
// and no sliding second holds more than rate of them. A pause (FR-SND-07) holds every
// dispatch until it ends. Each channel has its own, so one channel never slows the
// other.
type Limiter struct {
	interval time.Duration

	mu     sync.Mutex
	next   time.Time // the earliest the next dispatch may go
	paused time.Time // no dispatch before this
}

// NewLimiter returns a limiter of rate dispatches a second.
func NewLimiter(rate int) *Limiter {
	return &Limiter{interval: time.Second / time.Duration(rate)}
}

// Reserve books the next dispatch, at now or later, and returns its time. The caller
// waits until then.
func (l *Limiter) Reserve(now time.Time) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	at := now
	if l.next.After(at) {
		at = l.next
	}
	if l.paused.After(at) {
		at = l.paused
	}
	l.next = at.Add(l.interval)
	return at
}

// Pause holds every dispatch until until; a shorter pause never cuts a longer one.
func (l *Limiter) Pause(until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until.After(l.paused) {
		l.paused = until
	}
}

// PausedUntil returns when the current pause ends; a time in the past means none.
func (l *Limiter) PausedUntil() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.paused
}
