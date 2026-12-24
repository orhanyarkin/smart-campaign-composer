package llm_test

// These tests run the repair loop over the real Anthropic adapter and an httptest
// server, so they count HTTP requests: what the SDK retries inside an attempt, and what
// the loop starts as a new attempt (FR-LLM-01, FR-LLM-03, FR-CNT-08, NFR-REL-05). No test
// here needs a key or a network.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

// reply is one scripted HTTP answer.
type reply struct {
	status int
	// text is the model text of a 200 answer.
	text string
	// stop is the stop_reason of a 200 answer; empty means end_turn.
	stop string
}

func answer(text string) reply { return reply{status: http.StatusOK, text: text} }
func httpErr(code int) reply   { return reply{status: code} }

// llmServer plays one reply per request, in order; once the script is used up it
// repeats the last reply. It counts the requests and keeps their retry counts.
type llmServer struct {
	*httptest.Server
	mu         sync.Mutex
	script     []reply
	retryCount []string
	served200  int
}

func newLLMServer(t *testing.T, script ...reply) *llmServer {
	t.Helper()
	s := &llmServer{script: script}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		n := len(s.retryCount)
		s.retryCount = append(s.retryCount, r.Header.Get("X-Stainless-Retry-Count"))
		rep := s.script[min(n, len(s.script)-1)]
		if rep.status == http.StatusOK {
			s.served200++
		}
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if rep.status != http.StatusOK {
			// A millisecond of backoff instead of the SDK's half second.
			w.Header().Set("Retry-After-Ms", "1")
			w.WriteHeader(rep.status)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"api_error","message":"BODY-SENTINEL"}}`))
			return
		}
		stop := rep.stop
		if stop == "" {
			stop = "end_turn"
		}
		body, err := json.Marshal(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"content":     []any{map[string]any{"type": "text", "text": rep.text}},
			"stop_reason": stop, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0},
		})
		if err != nil {
			t.Errorf("marshal: %v", err)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *llmServer) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.retryCount)
}

func (s *llmServer) retryCounts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.retryCount...)
}

func (s *llmServer) billed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.served200
}

// httpHarness is a Generator over the real adapter.
type httpHarness struct {
	gen  *llm.Generator
	logs *bytes.Buffer
}

func newHTTPHarness(t *testing.T, baseURL string, retries int, stageTimeout time.Duration) *httpHarness {
	t.Helper()
	clk := clock.System{}
	client, err := anthropic.New(anthropic.Options{
		APIKey:     config.NewSecret("test-key-that-no-service-accepts"),
		MaxRetries: retries,
		Clock:      clk,
		BaseURL:    baseURL,
	})
	if err != nil {
		t.Fatalf("anthropic.New: %v", err)
	}
	logs := &bytes.Buffer{}
	gen, err := llm.NewGenerator(llm.Options{
		Client:       client,
		Clock:        clk,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
		StageTimeout: stageTimeout,
	})
	if err != nil {
		t.Fatalf("NewGenerator: %v", err)
	}
	return &httpHarness{gen: gen, logs: logs}
}

// rejectAll finds a problem with every answer except {"n":3}, and counts the answers.
type rejectAll struct{ calls atomic.Int32 }

func (v *rejectAll) validate(raw []byte) []llm.FieldError {
	v.calls.Add(1)
	if string(raw) == `{"n":3}` {
		return nil
	}
	return []llm.FieldError{{Field: "n", Message: "n must be 3"}}
}

// Covers: FR-LLM-01
func TestGeneration_HTTPRequestsPerStageAreBounded(t *testing.T) {
	for _, retries := range []int{0, 1, 2, 3} {
		bound := llm.MaxAttempts * (1 + retries)

		t.Run(fmt.Sprintf("worst case with %d retries", retries), func(t *testing.T) {
			// Every attempt is retried to its limit and then answers with a bad answer:
			// 429 or 5xx on each try but the last, then a 200 that the validator rejects.
			var script []reply
			for range llm.MaxAttempts {
				for r := range retries {
					script = append(script, httpErr([]int{http.StatusServiceUnavailable, http.StatusTooManyRequests, 529}[r%3]))
				}
				script = append(script, answer(`{"n":0}`))
			}
			srv := newLLMServer(t, script...)
			v := &rejectAll{}
			h := newHTTPHarness(t, srv.URL, retries, time.Minute)

			res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
			if llm.CodeOf(err) != llm.CodeGenerationFailed {
				t.Fatalf("error = %v, want generation_failed", err)
			}
			if got := srv.requests(); got != bound {
				t.Errorf("the stage made %d HTTP requests, want exactly the bound 3 × (1 + %d) = %d", got, retries, bound)
			}
			// At most three answers are billed, whatever the retries did.
			if got := srv.billed(); got != llm.MaxAttempts || len(res.Attempts) != llm.MaxAttempts || int(v.calls.Load()) != llm.MaxAttempts {
				t.Errorf("%d answers, %d attempts, %d validations; want %d of each", got, len(res.Attempts), v.calls.Load(), llm.MaxAttempts)
			}
		})

		t.Run(fmt.Sprintf("an LLM that keeps failing with %d retries", retries), func(t *testing.T) {
			// Nothing but 5xx. The stage stops after one attempt's retries; it does not
			// start a second attempt, which would exceed the bound.
			srv := newLLMServer(t, httpErr(http.StatusServiceUnavailable))
			h := newHTTPHarness(t, srv.URL, retries, time.Minute)

			_, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, (&rejectAll{}).validate))
			if llm.CodeOf(err) != llm.CodeUnavailable {
				t.Fatalf("error = %v, want llm_unavailable", err)
			}
			if got := srv.requests(); got != 1+retries || got > bound {
				t.Errorf("the stage made %d HTTP requests, want %d (one attempt's retries)", got, 1+retries)
			}
		})
	}
}

// Covers: FR-LLM-03
func TestGeneration_TimeoutReturnsControlledError(t *testing.T) {
	var served atomic.Int32
	hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		served.Add(1)
		// The server notices a client that went away only after the request body has
		// been read, so read it, or Close would wait for this handler forever.
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done() // the model never answers; the client gives up
	}))
	t.Cleanup(hang.Close)
	h := newHTTPHarness(t, hang.URL, 2, time.Minute)
	v := &rejectAll{}

	task := newTask(llm.StageAudience, v.validate)
	task.AttemptTimeout = 300 * time.Millisecond
	var res llm.Result
	var err error
	llmtest.Within(t, 5*time.Second, "the 300 ms attempt deadline did not end a call the server never answers", func(ctx context.Context) {
		res, err = h.gen.Generate(ctx, task)
	})

	if got := llm.CodeOf(err); got != llm.CodeTimeout {
		t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeTimeout)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the error does not wrap context.DeadlineExceeded: %v", err)
	}
	// A timeout ends the stage: one attempt, one request, nothing validated, no output.
	if len(res.Attempts) != 1 || res.Attempts[0].Outcome != llm.OutcomeError || res.Attempts[0].Reason != llm.ReasonTimeout {
		t.Errorf("attempts = %+v", res.Attempts)
	}
	if served.Load() != 1 || v.calls.Load() != 0 || res.Output != nil {
		t.Errorf("%d requests, %d validations, output %q", served.Load(), v.calls.Load(), res.Output)
	}
}

// Covers: FR-LLM-03
func TestGeneration_SDKRetriesShareTheAttemptDeadline(t *testing.T) {
	// Every request fails with 529 and asks the SDK to wait 400 ms. With 2 retries and a
	// 700 ms attempt deadline: the first request is at 0 ms, the first retry at 400 ms,
	// and the second retry would be at 800 ms. If each retry had a deadline of its own,
	// it would be sent. Under one deadline for the attempt it is not.
	var served atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		served.Add(1)
		w.Header().Set("Retry-After-Ms", "400")
		w.WriteHeader(529)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`))
	}))
	t.Cleanup(srv.Close)
	h := newHTTPHarness(t, srv.URL, 2, time.Minute)

	task := newTask(llm.StageContent, (&rejectAll{}).validate)
	task.AttemptTimeout = 700 * time.Millisecond
	res, err := h.gen.Generate(context.Background(), task)

	if got := llm.CodeOf(err); got != llm.CodeTimeout {
		t.Fatalf("error code = %q (%v), want %q: the retries ran out of the attempt's time", got, err, llm.CodeTimeout)
	}
	if got := served.Load(); got != 2 {
		t.Errorf("the server saw %d requests, want 2: the third try is past the deadline", got)
	}
	if len(res.Attempts) != 1 {
		t.Errorf("%d attempts; the SDK's retries must not start repair attempts", len(res.Attempts))
	}
}

