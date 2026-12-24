package anthropic_test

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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// sse writes one server-sent event, as the Messages API streams them.
func sse(w io.Writer, event string, data map[string]any) {
	data["type"] = event
	b, _ := json.Marshal(data)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// streamStart writes the events before the answer's text: the message, and a thinking
// block, which comes first on these models and must not reach onText.
func streamStart(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	sse(w, "message_start", map[string]any{"message": map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5", "content": []any{},
		"stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 1200, "cache_read_input_tokens": 900, "cache_creation_input_tokens": 0, "output_tokens": 1},
	}})
	sse(w, "content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
	sse(w, "content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "THINKING TEXT"}})
	sse(w, "content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "signature_delta", "signature": "sig"}})
	sse(w, "content_block_stop", map[string]any{"index": 0})
	sse(w, "content_block_start", map[string]any{"index": 1, "content_block": map[string]any{"type": "text", "text": ""}})
}

func textDelta(w http.ResponseWriter, text string) {
	sse(w, "content_block_delta", map[string]any{"index": 1, "delta": map[string]any{"type": "text_delta", "text": text}})
}

func streamEnd(w http.ResponseWriter, stop string, outputTokens int) {
	sse(w, "content_block_stop", map[string]any{"index": 1})
	sse(w, "message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": outputTokens}})
	sse(w, "message_stop", map[string]any{})
}

// rawServer keeps the raw body of the last request and answers with respond. The body
// is handed over through a lock: the handler runs on the server's goroutine.
func rawServer(t *testing.T, respond func(w http.ResponseWriter)) (*httptest.Server, func() []byte) {
	t.Helper()
	var mu sync.Mutex
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		raw = body
		mu.Unlock()
		respond(w)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []byte {
		mu.Lock()
		defer mu.Unlock()
		return raw
	}
}

const answer = `{"sms":{"body":"Merhaba {{first_name}}, %30 indirim!"},"email":{"subject":"Kaçırma","body":"Satır 1\nSatır 2"}}`

// pieces cuts s into pieces of n characters. The API sends each piece as a JSON string,
// so a piece always holds whole characters (unlike the scripted client's byte pieces).
func pieces(s string, n int) []string {
	r := []rune(s)
	var out []string
	for len(r) > n {
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	return append(out, string(r))
}

func contentRequest() llm.Request {
	req := newRequest()
	req.Stage, req.Schema = llm.StageContent, content.Schema()
	return req
}

// Covers: FR-CNT-09, FR-LLM-01
func TestAnthropicAdapter_SendsContentSchemaInStreamOrder(t *testing.T) {
	srv, raw := rawServer(t, func(w http.ResponseWriter) {
		streamStart(w)
		textDelta(w, answer)
		streamEnd(w, "end_turn", 40)
	})
	if _, err := newClient(t, srv, 0, clock.NewFake(epoch)).Stream(t.Context(), contentRequest(), nil); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	body := string(raw())
	if !strings.Contains(body, `"stream":true`) {
		t.Errorf("the request does not stream: %s", body)
	}
	// Go would sort map keys (email before sms, body before subject); the schema keeps the
	// stream order, which structured outputs follow.
	order := []string{`"sms":`, `"email":`, `"subject":`, `"body":{"type":"string"}}`}
	at := strings.Index(body, `"format":`)
	for _, key := range order {
		i := strings.Index(body[at:], key)
		if at < 0 || i < 0 {
			t.Fatalf("the schema lacks %s after the previous key: %s", key, body)
		}
		at += i
	}
}

// Covers: FR-CNT-09, FR-LLM-01
func TestAnthropicAdapter_StreamsAnswerTextAndRecordsUsage(t *testing.T) {
	// The answer takes 2.5 s on the fake clock, from the request to the last event.
	clk := clock.NewFake(epoch)
	srv, _ := rawServer(t, func(w http.ResponseWriter) {
		streamStart(w)
		for _, p := range pieces(answer, 5) {
			textDelta(w, p)
		}
		clk.Advance(2500 * time.Millisecond)
		streamEnd(w, "end_turn", 87)
	})
	var got []string
	resp, err := newClient(t, srv, 0, clk).Stream(t.Context(), contentRequest(), func(s string) { got = append(got, s) })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if strings.Join(got, "") != answer || len(got) < 2 {
		t.Fatalf("onText got %q", got)
	}
	if resp.Text != answer || resp.StopReason != llm.StopEndTurn {
		t.Fatalf("response %q, stop %q", resp.Text, resp.StopReason)
	}
	if want := (llm.Usage{InputTokens: 1200, CacheReadInputTokens: 900, OutputTokens: 87}); resp.Usage != want {
		t.Fatalf("usage %+v, want %+v", resp.Usage, want)
	}
	if resp.Latency != 2500*time.Millisecond {
		t.Fatalf("latency %v, want 2.5s", resp.Latency)
	}
}

// Covers: FR-LLM-01, FR-CNT-09
// The 5.6 models can write an unfinished JSON block before the answer. The answer is the
// last text block alone, and the text shown while streaming comes from one block only, so
// two of them never run together.
func TestAnthropicAdapter_ReadsTheAnswerFromTheLastTextBlock(t *testing.T) {
	const unfinished = `{"sms":{"body":"Yarım`

	t.Run("plain", func(t *testing.T) {
		srv, _ := rawServer(t, func(w http.ResponseWriter) {
			body, _ := json.Marshal(map[string]any{
				"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-6",
				"content": []any{
					map[string]any{"type": "thinking", "thinking": "", "signature": "sig"},
					map[string]any{"type": "text", "text": unfinished},
					map[string]any{"type": "text", "text": answer},
				},
				"stop_reason": "end_turn", "stop_sequence": nil,
				"usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
			})
			writeJSON(w, http.StatusOK, body)
		})
		resp, err := newClient(t, srv, 0, clock.NewFake(epoch)).Complete(t.Context(), contentRequest())
		if err != nil || resp.Text != answer {
			t.Fatalf("answer %q, error %v; want the last block alone", resp.Text, err)
		}
	})

	for name, tc := range map[string]struct{ first, shown string }{
		"streamed after an unfinished block": {unfinished, unfinished},
		"streamed after an empty block":      {"", answer},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := rawServer(t, func(w http.ResponseWriter) {
				streamStart(w)
				textDelta(w, tc.first)
				sse(w, "content_block_stop", map[string]any{"index": 1})
				sse(w, "content_block_start", map[string]any{"index": 2, "content_block": map[string]any{"type": "text", "text": ""}})
				sse(w, "content_block_delta", map[string]any{"index": 2, "delta": map[string]any{"type": "text_delta", "text": answer}})
				sse(w, "content_block_stop", map[string]any{"index": 2})
				sse(w, "message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 40}})
				sse(w, "message_stop", map[string]any{})
			})
			var shown string
			resp, err := newClient(t, srv, 0, clock.NewFake(epoch)).Stream(t.Context(), contentRequest(), func(s string) { shown += s })
			if err != nil || resp.Text != answer {
				t.Fatalf("answer %q, error %v; want the last block alone", resp.Text, err)
			}
			if shown != tc.shown {
				t.Errorf("onText got %q, want %q", shown, tc.shown)
			}
		})
	}
}

// Covers: FR-CNT-09, FR-CNT-08
// A stream that breaks after it started is not retried: the SDK retries only until the
// response starts. Whether the API sends an error event or the connection drops, the
// stage ends with llm_unavailable after one request, and no repair attempt is made.
func TestContentStream_UpstreamBreakEndsWithUnavailable(t *testing.T) {
	breaks := map[string]func(w http.ResponseWriter){
		"error event": func(w http.ResponseWriter) {
			sse(w, "error", map[string]any{"error": map[string]any{"type": "overloaded_error", "message": "Overloaded"}})
		},
		"dropped connection": func(w http.ResponseWriter) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		},
	}
	for name, breakOff := range breaks {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			srv, _ := rawServer(t, func(w http.ResponseWriter) {
				requests.Add(1)
				streamStart(w)
				textDelta(w, answer[:30])
				breakOff(w)
			})
			clk := clock.NewFake(epoch)
			gen, err := llm.NewGenerator(llm.Options{
				Client: newClient(t, srv, 2, clk), Clock: clk,
				Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), StageTimeout: time.Minute,
			})
			if err != nil {
				t.Fatal(err)
			}
			var deltas string
			res, err := gen.GenerateStream(t.Context(), llm.Task{
				Request: contentRequest(), AttemptTimeout: 30 * time.Second,
				Validate: func([]byte) []llm.FieldError { return nil },
			}, func(e llm.Event) {
				if e.Kind == llm.EventDelta {
					deltas += e.Delta.Text
				}
			})
			if llm.CodeOf(err) != llm.CodeUnavailable {
				t.Fatalf("error %v, want %s", err, llm.CodeUnavailable)
			}
			if len(res.Attempts) != 1 || requests.Load() != 1 {
				t.Fatalf("%d attempts and %d requests, want 1 and 1: a broken stream must not be retried", len(res.Attempts), requests.Load())
			}
			if !strings.HasPrefix(answer, `{"sms":{"body":"`+deltas) || deltas == "" {
				t.Fatalf("deltas before the break: %q", deltas)
			}
		})
	}
}

