package sender_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

// beatAt reads the heartbeat row, or the zero time when there is none.
func (r *rig) beatAt() time.Time {
	r.t.Helper()
	var at time.Time
	_ = r.pool.QueryRow(context.Background(), "SELECT beat_at FROM worker_heartbeat").Scan(&at)
	return at
}

// Covers: FR-OBS-01
// The send loop writes its heartbeat at once and keeps writing it while it runs, and
// stops when the loop stops, so the dashboard sees a worker that stopped (A-23).
func TestSender_WritesAHeartbeatWhileItRuns(t *testing.T) {
	r := newRig(t, rigOptions{})
	s := r.sender()
	s.Heartbeat = 20 * time.Millisecond
	stop := r.start(s)
	r.waitFor("the first heartbeat", 2*time.Second, func() bool { return !r.beatAt().IsZero() })
	first := r.beatAt()
	r.waitFor("a later heartbeat", 2*time.Second, func() bool { return r.beatAt().After(first) })

	stop()
	last := r.beatAt()
	time.Sleep(100 * time.Millisecond)
	if !r.beatAt().Equal(last) {
		t.Fatal("the heartbeat goes on after the send loop stopped")
	}
}

// Covers: FR-OBS-02
// The worker's series count what happened: each delivery's end and each provider call
// by what its answer meant, per channel.
func TestSend_RecordsDeliveriesAndProviderCallsInMetrics(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 3, "sms")
	reg := prometheus.NewRegistry()
	s := r.sender()
	s.Metrics = sender.NewMetrics(reg)
	s.Provider = refuse(s.Provider, key(id, 3, "sms"))
	r.start(s)
	r.waitCompleted(id, 10*time.Second)

	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	text := rec.Body.String()
	for _, line := range []string{
		`scc_deliveries_total{channel="sms",status="accepted"} 2`,
		`scc_deliveries_total{channel="sms",status="failed"} 1`,
		`scc_deliveries_total{channel="email",status="accepted"} 0`,
		`scc_provider_requests_total{channel="sms",result="accepted"} 2`,
		`scc_provider_requests_total{channel="sms",result="permanent"} 1`,
		`scc_provider_request_duration_seconds_count{channel="sms"} 3`,
		`scc_channel_paused{channel="sms"} 0`,
	} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("/metrics lacks %s", line)
		}
	}
}