// Covers: FR-CNT-08
func TestGeneration_TransportErrorsDoNotConsumeRepairAttempts(t *testing.T) {
	// Attempt 1 has two failed tries (529, 429) before its answer; attempt 2 has one
	// (500). Three transport errors in all. Three repair attempts are still available,
	// and the third answer is the valid one.
	srv := newLLMServer(t,
		httpErr(529), httpErr(http.StatusTooManyRequests), answer(`{"n":1}`),
		httpErr(http.StatusInternalServerError), answer(`{"n":2}`),
		answer(`{"n":3}`),
	)
	v := &rejectAll{}
	h := newHTTPHarness(t, srv.URL, 2, time.Minute)

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(res.Output) != `{"n":3}` {
		t.Errorf("Output = %q, want the third answer", res.Output)
	}
	if len(res.Attempts) != 3 || v.calls.Load() != 3 {
		t.Errorf("%d attempts and %d validations, want 3 of each", len(res.Attempts), v.calls.Load())
	}
	// The SDK numbers its retries; each attempt starts again at 0.
	want := []string{"0", "1", "2", "0", "1", "0"}
	if got := srv.retryCounts(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("retry counts of the 6 requests = %v, want %v", got, want)
	}
}

// Covers: NFR-REL-05
func TestGeneration_LLMUnavailableReturnsControlledError(t *testing.T) {
	check := func(t *testing.T, res llm.Result, err error, v *rejectAll, wantReason llm.Reason) {
		t.Helper()
		if got := llm.CodeOf(err); got != llm.CodeUnavailable {
			t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeUnavailable)
		}
		if res.Output != nil || v.calls.Load() != 0 {
			t.Errorf("output %q, %d validations; nothing may be produced", res.Output, v.calls.Load())
		}
		if len(res.Attempts) != 1 || res.Attempts[0].Outcome != llm.OutcomeError || res.Attempts[0].Reason != wantReason {
			t.Errorf("attempts = %+v, want one error attempt with reason %s", res.Attempts, wantReason)
		}
	}

	t.Run("5xx on every try", func(t *testing.T) {
		srv := newLLMServer(t, httpErr(http.StatusServiceUnavailable))
		v := &rejectAll{}
		h := newHTTPHarness(t, srv.URL, 2, time.Minute)
		res, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, v.validate))
		check(t, res, err, v, llm.ReasonUnavailable)

		apiErr, ok := errors.AsType[*llm.APIError](err)
		if !ok || apiErr.Status != http.StatusServiceUnavailable {
			t.Errorf("the error does not carry the HTTP status: %v", err)
		}
		if bytes.Contains([]byte(err.Error()), []byte("BODY-SENTINEL")) || bytes.Contains(h.logs.Bytes(), []byte("BODY-SENTINEL")) {
			t.Errorf("the response body reached the error or the log: %v", err)
		}
		if srv.requests() != 3 {
			t.Errorf("%d requests, want the first and 2 retries", srv.requests())
		}
	})

	t.Run("nothing is listening", func(t *testing.T) {
		dead := httptest.NewServer(http.NotFoundHandler())
		url := dead.URL
		dead.Close()
		v := &rejectAll{}
		h := newHTTPHarness(t, url, 0, time.Minute)
		res, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, v.validate))
		check(t, res, err, v, llm.ReasonUnavailable)
	})

	t.Run("the connection is dropped", func(t *testing.T) {
		var served atomic.Int32
		drop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			served.Add(1)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}))
		t.Cleanup(drop.Close)
		v := &rejectAll{}
		h := newHTTPHarness(t, drop.URL, 0, time.Minute)
		res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
		check(t, res, err, v, llm.ReasonUnavailable)
		if served.Load() != 1 {
			t.Errorf("%d requests, want 1 with no retries", served.Load())
		}
	})

	t.Run("429 on every try", func(t *testing.T) {
		srv := newLLMServer(t, httpErr(http.StatusTooManyRequests))
		v := &rejectAll{}
		h := newHTTPHarness(t, srv.URL, 2, time.Minute)
		res, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, v.validate))
		check(t, res, err, v, llm.ReasonUnavailable)
		if srv.requests() != 3 {
			t.Errorf("%d requests, want the first and 2 retries", srv.requests())
		}
	})

	// A server that comes back: the same generator works once the LLM is up again.
	t.Run("the LLM comes back", func(t *testing.T) {
		srv := newLLMServer(t, httpErr(http.StatusServiceUnavailable), httpErr(http.StatusServiceUnavailable), httpErr(http.StatusServiceUnavailable), answer(`{"n":3}`))
		v := &rejectAll{}
		h := newHTTPHarness(t, srv.URL, 2, time.Minute)
		if _, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate)); llm.CodeOf(err) != llm.CodeUnavailable {
			t.Fatalf("first stage: %v, want llm_unavailable", err)
		}
		res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
		if err != nil || string(res.Output) != `{"n":3}` {
			t.Errorf("second stage: output %q, error %v", res.Output, err)
		}
	})
}

