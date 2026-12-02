// Package mockprovider is the mock SMS and email provider (FR-MCK). It speaks the API
// of internal/provider: one message per request with an idempotency key. Like a real
// provider it limits each channel's rate, and now and then it fails, answers late or
// says 429, so the sender's retry and rate limit meet the real thing (CASE, A-21).
//
// Its record of keys and deliveries lives in memory: a restart forgets it (§2.2). It
// logs nothing of a message, only the access line every process writes.
package mockprovider

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
)

// Profile is the mock's behaviour, from the environment (FR-MCK-01, A-21). Rates are
// shares of requests, from 0 to 1.
type Profile struct {
	// Seed makes the outcomes repeatable: the same seed gives the same answers.
	Seed int64
	// Rate5xx, Rate429 and RateDrop are drawn once per request, in that order; Rate429
	// answers with RetryAfter; RateDrop accepts the message and then drops the
	// connection without an answer.
	Rate5xx    float64
	Rate429    float64
	RetryAfter time.Duration
	RateDrop   float64
	// Rate400 is the share of recipients whose address is refused, every time.
	Rate400 float64
	// Every answer waits LatencyMin..LatencyMax, or SlowMin..SlowMax for RateSlow of
	// them.
	LatencyMin, LatencyMax time.Duration
	RateSlow               float64
	SlowMin, SlowMax       time.Duration
	// RatePerChannel and Burst are the token bucket of each channel (FR-MCK-02).
	RatePerChannel int
	Burst          int
	// ControlEnabled turns on POST /control/script (FR-MCK-04).
	ControlEnabled bool
}

// Off is a profile with no failures and no delay, at the real rate limit: the base of
// the tests, which add what they need.
var Off = Profile{Seed: 1, RetryAfter: time.Second, RatePerChannel: 100, Burst: 10}

// Scripted is one answer of a script: the next request that reaches a decision gets it,
// whatever the rates say (FR-MCK-04).
type Scripted struct {
	// Status is the answer's status; 202 accepts. 0 with Drop accepts and drops.
	Status int `json:"status"`
	// RetryAfterSeconds is the Retry-After of a 429; 0 leaves the header out.
	RetryAfterSeconds int `json:"retry_after_seconds"`
	// Drop accepts the message and drops the connection without an answer.
	Drop bool `json:"drop"`
	// DelayMS waits this long before answering, instead of the profile's latency.
	DelayMS int `json:"delay_ms"`
}

// Server is the mock provider's API.
type Server struct {
	profile Profile
	clock   clock.Clock

	mu      sync.Mutex
	buckets map[string]*bucket
	keys    map[string]*record
	script  []Scripted
	// requests counts every send request per key, and rateLimited the 429s of the
	// rate limit, for the tests.
	requests    map[string]int
	rateLimited int
}

// record is what the mock knows of one idempotency key.
type record struct {
	payload [32]byte // the canonical payload's hash, from the key's first request
	tries   int      // requests that reached a decision
	// accepted is set once the message was accepted; id names it.
	accepted bool
	id       string
}