// Covers: FR-LLM-03, FR-CNT-09
// Only the call's own deadline ends a stream that goes silent. The SDK would end it after
// 5 minutes (v2.21.0 and later), less than the longest LLM_CONTENT_TIMEOUT, so the
// adapter turns that limit off (D-11). The minutes pass on synctest's fake clock, over
// httptest's in-memory network.
func TestAnthropicAdapter_OnlyTheCallDeadlineEndsASilentStream(t *testing.T) {
	const deadline = 10 * time.Minute // the longest LLM_CONTENT_TIMEOUT
	const sdkIdleLimit = 5 * time.Minute

	// stream runs one call against a server that sends the first half of the answer and
	// goes silent, then the rest. It returns the answer, how long the call took, the number
	// of requests and the error.
	stream := func(t *testing.T, silence time.Duration) (llm.Response, time.Duration, int32, error) {
		t.Helper()
		var requests atomic.Int32
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			streamStart(w)
			textDelta(w, answer[:30])
			select {
			case <-time.After(silence):
			case <-r.Context().Done():
				return
			}
			textDelta(w, answer[30:])
			streamEnd(w, "end_turn", 40)
		}))
		// The adapter's own http.Client uses the default transport, so for this test that
		// is the one that reaches the in-memory server. No test here runs in parallel.
		original := http.DefaultTransport
		http.DefaultTransport = srv.Client().Transport
		defer func() { http.DefaultTransport = original }()

		req := contentRequest()
		req.Timeout = deadline
		clk := clock.System{} // inside the bubble, the fake time
		started := clk.Now()
		resp, err := newClient(t, srv, 2, clk).Stream(t.Context(), req, nil)
		return resp, clk.Now().Sub(started), requests.Load(), err
	}

	t.Run("a pause past the SDK's limit does not end it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			resp, took, _, err := stream(t, sdkIdleLimit+time.Minute)
			if err != nil || resp.Text != answer {
				t.Fatalf("answer %q, error %v after %v; want the whole answer", resp.Text, err, took)
			}
		})
	})

	t.Run("the deadline does", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, took, requests, err := stream(t, time.Hour)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("error = %v, want context.DeadlineExceeded", err)
			}
			if took != deadline || requests != 1 {
				t.Errorf("the call ended after %v and %d requests, want %v and 1", took, requests, deadline)
			}
		})
	})
}
