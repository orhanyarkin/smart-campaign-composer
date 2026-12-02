package sender_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/mockprovider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// errDead is every call of a worker that died.
var errDead = errors.New("the worker process is gone")

// deadQueue is a queue whose worker can die: from then on nothing it does reaches the
// database, as when the process is killed.
type deadQueue struct {
	queue.Queue
	dead atomic.Bool
}

func (d *deadQueue) Claim(ctx context.Context, ch string, n int) ([]queue.Job, error) {
	if d.dead.Load() {
		return nil, errDead
	}
	return d.Queue.Claim(ctx, ch, n)
}

func (d *deadQueue) Release(ctx context.Context, jobs []queue.Job) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Queue.Release(ctx, jobs)
}

func (d *deadQueue) Accept(ctx context.Context, job queue.Job, id string) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Queue.Accept(ctx, job, id)
}

func (d *deadQueue) Fail(ctx context.Context, job queue.Job, status, reason string) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Queue.Fail(ctx, job, status, reason)
}

func (d *deadQueue) Retry(ctx context.Context, job queue.Job, at time.Time, reason string, rl, unknown bool) error {
	if d.dead.Load() {
		return errDead
	}
	return d.Queue.Retry(ctx, job, at, reason, rl, unknown)
}

// Covers: FR-SND-08
// The worker dies after the provider accepted and before it recorded that: the lease
// runs out, the next worker claims the delivery, the provider answers the original
// result for the key, and the message went out once.
func TestSend_WorkerCrashAfterAcceptRecoversWithoutDuplicate(t *testing.T) {
	r := newRig(t, rigOptions{lease: 500 * time.Millisecond})
	id := r.approve(sendtest.Copy, 1, "sms")
	crashed := make(chan struct{})
	first := r.sender()
	dq := &deadQueue{Queue: r.q}
	first.Queue = &hookQueue{Queue: dq, accept: func(context.Context, queue.Job, string) error {
		dq.dead.Store(true)
		close(crashed)
		return errDead
	}}
	stopFirst := r.start(first)
	<-crashed
	stopFirst()
	if got := r.status(id, 1, "sms"); got != "sending" {
		t.Fatalf("after the crash the delivery is %s, want still leased", got)
	}

	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	k := key(id, 1, "sms")
	attempts, _, _ := r.attempts(id, 1, "sms")
	if r.status(id, 1, "sms") != "accepted" || attempts != 2 || r.mock.Requests(k) != 2 || r.mock.Deliveries() != 1 {
		t.Fatalf("%s after %d attempts, %d requests, %d deliveries; want accepted, 2, 2, 1",
			r.status(id, 1, "sms"), attempts, r.mock.Requests(k), r.mock.Deliveries())
	}
}

// Covers: FR-SND-08
// The worst moment: the provider takes the message on the fifth and last attempt, and
// the worker dies before it records that. The next worker makes the confirming call,
// gets the original result for the key, and the delivery ends accepted, delivered once
// (the slice-reviewer's finding 1).
func TestSend_CrashAfterAcceptOnTheLastAttemptEndsAccepted(t *testing.T) {
	r := newRig(t, rigOptions{lease: 500 * time.Millisecond})
	id := r.approve(sendtest.Copy, 1, "sms")
	for range 4 {
		r.mock.Script(mockprovider.Scripted{Status: http.StatusServiceUnavailable})
	}
	crashed := make(chan struct{})
	first := r.sender()
	dq := &deadQueue{Queue: r.q}
	first.Queue = &hookQueue{Queue: dq, accept: func(context.Context, queue.Job, string) error {
		dq.dead.Store(true)
		close(crashed)
		return errDead
	}}
	stopFirst := r.start(first)
	<-crashed
	stopFirst()

	r.start(r.sender())
	r.waitCompleted(id, 10*time.Second)
	k := key(id, 1, "sms")
	attempts, _, _ := r.attempts(id, 1, "sms")
	if got := r.status(id, 1, "sms"); got != "accepted" || attempts != 6 || r.deliveryCount(k) != 1 {
		t.Fatalf("%s after %d attempts, %d deliveries; want accepted after 6, delivered once", got, attempts, r.deliveryCount(k))
	}
}

