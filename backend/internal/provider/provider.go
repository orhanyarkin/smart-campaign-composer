// Package provider is the seam to the SMS and email provider (D-05, D-24): the request
// each message becomes, and the HTTP adapter that sends it with its idempotency key.
// The adapter only reports what happened; the sender decides what an answer means
// (FR-SND-06).
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
)

// The provider's API (A-44): one message per request, with the message's own key.
const (
	PathSMS   = "/v1/sms"
	PathEmail = "/v1/email"
	// PathDeliveries is the mock's count of accepted deliveries per key (FR-MCK-05).
	PathDeliveries = "/v1/deliveries/"
	// HeaderIdempotencyKey carries the delivery's key on every attempt (D-05).
	HeaderIdempotencyKey = "Idempotency-Key"
	// HeaderMockReason is how the mock tells its own rate-limit 429 from a random one of
	// its failure profile (FR-MCK-02). A real provider sends no such header.
	HeaderMockReason = "X-Mock-Reason"
	// Language marks the copy as Turkish, the plain-text counterpart of an HTML lang
	// (FR-SND-03).
	Language = "tr"
)

// The values of HeaderMockReason.
const (
	ReasonRateLimit = "rate_limit"
	ReasonInjected  = "injected"
)

// SMS is the request body of one SMS.
type SMS struct {
	To string `json:"to"`
	// From is the alphanumeric sender ID, SMS_SENDER_ID (D-25).
	From     string `json:"from"`
	Text     string `json:"text"`
	Language string `json:"language"`
}

// Address is an email address with its display name.
type Address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Email is the request body of one email: plain text (§2.2), with the one-click
// unsubscribe headers (FR-CNT-15).
type Email struct {
	To       string            `json:"to"`
	From     Address           `json:"from"`
	Subject  string            `json:"subject"`
	Text     string            `json:"text"`
	Headers  map[string]string `json:"headers"`
	Language string            `json:"language"`
}

// Path returns the send path of a channel, or "" for an unknown one.
func Path(channel string) string {
	switch channel {
	case "sms":
		return PathSMS
	case "email":
		return PathEmail
	}
	return ""
}

// Answer is what one send got back.
type Answer struct {
	// Status is the HTTP status, or 0 when no answer came (Err says why).
	Status int
	// RetryAfter is the Retry-After header, or 0 when there is none.
	RetryAfter time.Duration
	// MessageID is the provider's name for an accepted message.
	MessageID string
	// Reason is the mock's HeaderMockReason, if any.
	Reason string
	// Err is a transport failure: a timeout, a refused or reset connection.
	Err error
}

// Client sends one message.
type Client interface {
	Send(ctx context.Context, channel, key string, payload []byte) Answer
}

// HTTP is the Client of a provider that speaks the API above, such as the mock.
type HTTP struct {
	BaseURL string
	Client  *http.Client
	// Clock reads a Retry-After given as a date.
	Clock clock.Clock
}

var _ Client = (*HTTP)(nil)

// NewHTTP returns the adapter with the A-19 timeout on every call, and a transport
// that keeps up to conns connections open to the provider, since the worker has that
// many calls in flight (A-20). It follows no redirect.
func NewHTTP(baseURL string, timeout time.Duration, conns int, clk clock.Clock) *HTTP {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// A connect that hangs ends as a dial error before the call's own timeout, so a
	// provider that does not answer at all is "not reached" (retryable, NotSent), not
	// an unknown outcome: net/http replaces an error at the client timeout with one that
	// says nothing about where it stopped (the slice-reviewer's E).
	tr.DialContext = (&net.Dialer{Timeout: timeout / 2, KeepAlive: 30 * time.Second}).DialContext
	tr.MaxIdleConns = conns
	tr.MaxIdleConnsPerHost = conns
	return &HTTP{
		BaseURL: strings.TrimSuffix(baseURL, "/"),
		Clock:   clk,
		Client: &http.Client{
			// The whole exchange, the body included (NFR-REL-01).
			Timeout:   timeout,
			Transport: tr,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// maxAnswer bounds what is read of an answer.
const maxAnswer = 64 << 10

// Send implements Client.
func (h *HTTP) Send(ctx context.Context, channel, key string, payload []byte) Answer {
	path := Path(channel)
	if path == "" {
		return Answer{Err: fmt.Errorf("unknown channel %q", channel)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return Answer{Err: err}
	}
	// net/http resends a POST that carries an Idempotency-Key on its own when a reused
	// connection closes before the answer (Request.isReplayable). That resend would skip
	// the sender's count, backoff and rate limit, so the request is made not replayable:
	// every resend is the sender's (the slice-reviewer's finding 3, 08-send). The cost:
	// when an idle connection had gone stale, the attempt is counted and its outcome is
	// unknown, so the next attempt may become a confirming call.
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderIdempotencyKey, key)
	resp, err := h.Client.Do(req)
	if err != nil {
		return Answer{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	a := Answer{
		Status:     resp.StatusCode,
		RetryAfter: retryAfter(resp.Header.Get("Retry-After"), h.Clock.Now()),
		Reason:     resp.Header.Get(HeaderMockReason),
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		// The status came but the body did not: the outcome is unknown.
		return Answer{Err: fmt.Errorf("reading the answer: %w", err)}
	}
	if a.Status >= 200 && a.Status < 300 {
		var ok struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(body, &ok) == nil {
			a.MessageID = ok.ID
		}
	}
	return a
}

// retryAfter reads a Retry-After header: delay seconds or an HTTP date (RFC 9110
// 10.2.3). Anything else is no header.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil {
		if s < 0 {
			return 0
		}
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// NotSent reports whether err happened before the request could reach the provider: the
// connection was never made (refused, unreachable, no such host). Any other error leaves
// the outcome unknown: the provider may have taken the message (FR-SND-06).
func NotSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// IsTimeout reports whether err is a timeout of the call.
func IsTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
