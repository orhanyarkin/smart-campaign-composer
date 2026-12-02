package sender_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/mockprovider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
)

// hookQueue is the real queue with a test's hooks around some of its calls.
type hookQueue struct {
	queue.Queue
	afterClaim func([]queue.Job)
	accept     func(ctx context.Context, job queue.Job, id string) error
}

func (h *hookQueue) Claim(ctx context.Context, channel string, n int) ([]queue.Job, error) {
	jobs, err := h.Queue.Claim(ctx, channel, n)
	if err == nil && len(jobs) > 0 && h.afterClaim != nil {
		h.afterClaim(jobs)
	}
	return jobs, err
}

func (h *hookQueue) Accept(ctx context.Context, job queue.Job, id string) error {
	if h.accept != nil {
		return h.accept(ctx, job, id)
	}
	return h.Queue.Accept(ctx, job, id)
}

// answerFirst answers the first call of channel with a, and sends every other call on.
func answerFirst(next provider.Client, channel string, a provider.Answer) provider.Client {
	var done atomic.Bool
	return providerFunc(func(ctx context.Context, ch, key string, payload []byte) provider.Answer {
		if ch == channel && done.CompareAndSwap(false, true) {
			return a
		}
		return next.Send(ctx, ch, key, payload)
	})
}

// refuse answers 400 to the calls with key, and sends every other call on.
func refuse(next provider.Client, key string) provider.Client {
	return providerFunc(func(ctx context.Context, ch, k string, payload []byte) provider.Answer {
		if k == key {
			return provider.Answer{Status: http.StatusBadRequest}
		}
		return next.Send(ctx, ch, k, payload)
	})
}

// payload is the stored request body of one delivery.
func (r *rig) payload(campaignID string, user int64, channel string) string {
	r.t.Helper()
	var p *string
	if err := r.pool.QueryRow(context.Background(), "SELECT payload::text FROM deliveries WHERE campaign_id = $1::uuid AND user_id = $2 AND channel = $3",
		campaignID, user, channel).Scan(&p); err != nil {
		r.t.Fatal(err)
	}
	if p == nil {
		return ""
	}
	return *p
}

func (r *rig) attempts(campaignID string, user int64, channel string) (attempts, rateLimited int, lastError string) {
	r.t.Helper()
	var le *string
	if err := r.pool.QueryRow(context.Background(), "SELECT attempts, rate_limited, last_error FROM deliveries WHERE campaign_id = $1::uuid AND user_id = $2 AND channel = $3",
		campaignID, user, channel).Scan(&attempts, &rateLimited, &le); err != nil {
		r.t.Fatal(err)
	}
	if le != nil {
		lastError = *le
	}
	return attempts, rateLimited, lastError
}

// slowRetry makes the first retry wait exactly d, so a test can act between attempts.
func slowRetry(s *sender.Sender, d time.Duration) {
	s.Policy.Base, s.Policy.Cap = d, d
	s.Policy.Jitter = func(m time.Duration) time.Duration { return m }
}

// fullResult is one run of 1,000 messages per channel with failures off (FR-SND-02).
type fullResult struct {
	dispatch    map[string][]time.Time
	rateLimited int
	accepted    map[string]int
	lastAccept  map[string]time.Time
}

var full struct {
	once sync.Once
	res  *fullResult
}

// fullRun sends 1,000 SMS and 1,000 emails once for the tests of FR-SND-02, with the
// mock's delays on and its failures off.
func fullRun(t *testing.T) *fullResult {
	t.Helper()
	full.once.Do(func() {
		p := mockprovider.Off
		p.LatencyMin, p.LatencyMax = 50*time.Millisecond, 300*time.Millisecond
		r := newRig(t, rigOptions{profile: p})
		id := r.approve(sendtest.Copy, 1000, "sms", "email")
		stop := r.start(r.sender())
		r.waitCompleted(id, 90*time.Second)
		stop()
		res := &fullResult{dispatch: map[string][]time.Time{}, accepted: map[string]int{}, lastAccept: map[string]time.Time{}, rateLimited: r.mock.RateLimited()}
		for _, ch := range sender.Channels {
			res.dispatch[ch] = r.dispatchLog(ch)
			var last time.Time
			var n int
			if err := r.pool.QueryRow(context.Background(), "SELECT count(*), max(accepted_at) FROM deliveries WHERE channel = $1 AND status = 'accepted'", ch).Scan(&n, &last); err != nil {
				t.Fatal(err)
			}
			res.accepted[ch], res.lastAccept[ch] = n, last
		}
		full.res = res
	})
	if full.res == nil {
		t.Fatal("the shared run of 1,000 messages per channel failed in an earlier test")
	}
	return full.res
}