// Covers: NFR-REL-02
// 20% 5xx, 10% 429, 5% accept-then-drop and 2% permanent 400, and the worker killed in
// the middle: every delivery ends, every accepted message went out exactly once, no
// message went out that is recorded as failed, and the counts add up.
func TestChaos_NoDuplicateAndAllTerminalUnderFailuresAndRestart(t *testing.T) {
	p := mockprovider.Off
	p.Seed, p.Rate5xx, p.Rate429, p.RetryAfter, p.RateDrop, p.Rate400 = 11, 0.2, 0.1, 0, 0.05, 0.02
	p.LatencyMax = 30 * time.Millisecond
	r := newRig(t, rigOptions{profile: p, lease: 700 * time.Millisecond})
	id := r.approve(sendtest.Copy, 300, "sms", "email")

	first := r.sender()
	dq := &deadQueue{Queue: r.q}
	first.Queue = dq
	stopFirst := r.start(first)
	r.waitFor("a third of the campaign to be accepted", 30*time.Second, func() bool {
		return r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'") >= 200
	})
	dq.dead.Store(true) // killed: nothing it does from now on is recorded
	stopFirst()
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'sending'"); n == 0 {
		t.Log("no delivery was in flight at the kill")
	}

	r.start(r.sender())
	r.waitCompleted(id, 60*time.Second)

	if n := r.count("SELECT count(*) FROM deliveries WHERE status IN ('queued', 'sending')"); n != 0 {
		t.Fatalf("%d deliveries did not end", n)
	}
	rows, err := r.pool.Query(context.Background(), "SELECT idempotency_key, status FROM deliveries WHERE campaign_id = $1::uuid", id)
	if err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for rows.Next() {
		var k, status string
		if err := rows.Scan(&k, &status); err != nil {
			t.Fatal(err)
		}
		switch {
		case status == "accepted" && !r.mock.Accepted(k):
			t.Errorf("delivery %s is accepted but the provider has no message for it", k[:8])
		case status != "accepted" && status != queue.StatusUnknown && r.mock.Accepted(k):
			t.Errorf("delivery %s is %s but the provider delivered it", k[:8], status)
		}
		if status == "accepted" {
			accepted++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// Every accepted delivery went out once; an unknown one may have gone too (FR-SND-06).
	unknown := r.count("SELECT count(*) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'unknown'", id)
	if d := r.mock.Deliveries(); d < accepted || d > accepted+unknown {
		t.Fatalf("%d accepted and %d unknown, the provider delivered %d", accepted, unknown, d)
	}
	st, err := campaign.Stats(t.Context(), r.pool, id, time.UTC, r.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range st.Channels {
		if c.Accepted+c.Failed+c.FailedValidation+c.SkippedNoConsent+c.Unknown != c.Frozen {
			t.Fatalf("%s: %+v does not add up to %d", c.Channel, c, c.Frozen)
		}
	}
}

// Covers: NFR-REL-03
// On a stop the worker claims nothing more, the calls in flight finish and are recorded,
// and what it claimed but did not send goes back to the queue without an attempt.
func TestWorker_GracefulShutdownFinishesInFlightAndStopsClaiming(t *testing.T) {
	p := mockprovider.Off
	p.LatencyMin, p.LatencyMax = 400*time.Millisecond, 400*time.Millisecond
	r := newRig(t, rigOptions{profile: p})
	id := r.approve(sendtest.Copy, 300, "sms")
	stop := r.start(r.sender())
	r.waitFor("20 dispatches", 5*time.Second, func() bool { return len(r.dispatchLog("sms")) >= 20 })

	began := time.Now() //nolint:forbidigo // measures the real shutdown
	stop()
	took := time.Since(began) //nolint:forbidigo // as above
	if took > sender.Grace {
		t.Fatalf("the shutdown took %s, want at most %s", took, sender.Grace)
	}
	dispatched := len(r.dispatchLog("sms"))
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'sending'"); n != 0 {
		t.Fatalf("%d deliveries still leased after the shutdown", n)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'accepted'"); n != dispatched {
		t.Fatalf("%d accepted, %d dispatched: an attempt in flight was not finished", n, dispatched)
	}
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'queued' AND attempts <> 0"); n != 0 {
		t.Fatalf("%d deliveries handed back with an attempt counted", n)
	}
	// Run has returned, so nothing can claim any more; the campaign is still sending.
	if r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'completed'", id) != 0 {
		t.Fatal("the campaign completed although most of it was never sent")
	}
}

