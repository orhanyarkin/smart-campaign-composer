package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

// SSE writes a server-sent event stream (FR-CNT-09). nginx passes it through unbuffered:
// proxy_buffering is off for /api, and X-Accel-Buffering says so again.
type SSE struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// StartSSE sends the stream's headers and lets it run until deadline, past the server's
// write timeout. Every write after a client went away fails, and the caller's context
// ends with it.
func StartSSE(w http.ResponseWriter, deadline time.Time) *SSE {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(deadline)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	return &SSE{w: w, rc: rc}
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
