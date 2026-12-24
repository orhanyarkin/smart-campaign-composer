package anthropic_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/anthropic"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

// Every test here points the adapter at an httptest server. None needs a key or a
// network (NFR-TST-01); the key below is a placeholder that no service knows.
const testKey = "test-key-that-no-service-accepts"

var epoch = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func newClient(t *testing.T, srv *httptest.Server, retries int, clk clock.Clock) *anthropic.Client {
	t.Helper()
	c, err := anthropic.New(anthropic.Options{
		APIKey:     config.NewSecret(testKey),
		MaxRetries: retries,
		Clock:      clk,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("anthropic.New: %v", err)
	}
	return c
}

func newRequest() llm.Request {
	return llm.Request{
		Stage:     llm.StageAudience,
		Model:     "claude-opus-5-5",
		Effort:    "medium",
		MaxTokens: 2048,
		Prefix:    "FIXED PREFIX: turn the brief into a rule.",
		Data:      "<brief>customers who did not buy in 30 days</brief>",
		Schema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties":           map[string]any{"answer": map[string]any{"type": "string"}},
			"required":             []any{"answer"},
		},
		Timeout: 30 * time.Second,
	}
}

// messageJSON is a Messages API answer. The thinking block comes first, as it does on
// these models, so a reader that takes content[0] would get no text.
func messageJSON(t *testing.T, text, stopReason string, u llm.Usage) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "", "signature": "sig"},
			map[string]any{"type": "text", "text": text},
		},
		"stop_reason": stopReason, "stop_sequence": nil,
		"usage": map[string]any{
			"input_tokens":                u.InputTokens,
			"cache_creation_input_tokens": u.CacheCreationInputTokens,
			"cache_read_input_tokens":     u.CacheReadInputTokens,
			"output_tokens":               u.OutputTokens,
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return body
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// capture is what the server saw of one request.
type capture struct {
	Method string
	Path   string
	Header http.Header
	Body   map[string]any
}

type capturingServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen []capture
}

func (s *capturingServer) captures() []capture {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]capture(nil), s.seen...)
}

// newCapturingServer records every request and answers with respond.
func newCapturingServer(t *testing.T, respond func(n int, w http.ResponseWriter)) *capturingServer {
	t.Helper()
	cs := &capturingServer{}
	cs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request body: %v", err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("the request body is not JSON: %v", err)
		}
		cs.mu.Lock()
		cs.seen = append(cs.seen, capture{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
		n := len(cs.seen)
		cs.mu.Unlock()
		respond(n, w)
	}))
	t.Cleanup(cs.Close)
	return cs
}

// path digs into decoded JSON: path(body, "output_config", "format", "type").
func path(t *testing.T, v any, keys ...any) any {
	t.Helper()
	for _, k := range keys {
		switch key := k.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("%v is not an object at %q", v, key)
			}
			v = m[key]
		case int:
			a, ok := v.([]any)
			if !ok || key >= len(a) {
				t.Fatalf("%v has no element %d", v, key)
			}
			v = a[key]
		}
	}
	return v
}

