package sender_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// atMostPerWindow reports the largest number of times in any half-open window of
// length w; times are sorted.
func atMostPerWindow(times []time.Time, w time.Duration) int {
	most, j := 0, 0
	for i := range times {
		for times[i].Sub(times[j]) >= w {
			j++
		}
		most = max(most, i-j+1)
	}
	return most
}

// Covers: FR-SND-02
// On a fake clock, bursts of requests and a pause: no sliding second ever holds more
// than the rate.
func TestRateLimiter_NeverExceedsRatePerChannel(t *testing.T) {
	l := sender.NewLimiter(100)
	now := t0
	var (
		got      []time.Time
		pauseEnd time.Time
	)
	for i := range 1000 {
		// Requests come in bursts of 50 at the same instant, then time jumps.
		if i%50 == 0 {
			now = now.Add(137 * time.Millisecond)
		}
		if i == 400 {
			pauseEnd = now.Add(time.Second)
			l.Pause(pauseEnd)
		}
		at := l.Reserve(now)
		if at.Before(now) {
			t.Fatalf("reservation %d at %s is before its request at %s", i, at, now)
		}
		got = append(got, at)
	}
	if most := atMostPerWindow(got, time.Second); most > 100 {
		t.Fatalf("%d dispatches in one sliding second, want at most 100", most)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Sub(got[i-1]) < 10*time.Millisecond {
			t.Fatalf("dispatches %d and %d are %s apart, want at least 10ms", i-1, i, got[i].Sub(got[i-1]))
		}
	}
	// Nothing goes during the pause.
	for _, at := range got[400:] {
		if at.Before(pauseEnd) {
			t.Fatalf("a dispatch at %s is inside the pause", at)
		}
	}
	// A shorter pause never cuts a longer one.
	l.Pause(now.Add(5 * time.Second))
	l.Pause(now.Add(time.Second))
	if !l.PausedUntil().Equal(now.Add(5 * time.Second)) {
		t.Fatalf("pause = %s, want the longer one", l.PausedUntil())
	}
}

// Covers: FR-SND-06
func TestRetry_ClassifiesProviderResponses(t *testing.T) {
	for _, c := range []struct {
		a    provider.Answer
		want sender.Class
	}{
		{provider.Answer{Status: 200}, sender.Accepted},
		{provider.Answer{Status: 202}, sender.Accepted},
		{provider.Answer{Status: 400}, sender.Permanent},
		{provider.Answer{Status: 401}, sender.Permanent},
		{provider.Answer{Status: 404}, sender.Permanent},
		{provider.Answer{Status: 422}, sender.Permanent},
		{provider.Answer{Status: 302}, sender.Permanent},
		{provider.Answer{Status: 408}, sender.Retryable},
		{provider.Answer{Status: 429}, sender.RateLimited},
		{provider.Answer{Status: 500}, sender.Retryable},
		{provider.Answer{Status: 503}, sender.Retryable},
		// The request left and no answer came: the outcome is unknown.
		{provider.Answer{Err: context.DeadlineExceeded}, sender.Unknown},
		{provider.Answer{Err: errors.New("connection reset by peer")}, sender.Unknown},
		// The connection was never made: the message did not go.
		{provider.Answer{Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}, sender.Retryable},
	} {
		if got := sender.Classify(c.a); got != c.want {
			t.Errorf("Classify(%+v) = %s, want %s", c.a, got, c.want)
		}
	}
}

// Covers: FR-SND-06
// 1 s doubling to 30 s, with full jitter: every wait is from 0 to its bound, and the
// waits are spread over it.
func TestRetry_BackoffIsExponentialWithFullJitterCapped(t *testing.T) {
	ceiling := sender.Policy{Base: time.Second, Cap: 30 * time.Second, Jitter: func(m time.Duration) time.Duration { return m }}
	for n, want := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second, 4: 8 * time.Second,
		5: 16 * time.Second, 6: 30 * time.Second, 40: 30 * time.Second, 0: time.Second} {
		if got := ceiling.Backoff(n); got != want {
			t.Errorf("bound of retry %d = %s, want %s", n, got, want)
		}
	}
	p := sender.DefaultPolicy(42)
	var low, high int
	for range 1000 {
		d := p.Backoff(3)
		if d < 0 || d > 4*time.Second {
			t.Fatalf("backoff of retry 3 = %s, want 0 to 4s", d)
		}
		if d < time.Second {
			low++
		}
		if d > 3*time.Second {
			high++
		}
	}
	if low < 150 || high < 150 {
		t.Fatalf("jitter is not spread: %d under 1s, %d over 3s of 1000", low, high)
	}
	if p.MaxAttempts != 5 || p.MaxRateLimited != 20 {
		t.Fatalf("default caps = %d and %d, want 5 and 20", p.MaxAttempts, p.MaxRateLimited)
	}
}

