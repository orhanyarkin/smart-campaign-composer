package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
)

// SSE writes a server-sent event stream (FR-CNT-09). nginx passes it through unbuffered:
// proxy_buffering is off for /api, and X-Accel-Buffering says so again.
type SSE struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// StartSSE sends the stream's headers and lets it run for limit, past the server's write
// timeout. Every write after a client went away fails, and the caller's context ends
// with it.
func StartSSE(w http.ResponseWriter, limit time.Duration) *SSE {
	rc := http.NewResponseController(w)
	extendWriteDeadline(rc, limit)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	return &SSE{w: w, rc: rc}
}

// ExtendWriteDeadline lets a long answer run for limit, past the server's write timeout.
// A socket deadline is wall time, compared with the system clock by the net package, so
// it is set from the system clock and never from an injected one: a test's fake "now"
// would put it in the past and close the connection at the first write.
func ExtendWriteDeadline(w http.ResponseWriter, limit time.Duration) {
	extendWriteDeadline(http.NewResponseController(w), limit)
}

func extendWriteDeadline(rc *http.ResponseController, limit time.Duration) {
	_ = rc.SetWriteDeadline(clock.System{}.Now().Add(limit))
}

// Comment writes a comment line, which the browser ignores, and flushes it: it keeps an
// idle stream open through proxies.
func (s *SSE) Comment(text string) error {
	if _, err := s.w.Write([]byte(": " + text + "\n\n")); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Retry tells the browser how long to wait before it connects again after the stream
// ends.
func (s *SSE) Retry(d time.Duration) error {
	if _, err := s.w.Write([]byte("retry: " + strconv.FormatInt(d.Milliseconds(), 10) + "\n\n")); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Send writes one event with a JSON data line and flushes it.
func (s *SSE) Send(event string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := s.w.Write([]byte("event: " + event + "\ndata: " + string(body) + "\n\n")); err != nil {
		return err
	}
	return s.rc.Flush()
}
