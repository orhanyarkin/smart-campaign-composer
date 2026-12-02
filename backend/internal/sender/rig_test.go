package sender_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/mockprovider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sendtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// The send tests run in real time against a real database and the mock provider over
// HTTP, with a retry policy scaled down so a test takes seconds (NFR-TST-03: the jitter
// is seeded).
var identity = sender.Identity{SMSSenderID: config.DefaultSMSSenderID, EmailFromAddress: "bilgi@shop.example.com"}

func fastPolicy() sender.Policy {
	return sender.Policy{Base: 20 * time.Millisecond, Cap: 200 * time.Millisecond, MaxAttempts: 5, MaxRateLimited: 20, Jitter: sender.NewJitter(7)}
}

// syncBuffer is a log sink several goroutines write to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type rig struct {
	t     *testing.T
	pool  *pgxpool.Pool
	pg    config.Postgres
	clk   clock.Clock
	mock  *mockprovider.Server
	srv   *httptest.Server
	q     *queue.Postgres
	logs  *syncBuffer
	lease time.Duration

	mu         sync.Mutex
	dispatches map[string][]time.Time
}

type rigOptions struct {
	profile mockprovider.Profile
	lease   time.Duration
	// clock replaces the real clock everywhere in the rig: the queue, the sender and the
	// mock provider.
	clock clock.Clock
}

func newRig(t *testing.T, o rigOptions) *rig {
	t.Helper()
	pool, pg := pgtest.NewDatabase(t)
	var clk clock.Clock = clock.System{}
	if o.clock != nil {
		clk = o.clock
	}
	if o.profile == (mockprovider.Profile{}) {
		o.profile = mockprovider.Off
	}
	if o.lease == 0 {
		o.lease = 2 * time.Second
	}
	r := &rig{t: t, pool: pool, pg: pg, clk: clk, logs: &syncBuffer{}, lease: o.lease, dispatches: map[string][]time.Time{}}
	r.mock = mockprovider.New(o.profile, clk)
	mux := http.NewServeMux()
	r.mock.Register(mux)
	logger := slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	r.srv = httptest.NewServer(httpapi.Wrap(mux, logger.With("service", "mock-provider"), obs.NewMetrics(), clk))
	t.Cleanup(r.srv.Close)
	r.q = &queue.Postgres{DB: pool, Clock: clk, Lease: o.lease}
	return r
}

// reconnect gives the test's own reads a pool of their own after a database outage,
// whose idle connections the outage ended. The senders keep the pool they were given,
// so their own recovery from those connections stays under test.
func (r *rig) reconnect() {
	r.t.Helper()
	pool, err := pgxpool.NewWithConfig(context.Background(), r.pool.Config())
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(pool.Close)
	r.pool = pool
}

// sender returns a sender over the rig, with the dispatch log recorded.
func (r *rig) sender() *sender.Sender {
	return &sender.Sender{
		DB:       r.pool,
		Queue:    r.q,
		Provider: provider.NewHTTP(r.srv.URL, 2*time.Second, len(sender.Channels)*sender.InFlight, r.clk),
		Clock:    r.clk,
		Logger:   slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug})).With("service", "worker"),
		Settings: sendtest.Settings,
		Identity: identity,
		Rate:     100,
		Policy:   fastPolicy(),
		Poll:     20 * time.Millisecond,
		OnDispatch: func(ch string, at time.Time) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.dispatches[ch] = append(r.dispatches[ch], at)
		},
	}
}

// start runs s until the returned stop is called; stop waits for Run to return.
func (r *rig) start(s *sender.Sender) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
	r.t.Cleanup(stop)
	return stop
}

// approve adds users first..last named name and approves a campaign for channels.
func (r *rig) approve(c content.Content, users int64, channels ...string) string {
	r.t.Helper()
	sendtest.Users(r.t, r.pool, 1, users, "Ayşe")
	id, _ := sendtest.Approve(r.t, r.pool, r.clk, c, channels...)
	return id
}

func (r *rig) exec(sql string, args ...any) {
	r.t.Helper()
	if _, err := r.pool.Exec(context.Background(), sql, args...); err != nil {
		r.t.Fatalf("%s: %v", sql, err)
	}
}

func (r *rig) count(sql string, args ...any) int {
	r.t.Helper()
	var n int
	if err := r.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		r.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// waitFor polls cond until it holds or timeout passes.
func (r *rig) waitFor(what string, timeout time.Duration, cond func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(timeout) //nolint:forbidigo // a test's real-time deadline
	for !cond() {
		if time.Now().After(deadline) { //nolint:forbidigo // as above
			r.t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitCompleted waits until campaign id is completed.
func (r *rig) waitCompleted(id string, timeout time.Duration) {
	r.t.Helper()
	r.waitFor("the campaign to complete", timeout, func() bool {
		return r.count("SELECT count(*) FROM campaigns WHERE id = $1::uuid AND status = 'completed'", id) == 1
	})
}

// key is the delivery's idempotency key (D-05).
func key(campaignID string, user int64, channel string) string {
	sum := sha256.Sum256([]byte(campaignID + "|" + strconv.FormatInt(user, 10) + "|" + channel))
	return hex.EncodeToString(sum[:])
}

// status returns the state of one user's delivery.
func (r *rig) status(campaignID string, user int64, channel string) string {
	r.t.Helper()
	var s string
	if err := r.pool.QueryRow(context.Background(),
		"SELECT status FROM deliveries WHERE campaign_id = $1::uuid AND user_id = $2 AND channel = $3", campaignID, user, channel).Scan(&s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *rig) dispatchLog(channel string) []time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Time(nil), r.dispatches[channel]...)
}

// providerFunc is a provider.Client made of a function, to put a test's answer in front
// of the mock.
type providerFunc func(ctx context.Context, channel, key string, payload []byte) provider.Answer

func (f providerFunc) Send(ctx context.Context, channel, key string, payload []byte) provider.Answer {
	return f(ctx, channel, key, payload)
}
