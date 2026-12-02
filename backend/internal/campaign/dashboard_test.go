package campaign_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// board is an approved send on a fresh database, with the dashboard's routes served
// over real HTTP, so its event stream arrives as the browser gets it.
type board struct {
	t       *testing.T
	pool    *pgxpool.Pool
	clk     *clock.Fake
	handler http.Handler
	srv     *httptest.Server
}

func newBoard(t *testing.T) *board {
	t.Helper()
	pool, _ := pgtest.NewDatabase(t)
	b := &board{t: t, pool: pool, clk: clock.NewFake(now)}
	logger := slog.New(slog.DiscardHandler)
	api := &campaign.API{
		DB: pool, Clock: b.clk, Logger: logger,
		Approvals:  &campaign.Approvals{DB: pool, Clock: b.clk, Settings: sendtest.Settings, Zone: time.UTC},
		StreamPoll: 50 * time.Millisecond,
		// The cancel answers with the campaign, which carries the audience step's limit.
		Audience: &campaign.Audience{StageTimeout: 3 * time.Minute},
	}
	mux := http.NewServeMux()
	api.Register(mux)
	// Every answer is checked against the OpenAPI document (D-27).
	b.handler = openapitest.Handler(t, httpapi.Wrap(mux, logger, obs.NewMetrics(), b.clk))
	b.srv = httptest.NewServer(b.handler)
	t.Cleanup(b.srv.Close)
	return b
}

// approve adds users 1..users and approves a campaign for channels at the board's time.
func (b *board) approve(users int64, channels ...string) string {
	b.t.Helper()
	sendtest.Users(b.t, b.pool, 1, users, "Ayşe")
	id, _ := sendtest.Approve(b.t, b.pool, b.clk, sendtest.Copy, channels...)
	return id
}

