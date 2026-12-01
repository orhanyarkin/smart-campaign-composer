package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// Covers: FR-OBS-03
func TestWorkerProcess_ServesHealthReadinessAndMetrics(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	m := obs.NewMetrics()
	sender.NewMetrics(m.Registry)
	h := newHandler(slog.New(slog.DiscardHandler), pool, ms, clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)), m)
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
	// The worker serves the send series it was given (FR-OBS-02).
	if !strings.Contains(body, "# TYPE scc_deliveries_total ") {
		t.Errorf("/metrics does not serve the send series")
	}
}