func roundTrip(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

// Covers: FR-LLM-01
func TestAnthropicAdapter_SendsStructuredOutputSchemaModelAndEffort(t *testing.T) {
	srv := newCapturingServer(t, func(_ int, w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, messageJSON(t, `{"answer":"ok"}`, "end_turn", llm.Usage{InputTokens: 10, OutputTokens: 5}))
	})
	client := newClient(t, srv.Server, 2, clock.NewFake(epoch))

	// Each call carries its own model and effort.
	calls := []struct{ model, effort string }{
		{"claude-opus-5-5", "medium"}, {"claude-haiku-5-5", "low"}, {"claude-sonnet-5-5", "xhigh"},
		{"claude-opus-5-6", "low"}, {"claude-sonnet-5-6", "medium"},
	}
	for _, c := range calls {
		req := newRequest()
		req.Model, req.Effort = c.model, c.effort
		resp, err := client.Complete(context.Background(), req)
		if err != nil {
			t.Fatalf("Complete(%s): %v", c.model, err)
		}
		if resp.Text != `{"answer":"ok"}` || resp.StopReason != llm.StopEndTurn {
			t.Errorf("response = %+v; the thinking block must be skipped and the text block read", resp)
		}
	}

	seen := srv.captures()
	if len(seen) != len(calls) {
		t.Fatalf("the server saw %d requests, want %d", len(seen), len(calls))
	}
	want := newRequest()
	for i, c := range calls {
		got := seen[i]
		if got.Method != http.MethodPost || got.Path != "/v1/messages" {
			t.Errorf("request %d went to %s %s", i+1, got.Method, got.Path)
		}
		// SDK v2 sends the API key as a bearer token.
		if got.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("request %d did not carry the configured key", i+1)
		}
		body := got.Body
		if body["model"] != c.model {
			t.Errorf("request %d model = %v, want %s", i+1, body["model"], c.model)
		}
		if f := path(t, body, "output_config", "effort"); f != c.effort {
			t.Errorf("request %d effort = %v, want %s", i+1, f, c.effort)
		}
		if f := path(t, body, "output_config", "format", "type"); f != "json_schema" {
			t.Errorf("request %d output_config.format.type = %v", i+1, f)
		}
		if !reflect.DeepEqual(path(t, body, "output_config", "format", "schema"), roundTrip(t, want.Schema)) {
			t.Errorf("request %d did not send the schema: %v", i+1, path(t, body, "output_config", "format"))
		}
		if body["max_tokens"] != float64(want.MaxTokens) {
			t.Errorf("request %d max_tokens = %v", i+1, body["max_tokens"])
		}

		// The fixed prefix is the cached system block; the per-call data is the user
		// message, after it, with no breakpoint of its own.
		if path(t, body, "system", 0, "text") != want.Prefix || path(t, body, "system", 0, "cache_control", "type") != "ephemeral" {
			t.Errorf("request %d system = %v, want the prefix with cache_control", i+1, body["system"])
		}
		if path(t, body, "messages", 0, "role") != "user" || path(t, body, "messages", 0, "content", 0, "text") != want.Data {
			t.Errorf("request %d messages = %v, want the per-call data as a user message", i+1, body["messages"])
		}
		if cc := path(t, body, "messages", 0, "content", 0, "cache_control"); cc != nil {
			t.Errorf("request %d put cache_control on the per-call data: %v", i+1, cc)
		}

		// Nothing else that would change behaviour or reintroduce a default.
		for _, key := range []string{"thinking", "temperature", "top_p", "top_k", "tools", "tool_choice", "fallbacks", "stream", "stop_sequences"} {
			if v, present := body[key]; present {
				t.Errorf("request %d sends %s = %v", i+1, key, v)
			}
		}
	}
}

// usageStep is one answer of a server that takes a known time and reports known usage.
type usageStep struct {
	took  time.Duration
	usage llm.Usage
	text  string
}

// newUsageServer answers each request with the next step. The time a step "takes" passes
// on the fake clock, inside the request, so the adapter's own measurement sees it.
func newUsageServer(t *testing.T, clk *clock.Fake, steps []usageStep) *capturingServer {
	t.Helper()
	return newCapturingServer(t, func(n int, w http.ResponseWriter) {
		s := steps[n-1]
		clk.Advance(s.took)
		writeJSON(w, http.StatusOK, messageJSON(t, s.text, "end_turn", s.usage))
	})
}