func (b *board) exec(sql string, args ...any) {
	b.t.Helper()
	if _, err := b.pool.Exec(context.Background(), sql, args...); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

func (b *board) stats(id string) campaign.SendStats {
	b.t.Helper()
	st, err := campaign.Stats(context.Background(), b.pool, id, time.UTC, b.clk.Now())
	if err != nil {
		b.t.Fatal(err)
	}
	return st
}

func channelOf(t *testing.T, st campaign.SendStats, ch string) campaign.ChannelStats {
	t.Helper()
	for _, c := range st.Channels {
		if c.Channel == ch {
			return c
		}
	}
	t.Fatalf("no %s channel in %+v", ch, st)
	return campaign.ChannelStats{}
}

// accept marks n of a campaign's queued deliveries of channel accepted at the time given.
func (b *board) accept(id, ch string, n int, at time.Time) {
	b.t.Helper()
	b.exec(`UPDATE deliveries SET status = 'accepted', accepted_at = $3, payload = '{}'::jsonb,
	sms_parts = CASE WHEN channel = 'sms' THEN 1 END
WHERE id IN (SELECT id FROM deliveries WHERE campaign_id = $1::uuid AND channel = $2 AND status = 'queued' ORDER BY id LIMIT $4)`,
		id, ch, at, n)
}

// stream is an open event stream of the dashboard.
type stream struct {
	t    *testing.T
	body io.ReadCloser
	r    *bufio.Reader
}

func (b *board) open(id string) *stream {
	b.t.Helper()
	return b.openAt(b.srv.URL, id)
}

// openAt opens campaign id's stream on the server at base.
func (b *board) openAt(base, id string) *stream {
	b.t.Helper()
	req, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, base+"/api/campaigns/"+id+"/events", nil)
	if err != nil {
		b.t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		b.t.Fatalf("GET events = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	return &stream{t: b.t, body: res.Body, r: bufio.NewReader(res.Body)}
}

// next reads the next stats event within timeout. Comments and the retry hint are
// skipped. At the end of the stream it returns ok false.
func (s *stream) next(timeout time.Duration) (st campaign.SendStats, ok bool) {
	s.t.Helper()
	type result struct {
		st  campaign.SendStats
		ok  bool
		err error
	}
	got := make(chan result, 1)
	go func() {
		var event, data string
		for {
			line, err := s.r.ReadString('\n')
			if err != nil {
				got <- result{err: err}
				return
			}
			line = strings.TrimRight(line, "\n")
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data = strings.TrimPrefix(line, "data: ")
			case line == "" && event != "":
				var r result
				r.ok = event == campaign.StatsEvent
				r.err = json.Unmarshal([]byte(data), &r.st)
				got <- r
				return
			}
		}
	}()
	select {
	case r := <-got:
		if errors.Is(r.err, io.EOF) {
			return campaign.SendStats{}, false
		}
		if r.err != nil || !r.ok {
			s.t.Fatalf("reading the stream: %v (stats event %v)", r.err, r.ok)
		}
		return r.st, true
	case <-time.After(timeout):
		_ = s.body.Close()
		<-got
		s.t.Fatalf("no event within %s", timeout)
	}
	return campaign.SendStats{}, false
}

// Covers: FR-OBS-01
// The page gets the whole state when it connects, each change within a second, and the
// whole state again when it connects again (A-22).
func TestDashboardStream_SendsSnapshotOnConnectThenUpdates(t *testing.T) {
	if campaign.DefaultStreamPoll > time.Second {
		t.Fatalf("the stream reads every %s; updates must come within 1 s", campaign.DefaultStreamPoll)
	}
	b := newBoard(t)
	id := b.approve(3, "sms", "email")
	s := b.open(id)
	st, ok := s.next(time.Second)
	if !ok || st.Status != campaign.Approved || len(st.Channels) != 2 {
		t.Fatalf("first event = %+v; want the approved state with both channels", st)
	}
	if c := channelOf(t, st, "email"); c.Frozen != 3 || c.Queued != 3 || c.Accepted != 0 {
		t.Fatalf("email on connect = %+v; want 3 frozen, 3 queued", c)
	}

	b.accept(id, "email", 1, b.clk.Now())
	st, ok = s.next(time.Second)
	if c := channelOf(t, st, "email"); !ok || c.Accepted != 1 || c.Queued != 2 {
		t.Fatalf("the update = %+v; want 1 accepted, 2 queued", c)
	}

	// A reconnect gets the full state at once, not only what changes afterwards.
	again, ok := b.open(id).next(time.Second)
	if c := channelOf(t, again, "email"); !ok || c.Accepted != 1 || c.Queued != 2 || channelOf(t, again, "sms").Queued != 3 {
		t.Fatalf("the reconnect's first event = %+v; want the whole current state", again)
	}
}

// Covers: FR-OBS-01
// The stream ends after the completed state, so the page stops asking; a campaign that
// cannot be read gets the error envelope, not a stream.
func TestDashboardStream_EndsAfterTheCompletedState(t *testing.T) {
	b := newBoard(t)
	id := b.approve(2, "email")
	s := b.open(id)
	if _, ok := s.next(time.Second); !ok {
		t.Fatal("no first event")
	}
	b.accept(id, "email", 2, b.clk.Now())
	b.exec("UPDATE campaigns SET status = 'completed', updated_at = $2 WHERE id = $1::uuid", id, b.clk.Now())
	var st campaign.SendStats
	for {
		next, ok := s.next(time.Second)
		if !ok {
			break
		}
		st = next
	}
	if st.Status != campaign.Completed || channelOf(t, st, "email").Accepted != 2 {
		t.Fatalf("the last event before the end = %+v; want the completed state", st)
	}

	// Opened on a completed campaign: one event, then the end.
	s = b.open(id)
	if st, ok := s.next(time.Second); !ok || st.Status != campaign.Completed {
		t.Fatalf("on a completed campaign: %+v", st)
	}
	if _, ok := s.next(time.Second); ok {
		t.Fatal("the stream of a completed campaign goes on")
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		b.srv.URL+"/api/campaigns/0b9c6c1e-1111-4222-8333-444455556666/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("an unknown campaign's stream = %d %s; want the 404 envelope", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

// Covers: FR-OBS-01
// Every state of a delivery is counted apart: the dashboard shows each kind of "not
// sent" on its own, and waiting apart from retrying.
func TestCampaignStats_CountsEachTerminalStatusSeparately(t *testing.T) {
	b := newBoard(t)
	id := b.approve(9, "sms")
	set := func(user int64, sql string) {
		b.t.Helper()
		b.exec("UPDATE deliveries SET "+sql+" WHERE campaign_id = $1::uuid AND user_id = $2", id, user)
	}
	set(1, "status = 'accepted', accepted_at = now(), payload = '{}'::jsonb, sms_parts = 2")
	set(2, "status = 'accepted', accepted_at = now(), payload = '{}'::jsonb, sms_parts = 1")
	set(3, "status = 'failed'")
	set(4, "status = 'failed_validation'")
	set(5, "status = 'skipped_no_consent'")
	set(6, "status = 'unknown'")
	set(7, "attempts = 1")
	set(8, "status = 'sending', lease_token = gen_random_uuid(), lease_until = now() + interval '1 minute'")
	c := channelOf(t, b.stats(id), "sms")
	want := campaign.ChannelStats{
		Channel: "sms", Frozen: 9, Queued: 1, Retrying: 1, Sending: 1, Accepted: 2, Failed: 1,
		FailedValidation: 1, SkippedNoConsent: 1, Unknown: 1,
	}
	if c.SMSSent == nil || *c.SMSSent != 3 {
		t.Fatalf("sms_sent = %v; want the 3 parts of the 2 accepted", c.SMSSent)
	}
	c.SMSSent, c.Ahead, c.Throughput, c.RateLimited, c.PausedUntil = nil, 0, 0, 0, nil
	if c != want {
		t.Fatalf("counts = %+v\nwant     %+v", c, want)
	}
}

// Covers: FR-OBS-01
// A campaign approved behind another waits its turn: it counts the other campaign's
// messages the queue takes first, queued or leased; the first campaign has none ahead
// (D-26).
func TestCampaignStats_CountsOtherCampaignsMessagesAhead(t *testing.T) {
	b := newBoard(t)
	first := b.approve(5, "sms")
	b.clk.Advance(time.Minute)
	second, _ := sendtest.Approve(t, b.pool, b.clk, sendtest.Copy, "sms", "email")
	if a := channelOf(t, b.stats(first), "sms").Ahead; a != 0 {
		t.Fatalf("the first campaign has %d ahead, want 0", a)
	}
	st := b.stats(second)
	if a := channelOf(t, st, "sms").Ahead; a != 5 {
		t.Fatalf("the second campaign has %d SMS ahead, want the first's 5", a)
	}
	if a := channelOf(t, st, "email").Ahead; a != 0 {
		t.Fatalf("the second campaign has %d emails ahead, want 0: the first sends none", a)
	}
	b.accept(first, "sms", 2, b.clk.Now())
	b.exec(`UPDATE deliveries SET status = 'sending', lease_token = gen_random_uuid(), lease_until = $2
WHERE id = (SELECT min(id) FROM deliveries WHERE campaign_id = $1::uuid AND status = 'queued')`, first, b.clk.Now().Add(time.Minute))
	if a := channelOf(t, b.stats(second), "sms").Ahead; a != 3 {
		t.Fatalf("after 2 of the first went out, %d ahead; want 3, the leased one with them", a)
	}
}

// Covers: FR-OBS-01
// Per channel: the 429 answers the campaign's messages got, the messages accepted a
// second over the last 10 s, and the channel's pause while it lasts.
func TestCampaignStats_Reports429sThroughputAndPause(t *testing.T) {
	b := newBoard(t)
	id := b.approve(6, "sms", "email")
	t0 := b.clk.Now()
	b.accept(id, "sms", 3, t0.Add(-5*time.Second))
	b.accept(id, "sms", 2, t0.Add(-20*time.Second))
	b.exec("UPDATE deliveries SET attempts = 3, rate_limited = 2 WHERE campaign_id = $1::uuid AND channel = 'sms' AND user_id = 6", id)
	b.exec("UPDATE deliveries SET attempts = 1, rate_limited = 1 WHERE campaign_id = $1::uuid AND channel = 'email' AND user_id = 1", id)
	b.exec("INSERT INTO channel_state (channel, paused_until, updated_at) VALUES ('sms', $1, $2), ('email', $3, $2)",
		t0.Add(3*time.Second), t0, t0.Add(-time.Second))
	st := b.stats(id)
	sms, email := channelOf(t, st, "sms"), channelOf(t, st, "email")
	if sms.RateLimited != 2 || email.RateLimited != 1 {
		t.Errorf("429s: sms %d, email %d; want 2 and 1", sms.RateLimited, email.RateLimited)
	}
	if sms.Throughput != 0.3 || email.Throughput != 0 {
		t.Errorf("throughput: sms %v, email %v; want 0.3 (3 in 10 s) and 0", sms.Throughput, email.Throughput)
	}
	if sms.PausedUntil == nil || *sms.PausedUntil != t0.Add(3*time.Second).Format(time.RFC3339) || email.PausedUntil != nil {
		t.Errorf("pauses: sms %v, email %v; want sms until %s, email none (it ended)", sms.PausedUntil, email.PausedUntil, t0.Add(3*time.Second))
	}

	// A completed campaign waits for nothing: its queue (pause, messages ahead) is not
	// read, while its 429s stay.
	b.exec("UPDATE campaigns SET status = 'completed', updated_at = $2 WHERE id = $1::uuid", id, t0)
	done := channelOf(t, b.stats(id), "sms")
	if done.PausedUntil != nil || done.Ahead != 0 || done.RateLimited != 2 {
		t.Errorf("completed: %+v; want no pause, nothing ahead, the 2 429s", done)
	}
}

// Covers: FR-OBS-01
// The send's state carries the worker's heartbeat: stale when it never came or is more
// than 15 s old (A-23).
func TestCampaignStats_MarksAStaleHeartbeat(t *testing.T) {
	b := newBoard(t)
	id := b.approve(1, "sms")
	if w := b.stats(id).Worker; !w.Stale || w.LastBeatAt != nil {
		t.Fatalf("no heartbeat yet: %+v; want stale", w)
	}
	for _, c := range []struct {
		age   time.Duration
		stale bool
	}{{5 * time.Second, false}, {20 * time.Second, true}} {
		b.exec("INSERT INTO worker_heartbeat (id, beat_at) VALUES (true, $1) ON CONFLICT (id) DO UPDATE SET beat_at = $1",
			b.clk.Now().Add(-c.age))
		w := b.stats(id).Worker
		if w.Stale != c.stale || w.AgeSeconds == nil || *w.AgeSeconds != int(c.age/time.Second) {
			t.Errorf("heartbeat %s old: %+v; want stale %v", c.age, w, c.stale)
		}
	}
}

// Covers: FR-OBS-01
// A stream stays open as long as its page does, so the server's shutdown ends it at once
// instead of waiting its timeout out and exiting with an error; the browser connects again
// to the next process (the slice-reviewer's finding 1).
func TestDashboardStream_EndsWhenTheServerShutsDown(t *testing.T) {
	b := newBoard(t)
	id := b.approve(2, "sms")
	srv := httpapi.NewServer("", b.handler, slog.New(slog.DiscardHandler))
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	s := b.openAt("http://"+ln.Addr().String(), id)
	if _, ok := s.next(time.Second); !ok {
		t.Fatal("no first event")
	}

	ctx, cancel := context.WithTimeout(t.Context(), httpapi.ShutdownTimeout)
	defer cancel()
	start := time.Now() //nolint:forbidigo // a test measures the shutdown in real time
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown with an open stream: %v", err)
	}
	if took := time.Since(start); took > 2*time.Second { //nolint:forbidigo // as above
		t.Fatalf("Shutdown waited %s for the stream", took)
	}
	if _, ok := s.next(time.Second); ok {
		t.Fatal("the stream goes on after the shutdown")
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("Serve = %v", err)
	}
}
