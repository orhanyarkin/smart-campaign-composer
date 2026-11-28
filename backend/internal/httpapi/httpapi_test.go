package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
)

// Text that must never reach a response: SQL, database errors and Go internals. The
// fixtures hold no personal data, since logging the cause is expected (NFR-SEC-03).
var internals = []string{"SELECT", "duplicate key", "users_pkey", "SQLSTATE", "goroutine", "panic", ".go:"}

// testHandler builds a mux behind the shared middleware, logging into buf.
func testHandler(t *testing.T, buf *bytes.Buffer, register func(mux *http.ServeMux, logger *slog.Logger)) http.Handler {
	t.Helper()
	logger := obs.NewLogger(buf, slog.LevelDebug, "test")
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	obs.Register(mux, logger, m)
	register(mux, logger)
	return httpapi.Wrap(mux, logger, m, clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	return rec
}

// decodeEnvelope checks the body is exactly {code, message, details}.
func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) httpapi.Error {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json; body %q", ct, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body is not JSON: %v; body %q", err, rec.Body.String())
	}
	if keys := slices.Sorted(maps.Keys(raw)); !slices.Equal(keys, []string{"code", "details", "message"}) {
		t.Fatalf("envelope keys = %v, want code, details, message", keys)
	}
	var e httpapi.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decoding the envelope: %v", err)
	}
	return e
}

func assertNoInternals(t *testing.T, body string) {
	t.Helper()
	for _, s := range internals {
		if strings.Contains(body, s) {
			t.Errorf("response leaks %q: %s", s, body)
		}
	}
}

// Covers: NFR-REL-01
func TestAPI_ErrorsAreJSONWithoutInternals(t *testing.T) {
	var logs bytes.Buffer
	h := testHandler(t, &logs, func(mux *http.ServeMux, logger *slog.Logger) {
		mux.HandleFunc("GET /api/boom", func(w http.ResponseWriter, r *http.Request) {
			err := errors.New(`ERROR: duplicate key value violates unique constraint "users_pkey" (SQLSTATE 23505) in SELECT id FROM users WHERE id = $1`)
			httpapi.InternalError(w, r, logger, err)
		})
	})

	cases := []struct {
		method, target string
		status         int
		code           string
	}{
		{http.MethodGet, "/api/boom", http.StatusInternalServerError, "internal"},
		{http.MethodGet, "/api/no-such-route", http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/boom", http.StatusMethodNotAllowed, "method_not_allowed"},
	}
	for _, tc := range cases {
		rec := do(t, h, tc.method, tc.target)
		if rec.Code != tc.status {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.target, rec.Code, tc.status)
		}
		e := decodeEnvelope(t, rec)
		if e.Code != tc.code || e.Message == "" {
			t.Errorf("%s %s: envelope %+v, want code %q and a message", tc.method, tc.target, e, tc.code)
		}
		assertNoInternals(t, rec.Body.String())
	}

	// The 500 points at the log line through the request id, and the cause is logged.
	rec := do(t, h, http.MethodGet, "/api/boom")
	id := rec.Header().Get("X-Request-ID")
	if e := decodeEnvelope(t, rec); id == "" || e.Details["request_id"] != id {
		t.Errorf("request_id in details = %v, header = %q; want them equal and set", e.Details["request_id"], id)
	}
	if !strings.Contains(logs.String(), "duplicate key") || !strings.Contains(logs.String(), id) {
		t.Errorf("the error and its request id are not in the log: %s", logs.String())
	}
}

// Covers: NFR-REL-01
func TestAPI_RecoversFromPanicWithGenericError(t *testing.T) {
	var logs bytes.Buffer
	h := testHandler(t, &logs, func(mux *http.ServeMux, _ *slog.Logger) {
		mux.HandleFunc("GET /api/panic", func(http.ResponseWriter, *http.Request) {
			panic("index out of range in segment compiler")
		})
	})

	rec := do(t, h, http.MethodGet, "/api/panic")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", rec.Code)
	}
	if e := decodeEnvelope(t, rec); e.Code != "internal" {
		t.Errorf("code %q, want internal", e.Code)
	}
	assertNoInternals(t, rec.Body.String())
	if strings.Contains(rec.Body.String(), "segment compiler") {
		t.Errorf("response leaks the panic value: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "segment compiler") || !strings.Contains(logs.String(), "goroutine") {
		t.Errorf("the panic value and stack are not logged: %s", logs.String())
	}

	// The handler keeps serving after a panic.
	if rec := do(t, h, http.MethodGet, "/healthz"); rec.Code != http.StatusOK {
		t.Errorf("after a panic, /healthz answered %d", rec.Code)
	}
}
