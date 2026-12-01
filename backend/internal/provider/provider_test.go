package provider_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
)

// Covers: FR-SND-06, NFR-REL-01
// A server that takes the connection and never answers: the call ends as a timeout at
// the provider timeout (A-19), which the sender then retries.
func TestProvider_CallToStalledServerTimesOut(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c) // held open, never read, never answered
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})

	const timeout = 300 * time.Millisecond
	client := provider.NewHTTP("http://"+ln.Addr().String(), timeout, 4, clock.System{})
	began := time.Now() //nolint:forbidigo // measures the real wait of a real call
	a := client.Send(t.Context(), "sms", "key", []byte(`{}`))
	took := time.Since(began) //nolint:forbidigo // as above
	if a.Err == nil || !provider.IsTimeout(a.Err) {
		t.Fatalf("answer = %+v, want a timeout error", a)
	}
	if a.Status != 0 {
		t.Fatalf("status = %d, want none", a.Status)
	}
	if took < timeout || took > 3*timeout {
		t.Fatalf("the call took %s, want about %s", took, timeout)
	}
}

// Covers: FR-SND-06
// The adapter reports the status, Retry-After and the message id, and follows no
// redirect.
func TestProvider_ReportsStatusRetryAfterAndMessageID(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(provider.HeaderIdempotencyKey) != "the-key" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case provider.PathSMS:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"msg_1","status":"accepted"}`))
		case provider.PathEmail:
			w.Header().Set("Retry-After", clk.Now().Add(3*time.Second).Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}
	}))
	defer srv.Close()
	client := provider.NewHTTP(srv.URL, time.Second, 2, clk)

	if a := client.Send(t.Context(), "sms", "the-key", []byte(`{}`)); a.Status != http.StatusAccepted || a.MessageID != "msg_1" || a.Err != nil {
		t.Fatalf("sms: %+v", a)
	}
	if a := client.Send(t.Context(), "email", "the-key", []byte(`{}`)); a.Status != http.StatusTooManyRequests || a.RetryAfter != 3*time.Second {
		t.Fatalf("email: %+v, want 429 with Retry-After 3s from the date", a)
	}
	client.BaseURL = srv.URL + "/other"
	if a := client.Send(t.Context(), "sms", "the-key", []byte(`{}`)); a.Status != http.StatusFound {
		t.Fatalf("redirect: %+v, want the 302 itself", a)
	}
}