// Covers: FR-CNT-08, NFR-REL-05
// A client error that a retry does not fix (a wrong key, model or setting) is not
// "unavailable": the stage ends at once with llm_rejected, so the screen does not tell
// the marketer to try again later (the code tour's B1).
func TestGeneration_RejectedRequestEndsWithLLMRejectedAndIsNotRetried(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := newLLMServer(t, httpErr(status))
			v := &rejectAll{}
			h := newHTTPHarness(t, srv.URL, 2, time.Minute)
			res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
			if got := llm.CodeOf(err); got != llm.CodeRejected {
				t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeRejected)
			}
			if res.Output != nil || v.calls.Load() != 0 {
				t.Errorf("output %q, %d validations; nothing may be produced", res.Output, v.calls.Load())
			}
			if len(res.Attempts) != 1 || res.Attempts[0].Reason != llm.ReasonRequestRejected {
				t.Errorf("attempts = %+v, want one attempt with reason %s", res.Attempts, llm.ReasonRequestRejected)
			}
			if srv.requests() != 1 {
				t.Errorf("%d requests, want 1: a %d is not retried", srv.requests(), status)
			}
			// The log names the status, so an operator can tell a key from a model.
			if want := fmt.Sprintf(`"http_status":%d`, status); !bytes.Contains(h.logs.Bytes(), []byte(want)) {
				t.Errorf("the attempt's log line lacks %s:\n%s", want, h.logs.String())
			}
		})
	}
}