// Covers: NFR-REL-05
// The database goes away twice. First while a campaign waits and before the worker has
// the send lock: it cannot take the lock, sends nothing, and goes on by itself when the
// database is back. Then while the worker holds the lock: it loses the lock with its
// session, stops, takes the lock again once the database is back, and its pool, whose
// connections the outage ended, recovers on its own.
func TestWorker_ResumesAfterDatabaseOutage(t *testing.T) {
	r := newRig(t, rigOptions{})
	first := r.approve(sendtest.Copy, 20, "sms")

	restore := pgtest.Outage(t, r.pg)
	r.start(r.sender())
	r.waitFor("the worker to report that it cannot take the send lock", 10*time.Second, func() bool {
		return strings.Contains(r.logs.String(), "taking the send lock failed")
	})
	if n := r.mock.Deliveries(); n != 0 {
		t.Fatalf("%d messages went out while the database was down", n)
	}
	restore()
	r.reconnect()
	r.waitCompleted(first, 15*time.Second)
	if n := r.mock.Deliveries(); n != 20 {
		t.Fatalf("%d delivered after the database came back, want 20", n)
	}

	// The second outage, while the worker holds the lock.
	failures := strings.Count(r.logs.String(), "taking the send lock failed")
	restore = pgtest.Outage(t, r.pg)
	r.waitFor("the worker to lose the send lock", 10*time.Second, func() bool {
		return strings.Contains(r.logs.String(), "lost the send lock")
	})
	r.waitFor("the worker to fail to take it again", 10*time.Second, func() bool {
		return strings.Count(r.logs.String(), "taking the send lock failed") > failures
	})
	restore()
	r.reconnect()
	second, _ := sendtest.Approve(t, r.pool, r.clk, sendtest.Copy, "email") // the same 20 people
	r.waitCompleted(second, 15*time.Second)
	if n := r.mock.Deliveries(); n != 40 {
		t.Fatalf("%d delivered after the second outage, want 40", n)
	}
}

// Covers: NFR-REL-05
// A provider that cannot be reached: every delivery is tried 5 times, then fails.
func TestSend_ProviderDownExhaustsRetriesThenFails(t *testing.T) {
	r := newRig(t, rigOptions{})
	id := r.approve(sendtest.Copy, 3, "sms")
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "http://" + ln.Addr().String()
	_ = ln.Close() // nothing listens there now
	s := r.sender()
	s.Provider = provider.NewHTTP(down, time.Second, 4, clock.System{})
	r.start(s)
	r.waitCompleted(id, 15*time.Second)
	if n := r.count("SELECT count(*) FROM deliveries WHERE status = 'failed' AND attempts = 5 AND last_error LIKE '%could not be reached%'"); n != 3 {
		t.Fatalf("%d of 3 deliveries failed after 5 attempts with the reason", n)
	}
}

// pii is what the seed users of TestLogs_FullCampaignFlowLeaksNoPII hold: none of it may
// appear in a log line.
var pii = []string{"Zümrüt", "Kıvılcım", "zumrut.pii@example.com", "kivilcim.pii@example.com", "+905551234567", "+905557654321"}