// Covers: FR-LLM-01
func TestAnthropicAdapter_RecordsUsageAndLatencyPerAttempt(t *testing.T) {
	steps := []usageStep{
		{1250 * time.Millisecond, llm.Usage{InputTokens: 120, CacheCreationInputTokens: 3000, CacheReadInputTokens: 0, OutputTokens: 57}, `{"n":1}`},
		{340 * time.Millisecond, llm.Usage{InputTokens: 140, CacheCreationInputTokens: 0, CacheReadInputTokens: 3000, OutputTokens: 61}, `{"n":3}`},
	}

	t.Run("the adapter reports usage and latency of every call", func(t *testing.T) {
		clk := clock.NewFake(epoch)
		client := newClient(t, newUsageServer(t, clk, steps).Server, 2, clk)
		for i, s := range steps {
			resp, err := client.Complete(context.Background(), newRequest())
			if err != nil {
				t.Fatalf("Complete %d: %v", i+1, err)
			}
			if resp.Usage != s.usage {
				t.Errorf("call %d usage = %+v, want %+v", i+1, resp.Usage, s.usage)
			}
			if resp.Latency != s.took {
				t.Errorf("call %d latency = %v, want %v", i+1, resp.Latency, s.took)
			}
		}
	})

	t.Run("each attempt record of the repair loop carries its own", func(t *testing.T) {
		clk := clock.NewFake(epoch)
		client := newClient(t, newUsageServer(t, clk, steps).Server, 2, clk)
		// The first answer is rejected, the second accepted.
		gen, err := llm.NewGenerator(llm.Options{
			Client:       client,
			Clock:        clk,
			Logger:       slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
			StageTimeout: time.Hour,
		})
		if err != nil {
			t.Fatalf("NewGenerator: %v", err)
		}
		res, err := gen.Generate(context.Background(), llm.Task{
			Request:        newRequest(),
			AttemptTimeout: 30 * time.Second,
			Validate: func(raw []byte) []llm.FieldError {
				if string(raw) == `{"n":3}` {
					return nil
				}
				return []llm.FieldError{{Field: "n", Message: "must be 3"}}
			},
		})
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		if len(res.Attempts) != len(steps) {
			t.Fatalf("%d attempt records, want %d", len(res.Attempts), len(steps))
		}
		for i, a := range res.Attempts {
			if a.Usage != steps[i].usage || a.Latency != steps[i].took {
				t.Errorf("attempt %d usage %+v, latency %v; want %+v, %v", i+1, a.Usage, a.Latency, steps[i].usage, steps[i].took)
			}
		}
	})
}

// Covers: EVAL-01, FR-LLM-01
func TestAnthropicAdapter_MarksFixedPrefixWithCacheControl(t *testing.T) {
	srv := newCapturingServer(t, func(_ int, w http.ResponseWriter) {
		writeJSON(w, http.StatusOK, messageJSON(t, `{"answer":"ok"}`, "end_turn", llm.Usage{InputTokens: 10, OutputTokens: 5}))
	})
	client := newClient(t, srv.Server, 0, clock.NewFake(epoch))

	// Two briefs, and a repair attempt that appends its notice to the data: the cached
	// prefix must be the same bytes on all three, so the second and third read it.
	first, second, repair := newRequest(), newRequest(), newRequest()
	second.Data = "<brief>another brief</brief>"
	repair.Data = second.Data + "\n\n<validation_errors>\n- n: must be 3\n</validation_errors>"
	for _, req := range []llm.Request{first, second, repair} {
		resp, err := client.Complete(context.Background(), req)
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		// The served model is read from the answer, so the eval can check it.
		if resp.Model != "claude-opus-5-5" {
			t.Errorf("served model = %q", resp.Model)
		}
	}
	// Stream builds its request with the same params function as Complete, so the
	// marking holds for the streamed content call too.
	seen := srv.captures()
	if len(seen) != 3 {
		t.Fatalf("the server saw %d requests, want 3", len(seen))
	}
	for i, c := range seen {
		system, ok := c.Body["system"].([]any)
		if !ok || len(system) != 1 {
			t.Fatalf("request %d: system = %v, want one block", i+1, c.Body["system"])
		}
		if path(t, system, 0, "text") != first.Prefix || path(t, system, 0, "cache_control", "type") != "ephemeral" {
			t.Errorf("request %d: system = %v, want the fixed prefix marked for the cache", i+1, system)
		}
		if cc := path(t, c.Body, "messages", 0, "content", 0, "cache_control"); cc != nil {
			t.Errorf("request %d marked the per-call data: %v", i+1, cc)
		}
		if _, ok := c.Body["cache_control"]; ok {
			t.Errorf("request %d uses top-level automatic caching, which would mark the data", i+1)
		}
	}
}