// New returns the mock with profile p.
func New(p Profile, clk clock.Clock) *Server {
	return &Server{
		profile:  p,
		clock:    clk,
		buckets:  map[string]*bucket{},
		keys:     map[string]*record{},
		requests: map[string]int{},
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Register adds the mock's routes to mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST "+provider.PathSMS, func(w http.ResponseWriter, r *http.Request) { s.send(w, r, "sms") })
	mux.HandleFunc("POST "+provider.PathEmail, func(w http.ResponseWriter, r *http.Request) { s.send(w, r, "email") })
	mux.HandleFunc("GET "+provider.PathDeliveries+"{key}", s.deliveries)
	if s.profile.ControlEnabled {
		mux.HandleFunc("POST /control/script", s.control)
	}
}

// maxBody bounds a request body.
const maxBody = 64 << 10

// outcome is what one request gets.
type outcome struct {
	status     int
	retryAfter time.Duration
	drop       bool
	delay      time.Duration
}

func (s *Server) send(w http.ResponseWriter, r *http.Request, channel string) {
	key := r.Header.Get(provider.HeaderIdempotencyKey)
	if key == "" || len(key) > 128 {
		writeError(w, http.StatusBadRequest, "missing_idempotency_key", "the Idempotency-Key header is required")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		writeError(w, http.StatusBadRequest, "invalid_payload", "the body could not be read")
		return
	}
	to, canonical, ok := parse(channel, body)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_payload", "the body is not a valid "+channel+" message")
		return
	}

	s.mu.Lock()
	s.requests[key]++
	s.mu.Unlock()
	// A real provider counts every request against its limit, a repeat included.
	if !s.take(channel) {
		w.Header().Set("Retry-After", "1")
		w.Header().Set(provider.HeaderMockReason, provider.ReasonRateLimit)
		writeError(w, http.StatusTooManyRequests, "rate_limited", "more than the channel's rate")
		return
	}

	hash := sha256.Sum256(canonical)
	s.mu.Lock()
	rec, seen := s.keys[key]
	if !seen {
		rec = &record{payload: hash}
		s.keys[key] = rec
	}
	if rec.payload != hash {
		s.mu.Unlock()
		writeError(w, http.StatusUnprocessableEntity, "idempotency_key_reused", "this key was used with a different message")
		return
	}
	if rec.accepted {
		// The original result, and no second delivery (FR-MCK-03). Each repeat draws its
		// own delay: one fixed per key would make every repeat of 2% of the keys slow, so
		// no repeat could ever confirm them.
		id := rec.id
		repeat := -s.requests[key]
		s.mu.Unlock()
		sleepCtx(r.Context(), s.latency(key, repeat))
		writeAccepted(w, id)
		return
	}
	rec.tries++
	o := s.decide(channel, key, to, rec.tries)
	if o.status == http.StatusAccepted || o.drop {
		rec.accepted, rec.id = true, messageID(key)
	}
	id := rec.id
	s.mu.Unlock()

	sleepCtx(r.Context(), o.delay)
	switch {
	case o.drop:
		// Accepted, but the answer never comes: the connection closes (FR-SND-03).
		panic(http.ErrAbortHandler)
	case o.status == http.StatusAccepted:
		writeAccepted(w, id)
	case o.status == http.StatusTooManyRequests:
		if o.retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(o.retryAfter/time.Second)))
		}
		w.Header().Set(provider.HeaderMockReason, provider.ReasonInjected)
		writeError(w, o.status, "throttled", "the provider is busy")
	case o.status == http.StatusBadRequest:
		writeError(w, o.status, "invalid_recipient", "the recipient's address is refused")
	default:
		writeError(w, o.status, "provider_error", "the provider failed")
	}
}

// decide picks the outcome of a request that reached a decision, under s.mu: a scripted
// one first, then the recipient's permanent 400, then the rates.
func (s *Server) decide(channel, key, to string, try int) outcome {
	if len(s.script) > 0 {
		sc := s.script[0]
		s.script = s.script[1:]
		o := outcome{status: sc.Status, drop: sc.Drop, retryAfter: time.Duration(sc.RetryAfterSeconds) * time.Second,
			delay: time.Duration(sc.DelayMS) * time.Millisecond}
		if o.status == 0 && !o.drop {
			o.status = http.StatusAccepted
		}
		return o
	}
	p := s.profile
	o := outcome{status: http.StatusAccepted, delay: s.latency(key, try)}
	// The same address always fails, whatever the campaign (FR-MCK-01).
	if s.draw("400", channel, to) < p.Rate400 {
		o.status = http.StatusBadRequest
		return o
	}
	u := s.draw("outcome", key, strconv.Itoa(try))
	switch {
	case u < p.Rate5xx:
		o.status = http.StatusServiceUnavailable
	case u < p.Rate5xx+p.Rate429:
		o.status, o.retryAfter = http.StatusTooManyRequests, p.RetryAfter
	case u < p.Rate5xx+p.Rate429+p.RateDrop:
		o.drop = true
	}
	return o
}

// latency is how long the answer to a key's try waits; a negative try is a repeat of an
// accepted key, by its request number.
func (s *Server) latency(key string, try int) time.Duration {
	p := s.profile
	t := strconv.Itoa(try)
	if s.draw("slow", key, t) < p.RateSlow {
		return between(p.SlowMin, p.SlowMax, s.draw("slow-delay", key, t))
	}
	return between(p.LatencyMin, p.LatencyMax, s.draw("delay", key, t))
}

func between(lo, hi time.Duration, u float64) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(u*float64(hi-lo))
}

// draw is a number in [0, 1) fixed by the seed and the parts, so the outcome of a
// request does not depend on the order in which concurrent requests arrive.
func (s *Server) draw(parts ...string) float64 {
	h := sha256.New()
	var seed [8]byte
	binary.BigEndian.PutUint64(seed[:], uint64(s.profile.Seed)) //nolint:gosec // G115: the seed's bits, sign included
	h.Write(seed[:])
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	sum := h.Sum(nil)
	return float64(binary.BigEndian.Uint64(sum[:8])>>11) / (1 << 53)
}