// Covers: FR-CNT-08, FR-LLM-01
// The SDK also retries a 408, a 409 and a connection that drops before any answer (D-11),
// inside one attempt. When the retries run out the stage ends with llm_unavailable: a 408
// or a 409 is a 4xx, but not a rejected request.
func TestGeneration_RetriesTimeoutConflictAndDroppedConnection(t *testing.T) {
	const retries = 1
	for _, tc := range []struct {
		name   string
		status int // 0: the server closes the connection without an answer
	}{
		{"408", http.StatusRequestTimeout},
		{"409", http.StatusConflict},
		{"dropped connection", 0},
	} {
		// server fails the first `failures` requests and hands the rest to a server that
		// answers. It returns the retry counts the SDK put on the failed requests.
		server := func(t *testing.T, failures int) (string, func() []string) {
			t.Helper()
			var mu sync.Mutex
			var failed []string
			healthy := newLLMServer(t, answer(`{"n":3}`))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				fail := len(failed) < failures
				if fail {
					failed = append(failed, r.Header.Get("X-Stainless-Retry-Count"))
				}
				mu.Unlock()
				switch {
				case !fail:
					healthy.Config.Handler.ServeHTTP(w, r)
				case tc.status == 0:
					// With no answer there is no Retry-After-Ms: the SDK waits about half a second.
					if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
						_ = conn.Close()
					}
				default:
					w.Header().Set("Retry-After-Ms", "1")
					w.WriteHeader(tc.status)
				}
			}))
			t.Cleanup(srv.Close)
			return srv.URL, func() []string {
				mu.Lock()
				defer mu.Unlock()
				return append([]string(nil), failed...)
			}
		}

		t.Run(tc.name+", then an answer", func(t *testing.T) {
			url, failed := server(t, 1)
			h := newHTTPHarness(t, url, retries, time.Minute)
			res, err := h.gen.Generate(t.Context(), newTask(llm.StageContent, (&rejectAll{}).validate))
			if err != nil || string(res.Output) != `{"n":3}` {
				t.Fatalf("output %q, error %v; want the answer of the retry", res.Output, err)
			}
			if len(res.Attempts) != 1 || len(failed()) != 1 {
				t.Errorf("%d attempts and %d failed requests, want 1 and 1: a retry is not a repair attempt", len(res.Attempts), len(failed()))
			}
		})

		for _, mode := range []string{"plain", "streamed"} {
			t.Run(tc.name+" on every try, "+mode, func(t *testing.T) {
				url, failed := server(t, 1000)
				h := newHTTPHarness(t, url, retries, time.Minute)
				task := newTask(llm.StageContent, (&rejectAll{}).validate)

				var res llm.Result
				var err error
				if mode == "streamed" {
					res, err = h.gen.GenerateStream(t.Context(), task, nil)
				} else {
					res, err = h.gen.Generate(t.Context(), task)
				}
				if got := llm.CodeOf(err); got != llm.CodeUnavailable {
					t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeUnavailable)
				}
				if got := failed(); fmt.Sprint(got) != "[0 1]" {
					t.Errorf("retry counts of the requests = %v, want [0 1]: the first request and %d retry", got, retries)
				}
				if len(res.Attempts) != 1 || res.Attempts[0].Reason != llm.ReasonUnavailable || res.Attempts[0].HTTPStatus != tc.status {
					t.Errorf("attempts = %+v, want one with reason %s and status %d", res.Attempts, llm.ReasonUnavailable, tc.status)
				}
			})
		}
	}
}