// Covers: FR-SND-02
func TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond(t *testing.T) {
	res := fullRun(t)
	for _, ch := range sender.Channels {
		log := res.dispatch[ch]
		if len(log) != 1000 {
			t.Fatalf("%s dispatched %d, want 1000", ch, len(log))
		}
		if most := atMostPerWindow(log, time.Second); most > 100 {
			t.Fatalf("%s: %d dispatches in one sliding second, want at most 100", ch, most)
		}
	}
}

// Covers: FR-SND-02
// The two channels ran at the same time and each at its own full rate: the limit is per
// channel, not shared.
func TestSend_ChannelsAreLimitedIndependently(t *testing.T) {
	res := fullRun(t)
	sms, email := res.dispatch["sms"], res.dispatch["email"]
	from := sms[0]
	if email[0].After(from) {
		from = email[0]
	}
	in := func(log []time.Time) int {
		n := 0
		for _, at := range log {
			if !at.Before(from.Add(time.Second)) && at.Before(from.Add(6*time.Second)) {
				n++
			}
		}
		return n
	}
	// Five seconds in the middle of both sends: 100 a second each, 1,000 together.
	if s, e := in(sms), in(email); s < 450 || e < 450 {
		t.Fatalf("in the same 5 seconds SMS sent %d and email %d; each should be near 500", s, e)
	}
}

// Covers: FR-SND-02
// The mock's own limit never fired, and each channel kept at least 90 a second from its
// first dispatch to its last acceptance.
func TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures(t *testing.T) {
	res := fullRun(t)
	if res.rateLimited != 0 {
		t.Fatalf("the mock's rate limit answered 429 %d times, want 0", res.rateLimited)
	}
	for _, ch := range sender.Channels {
		if res.accepted[ch] != 1000 {
			t.Fatalf("%s accepted %d, want 1000", ch, res.accepted[ch])
		}
		took := res.lastAccept[ch].Sub(res.dispatch[ch][0]).Seconds()
		t.Logf("%s: 1000 accepted in %.2fs, %.1f a second; the mock's rate-limit 429s: %d", ch, took, 1000/took, res.rateLimited)
		if rate := 1000 / took; rate < 90 {
			t.Fatalf("%s: 1000 in %.1fs, %.1f a second; want at least 90", ch, took, rate)
		}
	}
}

// Covers: FR-SND-03
func TestIdempotencyKey_StableForSameCampaignUserChannel(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 3, "sms", "email")
	for user := int64(1); user <= 3; user++ {
		for _, ch := range sender.Channels {
			var got string
			if err := r.pool.QueryRow(context.Background(), "SELECT idempotency_key FROM deliveries WHERE campaign_id = $1::uuid AND user_id = $2 AND channel = $3",
				id, user, ch).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != key(id, user, ch) {
				t.Fatalf("user %d %s: key %s, want sha256(campaign|user|channel)", user, ch, got)
			}
		}
	}
	// Every claim of the same delivery carries the same key.
	first, err := r.q.Claim(t.Context(), "sms", 1)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	if err := r.q.Retry(t.Context(), first[0], r.clk.Now().Add(-time.Second), "test", false, false); err != nil {
		t.Fatal(err)
	}
	again, err := r.q.Claim(t.Context(), "sms", 1)
	if err != nil || len(again) != 1 || again[0].ID != first[0].ID || again[0].Key != first[0].Key {
		t.Fatalf("second claim %+v, first %+v", again, first)
	}
}

