package mockprovider_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/mockprovider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
)

var start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// mock is a mock provider on a fake clock, served without a network.
type mock struct {
	t   *testing.T
	s   *mockprovider.Server
	mux *http.ServeMux
	clk *clock.Fake
}

func newMock(t *testing.T, p mockprovider.Profile) *mock {
	t.Helper()
	clk := clock.NewFake(start)
	s := mockprovider.New(p, clk)
	mux := http.NewServeMux()
	s.Register(mux)
	return &mock{t: t, s: s, mux: mux, clk: clk}
}

func smsBody(to, text string) string {
	b, _ := json.Marshal(provider.SMS{To: to, From: "ORNEKMAGAZA", Text: text, Language: "tr"})
	return string(b)
}

// send posts an SMS with key and body.
func (m *mock) send(key, body string) *httptest.ResponseRecorder {
	m.t.Helper()
	req := httptest.NewRequestWithContext(m.t.Context(), http.MethodPost, provider.PathSMS, strings.NewReader(body))
	req.Header.Set(provider.HeaderIdempotencyKey, key)
	rec := httptest.NewRecorder()
	m.mux.ServeHTTP(rec, req)
	return rec
}

func (m *mock) count(key string) int {
	m.t.Helper()
	rec := httptest.NewRecorder()
	m.mux.ServeHTTP(rec, httptest.NewRequestWithContext(m.t.Context(), http.MethodGet, provider.PathDeliveries+key, nil))
	var got struct {
		Deliveries int `json:"deliveries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		m.t.Fatalf("count: %d %s", rec.Code, rec.Body)
	}
	return got.Deliveries
}

// noLimit is a profile whose bucket never runs dry in these tests.
func noLimit(p mockprovider.Profile) mockprovider.Profile {
	p.RatePerChannel, p.Burst = 1_000_000, 1_000_000
	return p
}

// Covers: FR-MCK-01
// The same seed gives the same answer to each request, and the order in which requests
// arrive changes none of them.
func TestMockProvider_SameSeedSameResponseSequence(t *testing.T) {
	p := noLimit(mockprovider.Off)
	p.Seed, p.Rate5xx, p.Rate429, p.Rate400 = 42, 0.3, 0.2, 0.1
	answers := func(order []int) map[int]int {
		m := newMock(t, p)
		out := map[int]int{}
		for _, i := range order {
			out[i] = m.send(fmt.Sprintf("key-%d", i), smsBody(fmt.Sprintf("+90555%07d", i), "Merhaba")).Code
		}
		return out
	}
	forward, backward := make([]int, 200), make([]int, 200)
	for i := range 200 {
		forward[i], backward[i] = i, 199-i
	}
	first, second, reversed := answers(forward), answers(forward), answers(backward)
	kinds := map[int]int{}
	for i := range 200 {
		if first[i] != second[i] || first[i] != reversed[i] {
			t.Fatalf("request %d: %d, then %d, then %d in reverse order", i, first[i], second[i], reversed[i])
		}
		kinds[first[i]]++
	}
	for _, status := range []int{http.StatusAccepted, http.StatusServiceUnavailable, http.StatusTooManyRequests, http.StatusBadRequest} {
		if kinds[status] == 0 {
			t.Errorf("no %d among 200 answers: %v", status, kinds)
		}
	}
	other := p
	other.Seed = 43
	m := newMock(t, other)
	same := 0
	for i := range 200 {
		if m.send(fmt.Sprintf("key-%d", i), smsBody(fmt.Sprintf("+90555%07d", i), "Merhaba")).Code == first[i] {
			same++
		}
	}
	if same == 200 {
		t.Fatal("another seed gave the same 200 answers")
	}
}

// Covers: FR-MCK-01
func TestMockProvider_Returns429WithRetryAfter(t *testing.T) {
	p := noLimit(mockprovider.Off)
	p.Rate429, p.RetryAfter = 1, time.Second
	rec := newMock(t, p).send("k", smsBody("+905550000001", "Merhaba"))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1" {
		t.Fatalf("answer = %d, Retry-After %q; want 429 with Retry-After 1", rec.Code, rec.Header().Get("Retry-After"))
	}
	if r := rec.Header().Get(provider.HeaderMockReason); r != provider.ReasonInjected {
		t.Fatalf("reason = %q, want %q: this 429 comes from the failure profile", r, provider.ReasonInjected)
	}
}

// Covers: FR-MCK-01
// The same address is refused every time, whatever the key; another address is not.
func TestMockProvider_Permanent400IsDeterministicPerRecipient(t *testing.T) {
	p := noLimit(mockprovider.Off)
	p.Rate400 = 0.5
	m := newMock(t, p)
	refused := 0
	for user := range 40 {
		to := fmt.Sprintf("+90555%07d", user)
		want := m.send(fmt.Sprintf("campaign-a-%d", user), smsBody(to, "Merhaba")).Code
		for campaign := range 3 {
			if got := m.send(fmt.Sprintf("campaign-%d-%d", campaign, user), smsBody(to, "Başka bir mesaj")).Code; got != want {
				t.Fatalf("recipient %d: %d, then %d for another campaign", user, want, got)
			}
		}
		if want == http.StatusBadRequest {
			refused++
		}
	}
	if refused == 0 || refused == 40 {
		t.Fatalf("%d of 40 recipients refused at a rate of 0.5", refused)
	}
}

// Covers: FR-MCK-02
// 150 requests in one second get 429s with Retry-After 1, marked as the rate limit's.
func TestMockProvider_Returns429AboveRatePerChannel(t *testing.T) {
	m := newMock(t, mockprovider.Off)
	accepted, limited := 0, 0
	for i := range 150 {
		rec := m.send(fmt.Sprintf("k%d", i), smsBody(fmt.Sprintf("+90555%07d", i), "Merhaba"))
		switch rec.Code {
		case http.StatusAccepted:
			accepted++
		case http.StatusTooManyRequests:
			limited++
			if rec.Header().Get("Retry-After") != "1" || rec.Header().Get(provider.HeaderMockReason) != provider.ReasonRateLimit {
				t.Fatalf("rate-limit 429 headers: %v", rec.Header())
			}
		default:
			t.Fatalf("request %d: %d", i, rec.Code)
		}
		m.clk.Advance(time.Second / 150)
	}
	if limited == 0 || accepted > 100+10 {
		t.Fatalf("at 150/s: %d accepted, %d limited; want some 429s and at most 110 accepted", accepted, limited)
	}
	// The other channel has a bucket of its own.
	email, _ := json.Marshal(provider.Email{To: "a@example.com", From: provider.Address{Name: "Örnek", Email: "bilgi@shop.example.com"}, Subject: "Konu", Text: "Metin", Language: "tr"})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, provider.PathEmail, strings.NewReader(string(email)))
	req.Header.Set(provider.HeaderIdempotencyKey, "email-1")
	rec := httptest.NewRecorder()
	m.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("email after the SMS limit: %d, want 202", rec.Code)
	}
}

// Covers: FR-MCK-02
// At exactly 100 a second, arrivals that bunch up by a few milliseconds still pass: the
// burst of 10 absorbs them.
func TestMockProvider_ToleratesSmallArrivalJitterAtRate(t *testing.T) {
	m := newMock(t, mockprovider.Off)
	at := start
	for i := range 300 {
		// Every slot is 10 ms after the last; every fifth arrives 8 ms late, so the next
		// comes 2 ms after it.
		slot := start.Add(time.Duration(i) * 10 * time.Millisecond)
		arrival := slot
		if i%5 == 0 {
			arrival = slot.Add(8 * time.Millisecond)
		}
		m.clk.Advance(arrival.Sub(at))
		at = arrival
		if rec := m.send(fmt.Sprintf("k%d", i), smsBody(fmt.Sprintf("+90555%07d", i), "Merhaba")); rec.Code != http.StatusAccepted {
			t.Fatalf("request %d at 100/s with jitter: %d", i, rec.Code)
		}
	}
}

// Covers: FR-MCK-03
func TestMockProvider_SameKeySamePayloadReturnsOriginalResult(t *testing.T) {
	m := newMock(t, noLimit(mockprovider.Off))
	body := smsBody("+905550000001", "Merhaba")
	first := m.send("k", body)
	second := m.send("k", body)
	if first.Code != http.StatusAccepted || second.Code != http.StatusAccepted || first.Body.String() != second.Body.String() {
		t.Fatalf("first %d %s, repeat %d %s; want the same 202", first.Code, first.Body, second.Code, second.Body)
	}
	// The same message encoded another way is the same message.
	reordered := `{"text":"Merhaba","language":"tr","from":"ORNEKMAGAZA","to":"+905550000001"}`
	if rec := m.send("k", reordered); rec.Code != http.StatusAccepted {
		t.Fatalf("the same message with its fields reordered: %d", rec.Code)
	}
	if n := m.count("k"); n != 1 {
		t.Fatalf("deliveries for the key = %d, want 1", n)
	}
}

// Covers: FR-MCK-03
func TestMockProvider_SameKeyDifferentPayloadReturns422(t *testing.T) {
	m := newMock(t, noLimit(mockprovider.Off))
	if rec := m.send("k", smsBody("+905550000001", "Merhaba")); rec.Code != http.StatusAccepted {
		t.Fatalf("first: %d", rec.Code)
	}
	if rec := m.send("k", smsBody("+905550000001", "Merhaba!")); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("the same key with another text: %d, want 422", rec.Code)
	}
	// A key whose first try failed keeps its first message too.
	p := noLimit(mockprovider.Off)
	p.Rate5xx = 1
	failing := newMock(t, p)
	if rec := failing.send("k", smsBody("+905550000001", "Merhaba")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("first: %d", rec.Code)
	}
	if rec := failing.send("k", smsBody("+905550000001", "Başka")); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a retry with another text: %d, want 422", rec.Code)
	}
}

// Covers: FR-MCK-04
func TestMockProvider_ScriptedResponsesOverrideRates(t *testing.T) {
	p := noLimit(mockprovider.Off)
	p.Rate5xx, p.ControlEnabled = 1, true
	m := newMock(t, p)
	script := `{"responses":[{"status":202},{"status":429,"retry_after_seconds":2},{"status":400}]}`
	rec := httptest.NewRecorder()
	m.mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/control/script", strings.NewReader(script)))
	if rec.Code != http.StatusOK {
		t.Fatalf("script: %d %s", rec.Code, rec.Body)
	}
	want := []int{http.StatusAccepted, http.StatusTooManyRequests, http.StatusBadRequest, http.StatusServiceUnavailable}
	for i, status := range want {
		got := m.send(fmt.Sprintf("k%d", i), smsBody(fmt.Sprintf("+90555%07d", i), "Merhaba"))
		if got.Code != status {
			t.Fatalf("request %d: %d, want %d", i, got.Code, status)
		}
		if status == http.StatusTooManyRequests && got.Header().Get("Retry-After") != "2" {
			t.Fatalf("scripted 429 Retry-After = %q, want 2", got.Header().Get("Retry-After"))
		}
	}
}

// Covers: FR-MCK-04
func TestMockProvider_ControlEndpointDisabledByDefault(t *testing.T) {
	m := newMock(t, mockprovider.Off)
	rec := httptest.NewRecorder()
	m.mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/control/script", strings.NewReader(`{"responses":[{"status":500}]}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("control endpoint without MOCK_CONTROL_ENABLED: %d, want 404", rec.Code)
	}
}