// Covers: FR-CNT-08, FR-LLM-01
// An error answer whose body is cut off by a dropped connection counts by its status
// (the SDK since v2.21.0, D-11): a 400 ends the stage with llm_rejected after one
// request, and a 503 is retried like any other. Before, both counted as a connection
// error, so the 400 was sent again and ended with llm_unavailable.
func TestGeneration_CutOffErrorBodyCountsByItsStatus(t *testing.T) {
	const retries = 2
	for _, tc := range []struct {
		status   int
		requests int32
		code     llm.Code
		reason   llm.Reason
	}{
		{http.StatusBadRequest, 1, llm.CodeRejected, llm.ReasonRequestRejected},
		{http.StatusServiceUnavailable, 1 + retries, llm.CodeUnavailable, llm.ReasonUnavailable},
	} {
		for _, mode := range []string{"plain", "streamed"} {
			t.Run(fmt.Sprintf("%d %s", tc.status, mode), func(t *testing.T) {
				var served atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					served.Add(1)
					// More bytes promised than sent: the server closes the connection, and
					// the body ends early.
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Length", "500")
					w.Header().Set("Retry-After-Ms", "1")
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"type":"error"`))
				}))
				t.Cleanup(srv.Close)
				h := newHTTPHarness(t, srv.URL, retries, time.Minute)
				task := newTask(llm.StageContent, (&rejectAll{}).validate)

				var res llm.Result
				var err error
				if mode == "streamed" {
					res, err = h.gen.GenerateStream(t.Context(), task, nil)
				} else {
					res, err = h.gen.Generate(t.Context(), task)
				}
				if got := llm.CodeOf(err); got != tc.code {
					t.Fatalf("error code = %q (%v), want %q", got, err, tc.code)
				}
				if got := served.Load(); got != tc.requests {
					t.Errorf("the server saw %d requests, want %d", got, tc.requests)
				}
				if len(res.Attempts) != 1 || res.Attempts[0].Reason != tc.reason || res.Attempts[0].HTTPStatus != tc.status {
					t.Errorf("attempts = %+v, want one with reason %s and status %d", res.Attempts, tc.reason, tc.status)
				}
			})
		}
	}
}
