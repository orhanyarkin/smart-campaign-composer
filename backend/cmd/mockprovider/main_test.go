package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
)

// Covers: FR-OBS-03
func TestMockProviderProcess_ServesHealthWithoutADatabase(t *testing.T) {
	h := newHandler(slog.New(slog.DiscardHandler), clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))
	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200", path, rec.Code)
		}
	}
}
