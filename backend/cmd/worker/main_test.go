package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// Covers: FR-OBS-03, FR-OBS-02
func TestWorkerProcess_ServesHealthReadinessAndMetrics(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	h, sendMetrics := newHandler(slog.New(slog.DiscardHandler), pool, ms, clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))
	if sendMetrics == nil {
		t.Fatal("newHandler gave the Sender no metrics")
	}
	var body string
	get := func(path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		body = rec.Body.String()
		return rec.Code
	}

	// Not migrated yet: up, but not ready.
	if code := get("/healthz"); code != http.StatusOK {
		t.Errorf("/healthz = %d, want 200", code)
	}
	if code := get("/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("/readyz before migrating = %d, want 503", code)
	}
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		if code := get(path); code != http.StatusOK {
			t.Errorf("%s = %d, want 200", path, code)
		}
	}
	// The worker serves the send series, from the registry newHandler made for the
	// Sender (FR-OBS-02).
	for _, name := range []string{"scc_deliveries_total", "scc_provider_requests_total", "scc_provider_request_duration_seconds", "scc_queue_depth", "scc_channel_paused"} {
		if !strings.Contains(body, "# TYPE "+name+" ") {
			t.Errorf("/metrics does not serve %s", name)
		}
	}
}
