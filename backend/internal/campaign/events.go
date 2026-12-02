package campaign

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
)

// The dashboard's event stream (FR-OBS-01, A-22, D-26).
const (
	// DefaultStreamPoll is how often an open stream reads the send's state.
	DefaultStreamPoll = time.Second
	// streamKeepAlive is the longest a stream stays silent: a comment then keeps an idle
	// connection open through proxies.
	streamKeepAlive = 15 * time.Second
	// streamLimit ends a stream; the browser connects again and gets the full state.
	// It also bounds the write deadline the stream runs under.
	streamLimit = 10 * time.Minute
	// streamRetry is how long the browser waits before it connects again.
	streamRetry = 2 * time.Second
)

// StatsEvent is the name of the stream's one event: the send's full state, as GET
// .../stats gives it.
const StatsEvent = "stats"

// events is GET /api/campaigns/{id}/events: the send's state on connect, then each
// change within a poll, until the send ended: completed, or cancelled before it started
// (B-1). A campaign that cannot be read gets the error envelope before the stream
// starts.
func (a *API) events(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	st, err := Stats(ctx, a.DB, id, a.Approvals.Zone, a.Clock.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	poll := a.StreamPoll
	if poll <= 0 {
		poll = DefaultStreamPoll
	}
	sse := httpapi.StartSSE(w, streamLimit+poll)
	if sse.Retry(streamRetry) != nil || sse.Send(StatsEvent, st) != nil || st.Status.Final() {
		return
	}
	last := sameState(st)
	tick := time.NewTicker(poll)
	defer tick.Stop()
	end := time.NewTimer(streamLimit)
	defer end.Stop()
	var silent time.Duration
	// The server shutting down ends the stream, so it does not hold the shutdown; the
	// browser connects again to the next process (the slice-reviewer's finding 1).
	stopping := httpapi.Stopping(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-stopping:
			return
		case <-end.C:
			return
		case <-tick.C:
		}
		st, err := Stats(ctx, a.DB, id, a.Approvals.Zone, a.Clock.Now())
		if err != nil {
			if ctx.Err() == nil {
				// The page keeps its last numbers and says it cannot read the state; the
				// browser connects again.
				a.Logger.WarnContext(ctx, "reading the send's state for its stream", "campaign_id", id, "error", err)
			}
			return
		}
		if state := sameState(st); state != last {
			if sse.Send(StatsEvent, st) != nil {
				return
			}
			last, silent = state, 0
			if st.Status.Final() {
				return
			}
			continue
		}
		if silent += poll; silent >= streamKeepAlive {
			if sse.Comment("keepalive") != nil {
				return
			}
			silent = 0
		}
	}
}

// sameState is the state as far as the page shows it: the server's time and the
// heartbeat's age move every second without anything else changing, so they are left
// out of the comparison (the heartbeat's own time and its staleness are in).
func sameState(st SendStats) string {
	st.Now, st.Worker.AgeSeconds = "", nil
	b, _ := json.Marshal(st)
	return string(b)
}
