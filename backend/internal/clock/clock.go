// Package clock is the only package that reads wall time. Everything else takes a
// Clock, so tests control "now" (FR-AUD-06, NFR-TST-03). forbidigo enforces this.
package clock

import (
	"sync"
	"time"
)

// Clock tells the current time.
type Clock interface {
	Now() time.Time
}

// System is the real clock. It returns UTC, since timestamps are stored in UTC (A-34).
type System struct{}

// Now returns the current time in UTC.
func (System) Now() time.Time { return time.Now().UTC() }

// Fake is a clock that only moves when told to. It is safe for concurrent use.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a Fake clock set to t.
func NewFake(t time.Time) *Fake { return &Fake{now: t} }

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Advance moves the fake time forward by d.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// Shifted is the real clock moved by an offset that only grows: time runs as it does,
// and a test can jump it forward, for code that waits on real time and on the clock
// at once, such as the send loop before a scheduled time (B-1). It is safe for
// concurrent use.
type Shifted struct {
	mu sync.Mutex
	by time.Duration
}

// Now returns the real time in UTC, moved by the offset.
func (s *Shifted) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return System{}.Now().Add(s.by)
}

// Shift moves the clock forward by d.
func (s *Shifted) Shift(d time.Duration) {
	s.mu.Lock()
	s.by += d
	s.mu.Unlock()
}