// Covers: NFR-SEC-03
// A whole campaign, from the brief to the last message, with every process logging at
// debug: the api, the worker and the mock provider write ids, never a name, an address
// or a number.
func TestLogs_FullCampaignFlowLeaksNoPII(t *testing.T) {
	r := newRig(t, rigOptions{})
	r.exec("INSERT INTO cities (name) VALUES ('İstanbul') ON CONFLICT DO NOTHING")
	r.exec(`INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent) VALUES
		(1, $1, $3, $5, 'İstanbul', '1990-01-01', true, true), (2, $2, $4, $6, 'İstanbul', '1985-06-15', true, true)`,
		pii[0], pii[1], pii[4], pii[5], pii[2], pii[3])

	clk := clock.NewFake(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))
	rule := `{"version":1,"conditions":[{"field":"city","op":"in","values":["İstanbul"]}],"requested_channels":["sms","email"],"unsupported_criteria":[]}`
	copyJSON, _ := json.Marshal(content.Content{
		SMS:   content.SMS{Body: "{{first_name}}, sepetinde %30 indirim seni bekliyor. Hemen al: {{campaign_url}}"},
		Email: content.Email{Subject: "{{first_name}}, %30 indirim seni bekliyor", Body: "Merhaba {{first_name}},\n\nSepetindeki ürünlerde %30 indirim var.\n\nHemen al: {{campaign_url}}"},
	})
	scripted := llmtest.NewScripted(clk, llmtest.Answer(rule), llmtest.Answer(string(copyJSON)))
	apiLogger := slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug})).With("service", "api")
	call := config.LLMCall{Model: "claude-opus-5-5", Effort: "low", Timeout: time.Minute}
	api := &campaign.API{
		DB: r.pool, Clock: clk, Logger: apiLogger,
		Audience: &campaign.Audience{DB: r.pool, Clock: clk, Logger: apiLogger,
			Client: func(segment.Catalog) llm.Client { return scripted }, Call: call, StageTimeout: 3 * time.Minute, Zone: time.UTC},
		Content: &campaign.Content{DB: r.pool, Clock: clk, Logger: apiLogger, Client: scripted, Call: call,
			StageTimeout: 3 * time.Minute, Settings: sendtest.Settings},
		Approvals: &campaign.Approvals{DB: r.pool, Clock: clk, Settings: sendtest.Settings, Zone: time.UTC},
	}
	mux := http.NewServeMux()
	api.Register(mux)
	h := openapitest.Handler(t, httpapi.Wrap(mux, apiLogger, obs.NewMetrics(), clk))
	do := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "pii-flow")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		b, _ := io.ReadAll(rec.Body)
		return string(b)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(do(http.MethodPost, "/api/campaigns", `{"brief":"İstanbul'daki herkese sepetteki ürünlerde %30 indirim hatırlatması."}`)), &created)
	do(http.MethodPost, "/api/campaigns/"+created.ID+"/audience", "")
	if stream := do(http.MethodPost, "/api/campaigns/"+created.ID+"/content/generate", ""); !strings.Contains(stream, "event: validated") {
		t.Fatalf("content: %s", stream)
	}
	var c struct {
		ContentHash string `json:"content_hash"`
	}
	_ = json.Unmarshal([]byte(do(http.MethodGet, "/api/campaigns/"+created.ID, "")), &c)
	do(http.MethodPost, "/api/campaigns/"+created.ID+"/approve",
		`{"content_hash":"`+c.ContentHash+`","channels":["sms","email"],"preview_counts":{"sms":2,"email":2}}`)

	r.start(r.sender())
	r.waitCompleted(created.ID, 10*time.Second)
	if n := r.mock.Deliveries(); n != 4 {
		t.Fatalf("%d delivered, want 4", n)
	}
	do(http.MethodGet, "/api/campaigns/"+created.ID+"/stats", "")

	logs := r.logs.String()
	for _, service := range []string{`"service":"api"`, `"service":"worker"`, `"service":"mock-provider"`} {
		if !strings.Contains(logs, service) {
			t.Fatalf("no log line from %s; the test would prove nothing", service)
		}
	}
	for _, v := range pii {
		if strings.Contains(logs, v) {
			t.Errorf("a log line holds %q", v)
		}
	}
	// The names as the messages write them, normalised.
	for _, v := range []string{content.NormalizeName(pii[0]), content.NormalizeName(pii[1])} {
		if strings.Contains(logs, v) {
			t.Errorf("a log line holds the name %q", v)
		}
	}
}