// Covers: FR-MCK-05
func TestMockProvider_ReportsDeliveryCountPerKey(t *testing.T) {
	p := noLimit(mockprovider.Off)
	p.ControlEnabled = true
	m := newMock(t, p)
	if n := m.count("k"); n != 0 {
		t.Fatalf("before any request: %d", n)
	}
	m.s.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	body := smsBody("+905550000001", "Merhaba")
	m.send("k", body)
	if n := m.count("k"); n != 0 {
		t.Fatalf("after a 503: %d, want 0", n)
	}
	m.send("k", body)
	m.send("k", body)
	if n := m.count("k"); n != 1 {
		t.Fatalf("after an acceptance and a repeat: %d, want 1", n)
	}
}

// Covers: FR-MCK-03
// Accept-then-drop: the message is delivered, the connection closes without an answer,
// and the retry with the same key gets the original result.
func TestMockProvider_DropAcceptsThenClosesWithoutAnswer(t *testing.T) {
	p := noLimit(mockprovider.Off)
	m := newMock(t, p)
	m.s.Script(mockprovider.Scripted{Drop: true})
	srv := httptest.NewServer(m.mux)
	defer srv.Close()
	client := provider.NewHTTP(srv.URL, 2*time.Second, 2, m.clk)
	body := []byte(smsBody("+905550000001", "Merhaba"))
	if a := client.Send(t.Context(), "sms", "k", body); a.Err == nil {
		t.Fatalf("a dropped answer arrived: %+v", a)
	}
	if a := client.Send(t.Context(), "sms", "k", body); a.Status != http.StatusAccepted || a.MessageID == "" {
		t.Fatalf("retry after the drop: %+v, want the original 202", a)
	}
	if n := m.s.Deliveries(); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// Covers: FR-SND-03, FR-SND-06
// A dropped answer on a connection that served a request before reaches the sender as an
// unknown outcome: the HTTP client does not send the request again on its own, even
// though it carries an Idempotency-Key, so every resend is the sender's, counted,
// backed off and rate-limited (the slice-reviewer's finding 3, 08-send).
func TestProvider_DroppedAnswerOnAWarmConnectionIsNotResentByTheClient(t *testing.T) {
	p := noLimit(mockprovider.Off)
	m := newMock(t, p)
	srv := httptest.NewServer(m.mux)
	defer srv.Close()
	client := provider.NewHTTP(srv.URL, 2*time.Second, 2, m.clk)
	if a := client.Send(t.Context(), "sms", "warm", []byte(smsBody("+905550000001", "Merhaba"))); a.Status != http.StatusAccepted {
		t.Fatalf("warming request: %+v", a)
	}
	m.s.Script(mockprovider.Scripted{Drop: true})
	a := client.Send(t.Context(), "sms", "dropped", []byte(smsBody("+905550000002", "Merhaba")))
	if a.Err == nil {
		t.Fatalf("the dropped answer came back as %+v; the client resent the request by itself", a)
	}
	if n := m.s.Requests("dropped"); n != 1 {
		t.Fatalf("the provider got %d requests for the dropped key, want 1", n)
	}
}