func build(t *testing.T, channel string, r sender.Recipient) map[string]any {
	t.Helper()
	m, err := sender.Build(channel, sendtest.Copy, "Ab3dE9xQ", r, sendtest.Settings, identity)
	if err != nil || m.Problem != "" {
		t.Fatalf("Build: %v %q", err, m.Problem)
	}
	var got map[string]any
	if err := json.Unmarshal(m.Payload, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

var recipient = sender.Recipient{FirstName: "ayşe", Phone: "+905550000001", Email: "ayse@example.com", UnsubscribeToken: strings.Repeat("T", 22)}

// Covers: FR-SND-03
func TestProviderPayload_MarksLanguageTr(t *testing.T) {
	for _, ch := range []string{"sms", "email"} {
		if got := build(t, ch, recipient)["language"]; got != "tr" {
			t.Errorf("%s language = %v, want tr", ch, got)
		}
	}
}

// Covers: FR-SND-03, FR-CNT-15
func TestProviderPayload_EmailCarriesOneClickUnsubscribeHeaders(t *testing.T) {
	headers, _ := build(t, "email", recipient)["headers"].(map[string]any)
	link := "http://localhost:8080/api/unsubscribe/" + recipient.UnsubscribeToken
	if headers["List-Unsubscribe"] != "<"+link+">" || headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("headers = %v", headers)
	}
	if text, _ := build(t, "email", recipient)["text"].(string); !strings.Contains(text, link) {
		t.Fatal("the body's footer does not carry the same unsubscribe link")
	}
}

// Covers: FR-SND-03
// The SMS names the sender ID, never the sender's name (D-25), and carries the copy as
// rendered for the recipient, with the footer and the campaign's own short link.
func TestProviderPayload_SMSCarriesTheSenderID(t *testing.T) {
	got := build(t, "sms", recipient)
	if got["from"] != "ORNEKMAGAZA" || got["to"] != recipient.Phone {
		t.Fatalf("from %v to %v", got["from"], got["to"])
	}
	want := "Ayşe, sepetin seni bekliyor. Hemen al: http://localhost:8080/r/Ab3dE9xQ\nRET:ORNEK->0000 MERSIS:0000000000000000"
	if got["text"] != want {
		t.Fatalf("text = %q, want %q", got["text"], want)
	}
}

// Covers: FR-SND-03
func TestProviderPayload_EmailIsFromTheSenderNameAndAddress(t *testing.T) {
	got := build(t, "email", recipient)
	from, _ := got["from"].(map[string]any)
	if from["name"] != "Örnek Mağaza" || from["email"] != "bilgi@shop.example.com" || got["to"] != recipient.Email {
		t.Fatalf("from %v to %v", from, got["to"])
	}
	if got["subject"] != "Ayşe, sepetin seni bekliyor" {
		t.Fatalf("subject = %v", got["subject"])
	}
}

// Covers: FR-SND-05
// A render over a limit is a problem, never a cut message.
func TestBuild_RenderOverLimitIsAProblemNotACut(t *testing.T) {
	long := sender.Recipient{FirstName: strings.Repeat("Çiğdem", 15), Phone: "+905550000001", Email: "a@example.com", UnsubscribeToken: strings.Repeat("T", 22)}
	for _, ch := range []string{"sms", "email"} {
		m, err := sender.Build(ch, sendtest.Copy, "Ab3dE9xQ", long, sendtest.Settings, identity)
		if err != nil || m.Problem == "" || m.Payload != nil {
			t.Errorf("%s with a 90-letter name: %+v %v, want a problem and no payload", ch, m, err)
		}
	}
}
