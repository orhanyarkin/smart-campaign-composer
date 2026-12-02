package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// recordingMux registers routes on a real ServeMux and keeps every pattern.
type recordingMux struct {
	*http.ServeMux
	patterns []string
}

func (m *recordingMux) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, h)
}

func (m *recordingMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, h)
}

// Covers: NFR-OPS-06
// The routes come from the api's own wiring, not from a list kept by hand, so a route
// added to the code without the document, or the other way round, fails here.
func TestOpenAPI_DocumentListsExactlyTheRoutesTheAPIServes(t *testing.T) {
	mux := &recordingMux{ServeMux: http.NewServeMux()}
	cfg := config.Config{AppEnv: config.EnvTest, LLMProvider: config.LLMMock}
	if err := register(mux, obs.NewMetrics(), cfg, slog.New(slog.DiscardHandler), nil, nil, clock.NewFake(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))); err != nil {
		t.Fatalf("register: %v", err)
	}
	documented, err := openapitest.Operations()
	if err != nil {
		t.Fatal(err)
	}
	served := slices.Sorted(slices.Values(mux.patterns))
	if len(served) == 0 {
		t.Fatal("the api registered no route, so nothing was compared")
	}
	for _, p := range served {
		if !slices.Contains(documented, p) {
			t.Errorf("the api serves %q, which backend/api/openapi.yaml does not describe", p)
		}
	}
	for _, p := range documented {
		if !slices.Contains(served, p) {
			t.Errorf("backend/api/openapi.yaml describes %q, which the api does not serve", p)
		}
	}
}

// cancelOn records an answer and cancels its request once the body holds text, as a
// page that closes after what it waited for.
type cancelOn struct {
	*httptest.ResponseRecorder
	text   string
	cancel context.CancelFunc
}

func (w *cancelOn) Write(b []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(b)
	if strings.Contains(w.Body.String(), w.text) {
		w.cancel()
	}
	return n, err
}

// Covers: NFR-OPS-06
// One campaign from brief to unsubscribe through the api's real wiring, on the demo LLM:
// every operation of the document is called at least once, and every answer is checked
// against it by mustHandler.
func TestOpenAPI_EveryOperationAnswersAsDocumented(t *testing.T) {
	pool, settings := pgtest.NewEmptyDatabase(t)
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	if _, err := seed.Load(t.Context(), pool, 1, now); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// The configuration as the process loads it, on this test's database and, whatever
	// the environment says, the demo LLM (NFR-TST-01).
	pinned := map[string]string{"POSTGRES_DB": settings.Database, "LLM_PROVIDER": string(config.LLMMock)}
	cfg, err := config.Load(func(k string) (string, bool) {
		if v, ok := pinned[k]; ok {
			return v, true
		}
		return os.LookupEnv(k)
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	h := mustHandler(t, cfg, slog.New(slog.DiscardHandler), pool, ms, clock.NewFake(now))

	seen := map[string]bool{}
	serve := func(w http.ResponseWriter, rec *httptest.ResponseRecorder, req *http.Request, want int) {
		t.Helper()
		op, err := openapitest.Operation(req)
		if err != nil {
			t.Fatal(err)
		}
		seen[op] = true
		h.ServeHTTP(w, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", req.Method, req.URL.Path, rec.Code, want, rec.Body)
		}
		// The document says every answer carries one.
		if rec.Header().Get("X-Request-ID") == "" {
			t.Errorf("%s %s answered without X-Request-ID", req.Method, req.URL.Path)
		}
	}
	call := func(method, target, contentType, body string, want int, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		serve(rec, rec, req, want)
		return rec
	}
	get := func(target string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return call(http.MethodGet, target, "", "", want)
	}
	const jsonType = "application/json"
	brief := `{"brief":"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder."}`

	for _, p := range []string{"/healthz", "/readyz", "/api/status", "/metrics", "/api/segment/catalog"} {
		get(p, http.StatusOK)
	}
	var c struct {
		ID string `json:"id"`
	}
	decodeInto(t, call(http.MethodPost, "/api/campaigns", jsonType, brief, http.StatusCreated, "Idempotency-Key", "walk-1"), &c)
	base := "/api/campaigns/" + c.ID
	get(base, http.StatusOK)
	call(http.MethodPut, base+"/brief", jsonType, brief, http.StatusOK)
	call(http.MethodPost, base+"/audience", "", "", http.StatusOK)
	var preview struct {
		Blocked bool `json:"blocked"`
		Counts  struct {
			SMS   int `json:"sms"`
			Email int `json:"email"`
		} `json:"counts"`
	}
	decodeInto(t, get(base+"/audience", http.StatusOK), &preview)
	if preview.Blocked || preview.Counts.SMS == 0 || preview.Counts.Email == 0 {
		t.Fatalf("the demo audience is blocked or empty in a channel: %+v", preview)
	}
	if body := call(http.MethodPost, base+"/content/generate", "", "", http.StatusOK).Body.String(); !strings.Contains(body, "event: validated") {
		t.Fatalf("the content stream did not end validated: %s", body)
	}
	var view struct {
		Content     json.RawMessage `json:"content"`
		ContentHash string          `json:"content_hash"`
	}
	decodeInto(t, get(base+"/content", http.StatusOK), &view)
	edit, _ := json.Marshal(map[string]any{"base_content_hash": view.ContentHash, "content": view.Content})
	call(http.MethodPut, base+"/content", jsonType, string(edit), http.StatusOK)
	// A scheduled send (B-1): an hour after the test's 15:00 in Istanbul, so the walk can
	// cancel it at its end and every answer carries a send time.
	approve, _ := json.Marshal(map[string]any{
		"content_hash":   view.ContentHash,
		"channels":       []string{"sms", "email"},
		"preview_counts": map[string]int{"sms": preview.Counts.SMS, "email": preview.Counts.Email},
		"send_at":        "2026-12-02T16:00",
	})
	call(http.MethodPost, base+"/approve", jsonType, string(approve), http.StatusOK)
	get(base+"/approval", http.StatusOK)
	get(base+"/stats", http.StatusOK)
	// The stream stays open until the send completes, which needs the worker: the test
	// closes it once the first event arrived, as a page that goes away does.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := &cancelOn{ResponseRecorder: httptest.NewRecorder(), text: "event: stats", cancel: cancel}
	serve(events, events.ResponseRecorder, httptest.NewRequestWithContext(ctx, http.MethodGet, base+"/events", nil), http.StatusOK)
	if !strings.Contains(events.Body.String(), "event: stats") {
		t.Fatalf("the event stream sent no stats event: %s", events.Body)
	}

	var code, token string
	if err := pool.QueryRow(t.Context(), "SELECT short_code FROM campaigns WHERE id = $1::uuid", c.ID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(),
		"SELECT unsubscribe_token FROM deliveries WHERE campaign_id = $1::uuid AND channel = 'email' ORDER BY id LIMIT 1", c.ID).Scan(&token); err != nil {
		t.Fatal(err)
	}
	get("/r/"+code, http.StatusFound)
	get("/api/unsubscribe/"+token, http.StatusOK)
	call(http.MethodPost, "/api/unsubscribe/"+token, "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click", http.StatusOK)
	call(http.MethodPost, base+"/cancel", "", "", http.StatusOK)
	get(base+"/stats", http.StatusOK)

	documented, err := openapitest.Operations()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range documented {
		if !seen[op] {
			t.Errorf("the walk never called %s", op)
		}
	}
}

func decodeInto(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body, err)
	}
}