// messageID names an accepted message; the same key always gets the same name.
func messageID(key string) string {
	sum := sha256.Sum256([]byte("message|" + key))
	return "msg_" + hex.EncodeToString(sum[:8])
}

// parse checks the body of a channel's message, and returns the recipient and the body
// in a canonical form, so the same message compares equal however it was encoded.
func parse(channel string, body []byte) (to string, canonical []byte, ok bool) {
	var err error
	switch channel {
	case "sms":
		var m provider.SMS
		if json.Unmarshal(body, &m) != nil || m.To == "" || m.From == "" || m.Text == "" {
			return "", nil, false
		}
		to = m.To
		canonical, err = json.Marshal(m)
	case "email":
		var m provider.Email
		if json.Unmarshal(body, &m) != nil || m.To == "" || m.From.Email == "" || m.Subject == "" || m.Text == "" {
			return "", nil, false
		}
		to = m.To
		canonical, err = json.Marshal(m)
	default:
		return "", nil, false
	}
	return to, canonical, err == nil
}

// take takes one token of channel's bucket, or reports that there is none.
func (s *Server) take(channel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[channel]
	now := s.clock.Now()
	if !ok {
		b = &bucket{tokens: float64(s.profile.Burst), at: now}
		s.buckets[channel] = b
	}
	if !b.take(now, float64(s.profile.RatePerChannel), float64(s.profile.Burst)) {
		s.rateLimited++
		return false
	}
	return true
}

// bucket is a token bucket: rate tokens a second, at most burst held.
type bucket struct {
	tokens float64
	at     time.Time
}

func (b *bucket) take(now time.Time, rate, burst float64) bool {
	if elapsed := now.Sub(b.at).Seconds(); elapsed > 0 {
		b.tokens = min(burst, b.tokens+elapsed*rate)
		b.at = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// deliveries answers how many times the message of a key was accepted: 0 or 1, which
// the duplicate tests check (FR-MCK-05).
func (s *Server) deliveries(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	s.mu.Lock()
	n := 0
	if rec, ok := s.keys[key]; ok && rec.accepted {
		n = 1
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "deliveries": n})
}

// Deliveries is the count of accepted keys, for the tests in this module.
func (s *Server) Deliveries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, rec := range s.keys {
		if rec.accepted {
			n++
		}
	}
	return n
}

// Requests is how many send requests came with key, repeats and refusals included.
func (s *Server) Requests(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[key]
}

// AllRequests is how many send requests came in at all, with any key.
func (s *Server) AllRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.requests {
		n += c
	}
	return n
}

// RateLimited is how many requests the rate limit answered with 429 (FR-SND-02).
func (s *Server) RateLimited() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rateLimited
}

// Accepted reports whether the message of key was accepted.
func (s *Server) Accepted(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.keys[key]
	return ok && rec.accepted
}

// Script queues answers for the next requests, as POST /control/script does.
func (s *Server) Script(answers ...Scripted) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = append(s.script, answers...)
}

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Responses []Scripted `json:"responses"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.Responses) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_script", "send {\"responses\": [...]} with at least one answer")
		return
	}
	for _, sc := range req.Responses {
		if sc.Status != 0 && (sc.Status < 200 || sc.Status > 599) || sc.RetryAfterSeconds < 0 || sc.DelayMS < 0 {
			writeError(w, http.StatusBadRequest, "invalid_script", "a status from 200 to 599, and no negative delay")
			return
		}
	}
	s.Script(req.Responses...)
	writeJSON(w, http.StatusOK, map[string]int{"queued": len(req.Responses)})
}

func writeAccepted(w http.ResponseWriter, id string) {
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id, "status": "accepted"})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Check reports a profile that cannot work.
func (p Profile) Check() error {
	switch {
	case p.Rate5xx+p.Rate429+p.RateDrop > 1:
		return errors.New("the 5xx, 429 and drop rates add up to more than 1")
	case p.RatePerChannel < 1 || p.Burst < 1:
		return errors.New("the rate and the burst must be at least 1")
	case p.LatencyMax < p.LatencyMin || p.SlowMax < p.SlowMin:
		return errors.New("a maximum delay is below its minimum")
	case p.RetryAfter%time.Second != 0:
		// Retry-After carries whole seconds; 1.5 s would go out as 1.
		return errors.New("the Retry-After must be whole seconds")
	}
	return nil
}