// Covers: FR-LLM-01, FR-LLM-03
func TestAnthropicAdapter_UsesConfiguredRetriesAndTimeout(t *testing.T) {
	// The SDK's default is 2 retries (3 requests). Whatever is configured is what the
	// server must see. Retry-After-Ms keeps the SDK's backoff to a millisecond.
	for _, retries := range []int{0, 1, 3} {
		t.Run("retries="+strconv.Itoa(retries), func(t *testing.T) {
			srv := newCapturingServer(t, func(_ int, w http.ResponseWriter) {
				w.Header().Set("Retry-After-Ms", "1")
				writeJSON(w, http.StatusServiceUnavailable, []byte(`{"type":"error","error":{"type":"api_error","message":"BODY-SENTINEL"}}`))
			})
			client := newClient(t, srv.Server, retries, clock.NewFake(epoch))

			_, err := client.Complete(context.Background(), newRequest())
			apiErr, ok := errors.AsType[*llm.APIError](err)
			if !ok || apiErr.Status != http.StatusServiceUnavailable {
				t.Fatalf("error = %v, want *llm.APIError with status 503", err)
			}
			if bytes.Contains([]byte(err.Error()), []byte("BODY-SENTINEL")) {
				t.Errorf("the error carries the response body: %v", err)
			}
			seen := srv.captures()
			if len(seen) != 1+retries {
				t.Fatalf("the server saw %d requests, want %d (1 + %d retries)", len(seen), 1+retries, retries)
			}
			// The SDK numbers its own retries, so the server can tell a retry from a new call.
			for i, c := range seen {
				if got := c.Header.Get("X-Stainless-Retry-Count"); got != strconv.Itoa(i) {
					t.Errorf("request %d has retry count %q, want %d", i+1, got, i)
				}
			}
		})
	}

	t.Run("the request timeout is the attempt's deadline, not the SDK's ten minutes", func(t *testing.T) {
		srv := newCapturingServer(t, func(_ int, w http.ResponseWriter) {
			writeJSON(w, http.StatusOK, messageJSON(t, `{}`, "end_turn", llm.Usage{}))
		})
		client := newClient(t, srv.Server, 2, clock.NewFake(epoch))
		req := newRequest()
		req.Timeout = 7 * time.Second
		if _, err := client.Complete(context.Background(), req); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		// The SDK reports the timeout it applies to the request in this header.
		if got := srv.captures()[0].Header.Get("X-Stainless-Timeout"); got != "7" {
			t.Errorf("X-Stainless-Timeout = %q, want 7", got)
		}
	})

	t.Run("a model that does not answer ends the call at the deadline", func(t *testing.T) {
		var served atomic.Int32
		hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			served.Add(1)
			// The server notices a client that went away only after the request body
			// has been read, so read it, or Close would wait for this handler forever.
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		}))
		t.Cleanup(hang.Close)
		client := newClient(t, hang, 2, clock.NewFake(epoch))
		req := newRequest()
		req.Timeout = 300 * time.Millisecond

		var err error
		llmtest.Within(t, 5*time.Second, "the 300 ms call deadline did not end a request the server never answers", func(ctx context.Context) {
			_, err = client.Complete(ctx, req)
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded", err)
		}
		// The deadline spans the retries: the first request used it all.
		if n := served.Load(); n != 1 {
			t.Errorf("the server saw %d requests, want 1", n)
		}
	})

	t.Run("a request without a timeout is refused", func(t *testing.T) {
		srv := newCapturingServer(t, func(_ int, w http.ResponseWriter) {
			writeJSON(w, http.StatusOK, messageJSON(t, `{}`, "end_turn", llm.Usage{}))
		})
		client := newClient(t, srv.Server, 2, clock.NewFake(epoch))
		req := newRequest()
		req.Timeout = 0
		if _, err := client.Complete(context.Background(), req); err == nil {
			t.Error("Complete accepted a request with no timeout")
		}
		if n := len(srv.captures()); n != 0 {
			t.Errorf("a refused request still reached the server (%d requests)", n)
		}
	})

	t.Run("the adapter is built from its options alone", func(t *testing.T) {
		clk := clock.NewFake(epoch)
		for name, o := range map[string]anthropic.Options{
			"no key":           {Clock: clk},
			"no clock":         {APIKey: config.NewSecret(testKey)},
			"negative retries": {APIKey: config.NewSecret(testKey), Clock: clk, MaxRetries: -1},
			"bad base URL":     {APIKey: config.NewSecret(testKey), Clock: clk, BaseURL: "not a url"},
		} {
			if _, err := anthropic.New(o); err == nil {
				t.Errorf("%s: New accepted the options", name)
			}
		}
	})
}