// Covers: FR-SND-03
// The retry sends the payload stored at the first attempt with the same key, even
// though the recipient's name changed in between; the mock sees no other message.
func TestSend_RetryReusesKeyAndPayload(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	s := r.sender()
	slowRetry(s, 700*time.Millisecond)
	r.start(s)
	r.waitFor("the first attempt to fail", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 1") == 1
	})
	first := r.payload(id, 1, "sms")
	r.exec("UPDATE users SET first_name = 'Zeynep' WHERE id = 1")
	r.waitCompleted(id, 10*time.Second)

	k := key(id, 1, "sms")
	if got := r.payload(id, 1, "sms"); got != first || !strings.Contains(got, "Ayşe") {
		t.Fatalf("payload after the retry = %s, want the first one %s", got, first)
	}
	if r.status(id, 1, "sms") != "accepted" || r.mock.Requests(k) != 2 || !r.mock.Accepted(k) {
		t.Fatalf("status %s, %d requests with the key; want accepted after 2", r.status(id, 1, "sms"), r.mock.Requests(k))
	}
}

// Covers: FR-SND-03
// The provider accepts and the answer is lost: the retry gets the original result, and
// the message is delivered once.
func TestSend_AcceptThenDropDoesNotDeliverTwice(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	r.mock.Script(mockprovider.Scripted{Drop: true})
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	k := key(id, 1, "sms")
	attempts, _, _ := r.attempts(id, 1, "sms")
	if r.status(id, 1, "sms") != "accepted" || attempts != 2 || r.mock.Requests(k) != 2 {
		t.Fatalf("status %s after %d attempts and %d requests; want accepted after 2", r.status(id, 1, "sms"), attempts, r.mock.Requests(k))
	}
	// The provider's own count of deliveries for the key (FR-MCK-05).
	if n := r.deliveryCount(k); n != 1 {
		t.Fatalf("the provider delivered the key %d times, want 1", n)
	}
}

