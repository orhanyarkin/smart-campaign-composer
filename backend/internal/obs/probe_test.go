package obs_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
)

// Covers: FR-OBS-03
func TestProbe_PassesOnlyOn200(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	if err := obs.Probe(t.Context(), srv.URL); err != nil {
		t.Errorf("Probe on 200 = %v, want nil", err)
	}
	status = http.StatusServiceUnavailable
	if err := obs.Probe(t.Context(), srv.URL); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("Probe on 503 = %v, want an error naming 503", err)
	}
	srv.Close()
	if err := obs.Probe(t.Context(), srv.URL); err == nil {
		t.Error("Probe on a closed server succeeded")
	}

	for addr, want := range map[string]string{
		":8081":          "http://127.0.0.1:8081/readyz",
		"0.0.0.0:8082":   "http://127.0.0.1:8082/readyz",
		"localhost:8090": "http://localhost:8090/readyz",
	} {
		if got, err := obs.LocalURL(addr, "/readyz"); err != nil || got != want {
			t.Errorf("LocalURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
}