// deliveryCount asks the mock provider, over its API, how many times the key was
// delivered (FR-MCK-05).
func (r *rig) deliveryCount(k string) int {
	r.t.Helper()
	resp, err := http.Get(r.srv.URL + provider.PathDeliveries + k) //nolint:noctx // a test's one request
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var got struct {
		Deliveries int `json:"deliveries"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		r.t.Fatal(err)
	}
	return got.Deliveries
}

// Covers: FR-SND-04
func TestSend_ConsentRevokedAfterApprovalIsSkippedNoConsent(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 2, "sms", "email")
	r.exec("UPDATE users SET sms_consent = false WHERE id = 1")
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	if got := r.status(id, 1, "sms"); got != queue.StatusSkippedNoConsent {
		t.Fatalf("user 1 SMS = %s, want skipped_no_consent", got)
	}
	if n := r.mock.Requests(key(id, 1, "sms")); n != 0 {
		t.Fatalf("the provider got %d requests for a recipient without consent", n)
	}
	for _, d := range []struct {
		user int64
		ch   string
	}{{1, "email"}, {2, "sms"}, {2, "email"}} {
		if got := r.status(id, d.user, d.ch); got != "accepted" {
			t.Fatalf("user %d %s = %s, want accepted", d.user, d.ch, got)
		}
	}
}

// Covers: FR-SND-04
func TestSend_ConsentRevokedBetweenRetriesIsSkipped(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	s := r.sender()
	slowRetry(s, 700*time.Millisecond)
	r.start(s)
	r.waitFor("the first attempt to fail", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 1") == 1
	})
	r.exec("UPDATE users SET sms_consent = false WHERE id = 1")
	r.waitCompleted(id, 10*time.Second)
	k := key(id, 1, "sms")
	if r.status(id, 1, "sms") != queue.StatusSkippedNoConsent || r.mock.Requests(k) != 1 || r.mock.Accepted(k) {
		t.Fatalf("status %s, %d requests; want skipped_no_consent after the one failed request", r.status(id, 1, "sms"), r.mock.Requests(k))
	}
}

// Covers: FR-SND-04, FR-SND-06
// An attempt ended without an answer, then the recipient withdrew consent: the message
// may already have gone, so the delivery ends unknown, not skipped (the slice-reviewer's
// A on the fix).
func TestSend_ConsentRevokedAfterAnUnknownOutcomeEndsUnknown(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	r.mock.Script(mockprovider.Scripted{Drop: true})
	s := r.sender()
	slowRetry(s, 700*time.Millisecond)
	r.start(s)
	r.waitFor("the first attempt to end without an answer", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 1 AND outcome_unknown") == 1
	})
	r.exec("UPDATE users SET sms_consent = false WHERE id = 1")
	r.waitCompleted(id, 10*time.Second)
	if got := r.status(id, 1, "sms"); got != queue.StatusUnknown {
		t.Fatalf("%s; want unknown, since the dropped attempt may have gone out", got)
	}
}

// Covers: FR-SND-04
// Consent is read right before the call, not at the claim: a revocation after the batch
// was claimed still stops the message (A-18, D-24).
func TestSend_ConsentRevokedAfterClaimIsSkipped(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	s := r.sender()
	var once sync.Once
	s.Queue = &hookQueue{Queue: r.q, afterClaim: func([]queue.Job) {
		once.Do(func() { r.exec("UPDATE users SET sms_consent = false WHERE id = 1") })
	}}
	r.start(s)
	r.waitCompleted(id, 10*time.Second)
	if r.status(id, 1, "sms") != queue.StatusSkippedNoConsent || r.mock.Requests(key(id, 1, "sms")) != 0 {
		t.Fatalf("status %s; want skipped_no_consent with no request", r.status(id, 1, "sms"))
	}
}

// Covers: FR-SND-05
// A name changed after approval takes the SMS over 160: failed_validation at once, with
// nothing sent, nothing cut and no retry.
func TestSend_RenderOverLimitBecomesFailedValidationWithoutRetry(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 2, "sms")
	r.exec("UPDATE users SET first_name = repeat('Çiğdem', 15) WHERE id = 1")
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	attempts, _, reason := r.attempts(id, 1, "sms")
	if got := r.status(id, 1, "sms"); got != queue.StatusFailedValidation || attempts != 1 || !strings.Contains(reason, "160") {
		t.Fatalf("user 1: %s after %d attempts (%q); want failed_validation after 1", got, attempts, reason)
	}
	if r.payload(id, 1, "sms") != "" || r.mock.Requests(key(id, 1, "sms")) != 0 {
		t.Fatal("a message over the limit was stored or sent")
	}
	if got := r.status(id, 2, "sms"); got != "accepted" {
		t.Fatalf("user 2: %s, want accepted", got)
	}
}

// partsCopy has an SMS of 159 characters with a four-letter name: one part in the
// default alphabet, two with a Turkish letter in the name (the Turkish table holds 155).
var partsCopy = content.Content{
	SMS:   content.SMS{Body: "{{first_name}}, " + strings.Repeat("indirim ", 9) + "indirim! {{campaign_url}}"},
	Email: sendtest.Copy.Email,
}

func (r *rig) approveNamed(c content.Content, names []string, channels ...string) string {
	r.t.Helper()
	for i, name := range names {
		sendtest.Users(r.t, r.pool, int64(i+1), int64(i+1), name)
	}
	id, _ := sendtest.Approve(r.t, r.pool, r.clk, c, channels...)
	return id
}

// Covers: FR-SND-05
// Each SMS is counted on the text that goes out: the same copy is one part for Ayse and
// two for Ayşe.
func TestSend_RecordsTheSMSPartsOfEachMessageAsSent(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approveNamed(partsCopy, []string{"Ayse", "Ayşe"}, "sms")
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	for user, want := range map[int64]int{1: 1, 2: 2} {
		var parts int
		var text string
		if err := r.pool.QueryRow(context.Background(), "SELECT sms_parts, payload->>'text' FROM deliveries WHERE campaign_id = $1::uuid AND user_id = $2",
			id, user).Scan(&parts, &text); err != nil {
			t.Fatal(err)
		}
		if parts != want || content.CountSMS(text).Parts != parts {
			t.Fatalf("user %d: %d parts stored for %q, want %d", user, parts, text, want)
		}
	}
}

// Covers: FR-SND-06
func TestRetry_FailsAfterFiveAttemptsWithLastReason(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	for range 5 {
		r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	}
	r.mock.Script(mockprovider.Scripted{Status: http.StatusAccepted})
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	attempts, _, reason := r.attempts(id, 1, "sms")
	if got := r.status(id, 1, "sms"); got != queue.StatusFailed || attempts != 5 || reason != "the provider answered 503" {
		t.Fatalf("%s after %d attempts (%q); want failed after 5 with the 503", got, attempts, reason)
	}
	if n := r.mock.Requests(key(id, 1, "sms")); n != 5 {
		t.Fatalf("%d requests, want 5", n)
	}
}

// Covers: FR-SND-06
// 429s do not use up the 5 attempts, and have a cap of 20 of their own.
func TestRetry_429UsesSeparateCap(t *testing.T) {
	t.Run("four failures and six 429s still end accepted", func(t *testing.T) {
		r := newRig(t, rigOptions{})
		id := r.approve(sendtest.Copy, 1, "sms")
		for range 4 {
			r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
		}
		for range 6 {
			r.mock.Script(mockprovider.Scripted{Status: http.StatusTooManyRequests})
		}
		r.start(r.sender())
		r.waitCompleted(id, 15*time.Second)
		attempts, rateLimited, _ := r.attempts(id, 1, "sms")
		if got := r.status(id, 1, "sms"); got != "accepted" || attempts != 11 || rateLimited != 6 {
			t.Fatalf("%s after %d attempts, %d of them 429s; want accepted after 11 with 6", got, attempts, rateLimited)
		}
	})
	t.Run("the twentieth 429 ends failed", func(t *testing.T) {
		r := newRig(t, rigOptions{})
		id := r.approve(sendtest.Copy, 1, "sms")
		for range 20 {
			r.mock.Script(mockprovider.Scripted{Status: http.StatusTooManyRequests})
		}
		r.start(r.sender())
		r.waitCompleted(id, 20*time.Second)
		attempts, _, reason := r.attempts(id, 1, "sms")
		if got := r.status(id, 1, "sms"); got != queue.StatusFailed || attempts != 20 || !strings.Contains(reason, "429") {
			t.Fatalf("%s after %d attempts (%q); want failed after 20 429s", got, attempts, reason)
		}
	})
}

// Covers: FR-SND-06
// The fifth attempt ends without an answer although the provider took the message: one
// confirming call with the same key and payload gets the original result, and the
// delivery ends accepted, not failed (D-05, the slice-reviewer's finding 4).
func TestRetry_UnknownOutcomeOnTheLastAttemptGetsOneConfirmingCall(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	for range 4 {
		r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	}
	r.mock.Script(mockprovider.Scripted{Drop: true})
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	k := key(id, 1, "sms")
	attempts, _, _ := r.attempts(id, 1, "sms")
	if got := r.status(id, 1, "sms"); got != "accepted" || attempts != 6 || r.deliveryCount(k) != 1 {
		t.Fatalf("%s after %d attempts, %d deliveries; want accepted after 6, delivered once", got, attempts, r.deliveryCount(k))
	}
}

// Covers: FR-SND-06
// When the confirming call too ends without an answer, the delivery ends unknown, not
// failed: it may have gone out (the user's decision, 2026-12-01).
func TestRetry_OutcomeStillUnknownAfterTheConfirmingCallEndsUnknown(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 1, "sms")
	s := r.sender()
	s.Provider = providerFunc(func(context.Context, string, string, []byte) provider.Answer {
		return provider.Answer{Err: io.ErrUnexpectedEOF}
	})
	r.start(s)
	r.waitCompleted(id, 10*time.Second)
	attempts, _, reason := r.attempts(id, 1, "sms")
	if got := r.status(id, 1, "sms"); got != queue.StatusUnknown || attempts != 6 {
		t.Fatalf("%s after %d attempts (%q); want unknown after 5 attempts and the confirming call", got, attempts, reason)
	}
	st, err := campaign.Stats(t.Context(), r.pool, id, time.UTC, r.clk.Now())
	if err != nil || st.Channels[0].Unknown != 1 || st.Channels[0].Failed != 0 {
		t.Fatalf("stats = %+v, %v; want the delivery counted as unknown", st, err)
	}
}

// Covers: FR-SND-06
// A delivery that waits for its retry holds nothing up: the rest are sent meanwhile.
func TestWorker_ProcessesOtherWorkWhileDeliveryWaits(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 20, "sms")
	r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	s := r.sender()
	slowRetry(s, 2*time.Second)
	r.start(s)
	r.waitFor("the other 19 to be accepted", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'") == 19
	})
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 1 AND next_attempt_at > now()"); n != 1 {
		t.Fatalf("%d deliveries wait for a retry while the rest were sent, want 1", n)
	}
	r.waitCompleted(id, 10*time.Second)
}

// longestGap returns the two consecutive dispatches furthest apart: the pause.
func longestGap(log []time.Time) (from, to time.Time) {
	for i := 1; i < len(log); i++ {
		if log[i].Sub(log[i-1]) > to.Sub(from) {
			from, to = log[i-1], log[i]
		}
	}
	return from, to
}

// Covers: FR-SND-07
// A 429 with Retry-After 1 holds every SMS for a second, and the pause is recorded.
func TestSend_429PausesWholeChannelForRetryAfter(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 30, "sms")
	s := r.sender()
	s.Provider = answerFirst(s.Provider, "sms", provider.Answer{Status: http.StatusTooManyRequests, RetryAfter: 2 * time.Second})
	// Every claim, with its time and size.
	type claimed struct {
		at time.Time
		n  int
	}
	var (
		mu     sync.Mutex
		claims []claimed
	)
	s.Queue = &hookQueue{Queue: r.q, afterClaim: func(jobs []queue.Job) {
		mu.Lock()
		defer mu.Unlock()
		claims = append(claims, claimed{r.clk.Now(), len(jobs)})
	}}
	r.start(s)

	// During the pause: nothing in flight, and every claimed SMS that was not sent is
	// back in the queue with no attempt counted (FR-SND-01, FR-SND-07).
	r.waitFor("the pause to be recorded", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM channel_state WHERE channel = 'sms'") == 1
	})
	r.waitFor("the calls in flight to end", time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'sending'") == 0
	})
	waiting := r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts = 0")
	sent := r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'")
	if waiting+sent+1 != 30 || waiting == 0 {
		t.Fatalf("during the pause %d wait with no attempt and %d went before it; with the 429 they must make 30", waiting, sent)
	}

	r.waitCompleted(id, 10*time.Second)
	from, to := longestGap(r.dispatchLog("sms"))
	if gap := to.Sub(from); gap < 1950*time.Millisecond {
		t.Fatalf("the longest pause between SMS dispatches was %s, want the 2 s of Retry-After", gap)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, c := range claims {
		if c.at.After(from.Add(100*time.Millisecond)) && c.at.Before(to.Add(-100*time.Millisecond)) {
			t.Fatalf("a claim of %d at %s fell inside the pause from %s to %s", c.n, c.at, from, to)
		}
		if c.n > min(s.Rate, sender.InFlight) {
			t.Fatalf("a claim took %d, more than a second of work or the free call slots", c.n)
		}
	}
	if n := r.count("SELECT count(*) FROM channel_state WHERE channel = 'sms' AND paused_until IS NOT NULL"); n != 1 {
		t.Fatal("the pause was not recorded for the dashboard")
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'"); n != 30 {
		t.Fatalf("%d of 30 accepted", n)
	}
}

// Covers: FR-SND-07
func TestSend_429OnSMSDoesNotPauseEmail(t *testing.T) {
	// The only 429 here is the one this test gives the first SMS. The mock's own limit
	// holds a burst of 10, and requests sent 10 ms apart can reach it bunched on a slow
	// runner, so CI once got an email 429 of the mock's own and read it as SMS's pause
	// leaking ("email was paused too", 11b-copy-and-docs). A burst the size of the
	// channel keeps the mock's limit out of this test; the send-rate tests keep it in.
	profile := mockprovider.Off
	profile.Burst = profile.RatePerChannel
	r := newRig(t, rigOptions{profile: profile})
	id := r.approve(sendtest.Copy, 30, "sms", "email")
	s := r.sender()
	s.Provider = answerFirst(s.Provider, "sms", provider.Answer{Status: http.StatusTooManyRequests, RetryAfter: 2 * time.Second})
	r.start(s)
	r.waitCompleted(id, 15*time.Second)
	pauseFrom, pauseTo := longestGap(r.dispatchLog("sms"))
	if pauseTo.Sub(pauseFrom) < 1900*time.Millisecond {
		t.Fatalf("SMS went on %s after the 429, want 2s later", pauseTo.Sub(pauseFrom))
	}
	// Email does not wait for SMS's pause: nearly every email went out before SMS went on.
	// Counted up to the pause's end, not from its start: the email channel may start a
	// few milliseconds before the SMS that gets the 429, and those emails did not wait
	// either (CI once counted 24 of 30 inside the pause, with the other 6 just before it).
	waited := 0
	for _, at := range r.dispatchLog("email") {
		if !at.Before(pauseTo) {
			waited++
		}
	}
	if waited > 2 {
		t.Fatalf("%d of 30 emails went out only after SMS's pause ended, want nearly none", waited)
	}
	if n := r.count("SELECT count(*) FROM channel_state WHERE channel = 'email'"); n != 0 {
		t.Fatal("email was paused too")
	}
}

// Covers: FR-SND-09
// Every kind of end counts: accepted, failed, failed_validation and skipped_no_consent.
func TestCampaign_CompletesWhenAllDeliveriesTerminal(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 10, "sms", "email")
	r.exec("UPDATE users SET sms_consent = false WHERE id = 1")
	r.exec("UPDATE users SET first_name = repeat('Çiğdem', 15) WHERE id = 2")
	if n := r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'approved'", id); n != 1 {
		t.Fatal("the campaign is not approved before the send")
	}
	s := r.sender()
	s.Provider = refuse(s.Provider, key(id, 3, "email"))
	r.start(s)
	r.waitCompleted(id, 10*time.Second)
	for _, c := range []struct {
		user int64
		ch   string
		want string
	}{{1, "sms", "skipped_no_consent"}, {2, "sms", "failed_validation"}, {2, "email", "failed_validation"}, {3, "email", "failed"}, {4, "sms", "accepted"}} {
		if got := r.status(id, c.user, c.ch); got != c.want {
			t.Errorf("user %d %s = %s, want %s", c.user, c.ch, got, c.want)
		}
	}
}

// Covers: FR-SND-09
// With failures on, every delivery still ends, and each channel's ends add up to its
// frozen audience.
func TestCampaign_FinalCountsSumToFrozenAudience(t *testing.T) {
	p := mockprovider.Off
	p.Seed, p.Rate5xx, p.Rate429, p.RetryAfter, p.RateDrop, p.Rate400 = 5, 0.2, 0.05, 0, 0.05, 0.05
	p.LatencyMax = 20 * time.Millisecond
	r := newRig(t, rigOptions{profile: p})
	id := r.approve(sendtest.Copy, 100, "sms", "email")
	r.start(r.sender())
	r.waitCompleted(id, 30*time.Second)
	st, err := campaign.Stats(t.Context(), r.pool, id, time.UTC, r.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range st.Channels {
		ended := c.Accepted + c.Failed + c.FailedValidation + c.SkippedNoConsent + c.Unknown
		if ended != c.Frozen || c.Frozen != 100 || c.Queued+c.Retrying+c.Sending != 0 {
			t.Fatalf("%s: %+v; the ends add up to %d, want the frozen 100 and nothing left", c.Channel, c, ended)
		}
		if c.Failed == 0 || c.Accepted < 80 {
			t.Fatalf("%s: %+v; want the 400s failed and the rest accepted", c.Channel, c)
		}
	}
}

// Covers: FR-SND-09
// The SMS that went out are the parts of the accepted ones: a refused SMS had its parts
// counted when its payload was stored, and they are not in the total.
func TestCampaignStats_SMSSentIsThePartsOfAcceptedMessages(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approveNamed(partsCopy, []string{"Ayse", "Ayşe", "Ayşe"}, "sms")
	s := r.sender()
	s.Provider = refuse(s.Provider, key(id, 3, "sms"))
	r.start(s)
	r.waitCompleted(id, 10*time.Second)
	st, err := campaign.Stats(t.Context(), r.pool, id, time.UTC, r.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != campaign.Completed || len(st.Channels) != 1 {
		t.Fatalf("stats = %+v", st)
	}
	c := st.Channels[0]
	if c.Accepted != 2 || c.Failed != 1 || c.SMSSent == nil || *c.SMSSent != 3 {
		t.Fatalf("SMS stats = %+v; want 2 accepted (1 + 2 parts = 3 SMS) and 1 failed", c)
	}
	b, _ := json.Marshal(st)
	if !strings.Contains(string(b), `"sms_sent":3`) {
		t.Fatalf("the answer %s does not name sms_sent", b)
	}
	// The times the screen says the state with: approved, last sent, completed, in order.
	if st.ApprovedAt == "" || st.LastSentAt == nil || st.CompletedAt == nil || st.Zone != "UTC" {
		t.Fatalf("times = %q, %v, %v in %q", st.ApprovedAt, st.LastSentAt, st.CompletedAt, st.Zone)
	}
	approved, _ := time.Parse(time.RFC3339, st.ApprovedAt)
	lastSent, _ := time.Parse(time.RFC3339, *st.LastSentAt)
	completed, _ := time.Parse(time.RFC3339, *st.CompletedAt)
	if lastSent.Before(approved.Truncate(time.Second)) || completed.Before(lastSent) {
		t.Fatalf("approved %s, last sent %s, completed %s are out of order", approved, lastSent, completed)
	}
}

// Covers: FR-APR-02
// The audience was frozen at approval: a user who matches the rule afterwards gets
// nothing.
func TestSend_UserMatchingAfterApprovalIsNotAdded(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 3, "sms")
	sendtest.Users(t, r.pool, 4, 4, "Yeni")
	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid", id); n != 3 {
		t.Fatalf("%d deliveries, want the 3 frozen", n)
	}
	if n := r.mock.Requests(key(id, 4, "sms")); n != 0 {
		t.Fatalf("the user added after approval got %d requests", n)
	}
}

// Covers: FR-APR-04
// A delivery cannot exist without its approval: the reference to the approval, checked at
// commit, refuses it, so the worker never sees one. The claim also joins the approval,
// as FR-APR-04 asks; this test proves the reference, which holds even without the join.
func TestWorker_IgnoresDeliveriesWithoutApproval(t *testing.T) {
	r := newRig(t, rigOptions{})
	approved := r.approve(sendtest.Copy, 5, "sms")
	var unapproved string
	if err := r.pool.QueryRow(context.Background(),
		"INSERT INTO campaigns (idempotency_key, brief, status, audience_rule, content, content_hash, created_at, updated_at) "+
			"SELECT 'unapproved', brief, 'content_ready', audience_rule, content, content_hash, now(), now() FROM campaigns WHERE id = $1::uuid RETURNING id::text",
		approved).Scan(&unapproved); err != nil {
		t.Fatal(err)
	}
	tx, err := r.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "INSERT INTO deliveries (campaign_id, user_id, channel, idempotency_key, next_attempt_at, created_at) "+
		"VALUES ($1::uuid, 1, 'sms', repeat('a', 64), now(), now())", unapproved); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err == nil {
		t.Fatal("a delivery without an approval was committed")
	}

	r.start(r.sender())
	r.waitCompleted(approved, 10*time.Second)
	if n := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid", unapproved); n != 0 {
		t.Fatalf("%d deliveries for the unapproved campaign", n)
	}
	if n := r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'content_ready'", unapproved); n != 1 {
		t.Fatal("the unapproved campaign moved on")
	}
	if n := r.mock.Deliveries(); n != 5 {
		t.Fatalf("the provider delivered %d, want the approved 5", n)
	}
}

// Covers: FR-CNT-15, FR-SND-04
// A recipient who unsubscribes through the link while the campaign sends gets no more
// email from it.
func TestSend_UnsubscribeDuringSendSkipsRemainingEmail(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 40, "email")
	api := &campaign.API{DB: r.pool, Clock: r.clk, Content: &campaign.Content{Settings: sendtest.Settings}}
	mux := http.NewServeMux()
	api.Register(mux)

	s := r.sender()
	s.Rate = 10
	r.start(s)
	r.waitFor("the first emails to go", 5*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'") >= 3
	})
	var (
		user  int64
		token string
	)
	if err := r.pool.QueryRow(context.Background(),
		"SELECT user_id, unsubscribe_token FROM deliveries WHERE campaign_id = $1::uuid AND status = 'queued' ORDER BY id DESC LIMIT 1", id).Scan(&user, &token); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/unsubscribe/"+token, strings.NewReader(content.OneClickBody))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	openapitest.Handler(t, mux).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unsubscribe: %d", rec.Code)
	}
	r.waitCompleted(id, 15*time.Second)
	if got := r.status(id, user, "email"); got != queue.StatusSkippedNoConsent {
		t.Fatalf("the unsubscribed user's email = %s, want skipped_no_consent", got)
	}
	if n := r.mock.Requests(key(id, user, "email")); n != 0 {
		t.Fatalf("the unsubscribed user's email was sent %d times", n)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'"); n != 39 {
		t.Fatalf("%d accepted, want the other 39", n)
	}
}
