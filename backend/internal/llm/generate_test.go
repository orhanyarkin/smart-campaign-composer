package llm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

var epoch = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// harness is a Generator over a scripted client, with a fake clock, a log buffer and a
// private metrics registry.
type harness struct {
	clk    *clock.Fake
	logs   *bytes.Buffer
	reg    *prometheus.Registry
	client *llmtest.Scripted
	gen    *llm.Generator
}

func newHarness(t *testing.T, stageTimeout time.Duration, steps ...llmtest.Step) *harness {
	t.Helper()
	return newWrappedHarness(t, stageTimeout, func(c llm.Client) llm.Client { return c }, steps...)
}

// newWrappedHarness puts a wrapper around the scripted client, for a test that has to act
// while a call is in flight. h.client is still the scripted client under it.
func newWrappedHarness(t *testing.T, stageTimeout time.Duration, wrap func(llm.Client) llm.Client, steps ...llmtest.Step) *harness {
	t.Helper()
	h := &harness{clk: clock.NewFake(epoch), logs: &bytes.Buffer{}, reg: prometheus.NewRegistry()}
	h.client = llmtest.NewScripted(h.clk, steps...)
	gen, err := llm.NewGenerator(llm.Options{
		Client:       wrap(h.client),
		Clock:        h.clk,
		Logger:       slog.New(slog.NewJSONHandler(h.logs, nil)),
		Metrics:      llm.NewMetrics(h.reg),
		StageTimeout: stageTimeout,
	})
	if err != nil {
		t.Fatalf("NewGenerator: %v", err)
	}
	h.gen = gen
	return h
}

const (
	testPrefix  = "FIXED PREFIX: you turn a brief into JSON."
	testData    = "<brief>win back customers who did not buy</brief>"
	testTimeout = 60 * time.Second
)

func newTask(stage llm.Stage, validate llm.Validator) llm.Task {
	return llm.Task{
		Request: llm.Request{
			Stage:     stage,
			Model:     "claude-opus-5-5",
			Effort:    "medium",
			MaxTokens: 1024,
			Prefix:    testPrefix,
			Data:      testData,
			Schema:    map[string]any{"type": "object"},
		},
		AttemptTimeout: testTimeout,
		Validate:       validate,
	}
}

// numbered accepts the answer {"n":3} and rejects every other one with a problem named
// after its n, so a test can see which attempt's errors came back.
type numbered struct {
	mu   sync.Mutex
	seen []string
}

func (v *numbered) validate(raw []byte) []llm.FieldError {
	v.mu.Lock()
	v.seen = append(v.seen, string(raw))
	v.mu.Unlock()
	var a struct{ N int }
	if err := json.Unmarshal(raw, &a); err != nil {
		return []llm.FieldError{{Message: "undecodable", Kind: llm.KindSchema}}
	}
	if a.N == 3 {
		return nil
	}
	return []llm.FieldError{{Field: "n", Message: fmt.Sprintf("problem-%d", a.N)}}
}

func (v *numbered) calls() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.seen...)
}

// attemptCounts returns the non-zero scc_llm_attempts_total series, keyed
// "stage/outcome/reason".
func attemptCounts(t *testing.T, reg *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	out := map[string]float64{}
	for _, f := range families {
		if f.GetName() != "scc_llm_attempts_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			if v := m.GetCounter().GetValue(); v != 0 {
				out[labels["stage"]+"/"+labels["outcome"]+"/"+labels["reason"]] = v
			}
		}
	}
	return out
}

// Covers: FR-CNT-08
func TestGeneration_RetriesWithValidatorErrorsUpToThreeAttempts(t *testing.T) {
	h := newHarness(t, 180*time.Second,
		llmtest.Answer(`{"n":1}`), llmtest.Answer(`{"n":2}`), llmtest.Answer(`{"n":3}`))
	v := &numbered{}

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, v.validate))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(res.Output) != `{"n":3}` {
		t.Errorf("Output = %q, want the third answer", res.Output)
	}

	calls := h.client.Calls()
	if len(calls) != 3 {
		t.Fatalf("%d calls, want 3", len(calls))
	}
	// The first attempt carries only the data. Attempts 2 and 3 carry the errors of the
	// attempt before them, after the data.
	if calls[0].Data != testData {
		t.Errorf("attempt 1 data = %q, want the data alone", calls[0].Data)
	}
	for i, want := range []struct{ has, lacks string }{{"n: problem-1", "problem-2"}, {"n: problem-2", "problem-1"}} {
		data := calls[i+1].Data
		if !strings.HasPrefix(data, testData) {
			t.Errorf("attempt %d data does not start with the original data: %q", i+2, data)
		}
		if !strings.Contains(data, want.has) {
			t.Errorf("attempt %d data lacks %q: %q", i+2, want.has, data)
		}
		if strings.Contains(data, want.lacks) {
			t.Errorf("attempt %d data holds %q, an error of an older attempt: %q", i+2, want.lacks, data)
		}
	}
	// The cached prefix is the same bytes on every attempt, and so is everything else.
	for i, c := range calls {
		if c.Prefix != testPrefix {
			t.Errorf("attempt %d prefix changed: %q", i+1, c.Prefix)
		}
		if c.Model != "claude-opus-5-5" || c.Effort != "medium" || c.MaxTokens != 1024 {
			t.Errorf("attempt %d request settings changed: %+v", i+1, c)
		}
	}

	wantOutcomes := []llm.Outcome{llm.OutcomeInvalid, llm.OutcomeInvalid, llm.OutcomeValid}
	if len(res.Attempts) != 3 {
		t.Fatalf("%d attempt records, want 3", len(res.Attempts))
	}
	for i, a := range res.Attempts {
		if a.Number != i+1 || a.Outcome != wantOutcomes[i] || a.Raw != fmt.Sprintf(`{"n":%d}`, i+1) {
			t.Errorf("attempt record %d = %+v", i+1, a)
		}
	}
	if res.Attempts[0].Reason != llm.ReasonRuleViolation || len(res.Attempts[0].Errors) != 1 || res.Attempts[0].Errors[0].Field != "n" {
		t.Errorf("attempt 1 should record its rule violation: %+v", res.Attempts[0])
	}
}

// Covers: FR-CNT-08
func TestGeneration_FailsAfterThreeInvalidAttemptsWithoutSaving(t *testing.T) {
	// A fourth, valid answer is scripted: it must never be asked for.
	h := newHarness(t, 180*time.Second,
		llmtest.Answer(`{"n":1}`), llmtest.Answer(`{"n":2}`), llmtest.Answer(`{"n":4}`), llmtest.Answer(`{"n":3}`))
	v := &numbered{}

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
	if got := llm.CodeOf(err); got != llm.CodeGenerationFailed {
		t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeGenerationFailed)
	}
	if res.Output != nil {
		t.Errorf("Output = %q; unvalidated output must never be returned", res.Output)
	}
	if len(res.Attempts) != 3 || len(h.client.Calls()) != 3 || h.client.Remaining() != 1 {
		t.Errorf("attempts %d, calls %d, steps left %d; want 3, 3 and 1", len(res.Attempts), len(h.client.Calls()), h.client.Remaining())
	}
	if len(v.calls()) != 3 {
		t.Errorf("the validator saw %d answers, want 3", len(v.calls()))
	}
	for _, a := range res.Attempts {
		if a.Outcome != llm.OutcomeInvalid || a.Raw == "" {
			t.Errorf("attempt %d should be invalid and keep its raw output: %+v", a.Number, a)
		}
	}
}

// Covers: FR-CNT-08
func TestGeneration_DoesNotRetryRefusal(t *testing.T) {
	h := newHarness(t, 180*time.Second, llmtest.Refusal("I cannot help with that request"), llmtest.Answer(`{"n":3}`))
	v := &numbered{}

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, v.validate))
	if got := llm.CodeOf(err); got != llm.CodeRefused {
		t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeRefused)
	}
	if res.Output != nil {
		t.Errorf("Output = %q after a refusal", res.Output)
	}
	if n := len(h.client.Calls()); n != 1 || h.client.Remaining() != 1 {
		t.Errorf("%d calls and %d steps left; a refusal must not be retried", n, h.client.Remaining())
	}
	if len(v.calls()) != 0 {
		t.Errorf("the validator saw %v; refusal text is not an answer", v.calls())
	}
	if len(res.Attempts) != 1 || res.Attempts[0].Outcome != llm.OutcomeRefused || res.Attempts[0].Reason != llm.ReasonRefusal {
		t.Errorf("attempt records = %+v", res.Attempts)
	}
	// The message shown to the user never carries the model's words.
	if strings.Contains(err.Error(), "cannot help") {
		t.Errorf("the error carries the refusal text: %v", err)
	}
}

// Covers: FR-CNT-08
func TestGeneration_TreatsMaxTokensTruncationAsInvalid(t *testing.T) {
	// The cut-off text happens to be valid JSON that the validator would accept. It is
	// still not an answer, because the model did not finish.
	h := newHarness(t, 180*time.Second, llmtest.Truncated(`{"n":3}`), llmtest.Answer(`{"n":3}`))
	v := &numbered{}

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(res.Attempts) != 2 {
		t.Fatalf("%d attempts, want 2", len(res.Attempts))
	}
	first := res.Attempts[0]
	if first.Outcome != llm.OutcomeInvalid || first.Reason != llm.ReasonMaxTokens || first.StopReason != llm.StopMaxTokens {
		t.Errorf("attempt 1 = %+v, want invalid with reason max_tokens", first)
	}
	if got := v.calls(); len(got) != 1 {
		t.Errorf("the validator saw %v, want only the second answer", got)
	}
	if data := h.client.Calls()[1].Data; !strings.Contains(data, "cut off") {
		t.Errorf("the repair attempt does not say the answer was cut off: %q", data)
	}
	if res.Attempts[1].Outcome != llm.OutcomeValid {
		t.Errorf("attempt 2 = %+v, want valid", res.Attempts[1])
	}
}

// Covers: FR-CNT-08
func TestGeneration_RetriesAnAnswerThatStoppedOnSchemaEnforcement(t *testing.T) {
	// The 5.6 models can stop with schema_enforcement_failed: the answer may not match the
	// schema, whatever its text looks like. It is thrown away and asked for again.
	stopped := llmtest.Answer(`{"n":3}`)
	stopped.Response.StopReason = "schema_enforcement_failed"
	h := newHarness(t, 180*time.Second, stopped, llmtest.Answer(`{"n":3}`))
	v := &numbered{}

	res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, v.validate))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(res.Attempts) != 2 || res.Attempts[1].Outcome != llm.OutcomeValid {
		t.Fatalf("attempts %+v, want a second, valid one", res.Attempts)
	}
	if first := res.Attempts[0]; first.Outcome != llm.OutcomeInvalid || first.Reason != llm.ReasonUnexpectedStop {
		t.Errorf("attempt 1 = %+v, want invalid with reason %s", first, llm.ReasonUnexpectedStop)
	}
	if got := v.calls(); len(got) != 1 {
		t.Errorf("the validator saw %v, want only the second answer", got)
	}
}

// Covers: FR-CNT-08
func TestGeneration_CountsFailedAttemptsByReason(t *testing.T) {
	schemaFault := func(raw []byte) []llm.FieldError {
		if strings.Contains(string(raw), "shape") {
			return []llm.FieldError{{Field: "shape", Message: "unknown field", Kind: llm.KindSchema}}
		}
		return []llm.FieldError{{Field: "n", Message: "too long"}}
	}
	cases := []struct {
		name  string
		stage llm.Stage
		steps []llmtest.Step
		want  map[string]float64
	}{
		{
			name:  "each invalid reason once, then the attempts run out",
			stage: llm.StageAudience,
			steps: []llmtest.Step{llmtest.Answer("not json"), llmtest.Answer(`{"shape":1}`), llmtest.Answer(`{"n":1}`)},
			want: map[string]float64{
				"audience/invalid/invalid_json": 1, "audience/invalid/schema_violation": 1, "audience/invalid/rule_violation": 1,
			},
		},
		{
			name:  "truncation, then a valid answer",
			stage: llm.StageContent,
			steps: []llmtest.Step{llmtest.Truncated(`{"n":`), llmtest.Answer(`{"n":3}`)},
			want:  map[string]float64{"content/invalid/max_tokens": 1, "content/valid/none": 1},
		},
		{
			name:  "an unexpected stop reason",
			stage: llm.StageContent,
			steps: []llmtest.Step{{Response: llm.Response{Text: `{"n":3}`, StopReason: "pause_turn"}}, llmtest.Answer(`{"n":3}`)},
			want:  map[string]float64{"content/invalid/unexpected_stop": 1, "content/valid/none": 1},
		},
		{
			name:  "a refusal",
			stage: llm.StageAudience,
			steps: []llmtest.Step{llmtest.Refusal("no")},
			want:  map[string]float64{"audience/refused/refusal": 1},
		},
		{
			name:  "a timeout",
			stage: llm.StageAudience,
			steps: []llmtest.Step{llmtest.Fail(context.DeadlineExceeded)},
			want:  map[string]float64{"audience/error/timeout": 1},
		},
		{
			name:  "the LLM is unreachable",
			stage: llm.StageContent,
			steps: []llmtest.Step{llmtest.Fail(errors.New("connection refused"))},
			want:  map[string]float64{"content/error/unavailable": 1},
		},
		{
			name:  "still 529 after the SDK's retries",
			stage: llm.StageContent,
			steps: []llmtest.Step{llmtest.Fail(&llm.APIError{Status: 529})},
			want:  map[string]float64{"content/error/unavailable": 1},
		},
		{
			name:  "the API rejects the request",
			stage: llm.StageAudience,
			steps: []llmtest.Step{llmtest.Fail(&llm.APIError{Status: 400})},
			want:  map[string]float64{"audience/error/request_rejected": 1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, 180*time.Second, tc.steps...)
			_, _ = h.gen.Generate(context.Background(), newTask(tc.stage, func(raw []byte) []llm.FieldError {
				if strings.Contains(string(raw), `"n":3`) {
					return nil
				}
				return schemaFault(raw)
			}))
			if got := attemptCounts(t, h.reg); !maps.Equal(got, tc.want) {
				t.Errorf("scc_llm_attempts_total = %v, want %v", got, tc.want)
			}
		})
	}

	// The series exist at zero from the start, with fixed label sets.
	reg := prometheus.NewRegistry()
	llm.NewMetrics(reg)
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	var names []string
	for _, f := range families {
		names = append(names, f.GetName())
	}
	for _, want := range []string{"scc_llm_attempts_total", "scc_llm_request_duration_seconds"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("%s is not exposed before the first attempt (have %v)", want, names)
		}
	}
}

// Covers: FR-CNT-08
func TestGeneration_LogsSchemaViolationAsAnomalyWithoutContent(t *testing.T) {
	const rawSentinel, messageSentinel, fieldSentinel = "RAW-OUTPUT-SENTINEL", "VALIDATOR-MESSAGE-SENTINEL", "FIELD-PATH-SENTINEL"
	h := newHarness(t, 180*time.Second,
		llmtest.Answer(`{"extra":"`+rawSentinel+`"}`),      // schema violation
		llmtest.Answer("this is not JSON "+rawSentinel),    // invalid JSON
		llmtest.Answer(`{"n":1,"note":"`+rawSentinel+`"}`)) // rule violation: not an anomaly
	validate := func(raw []byte) []llm.FieldError {
		kind := llm.KindRule
		if strings.Contains(string(raw), "extra") {
			kind = llm.KindSchema
		}
		return []llm.FieldError{{Field: fieldSentinel, Message: messageSentinel + " " + rawSentinel, Kind: kind}}
	}

	_, err := h.gen.Generate(context.Background(), newTask(llm.StageAudience, validate))
	if llm.CodeOf(err) != llm.CodeGenerationFailed {
		t.Fatalf("error = %v, want generation_failed", err)
	}

	var anomalies []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(h.logs.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if rec["msg"] == "llm_output_anomaly" {
			anomalies = append(anomalies, rec)
		}
	}
	if len(anomalies) != 2 {
		t.Fatalf("%d llm_output_anomaly lines, want 2 (schema_violation and invalid_json):\n%s", len(anomalies), h.logs)
	}
	if anomalies[0]["reason"] != "schema_violation" || anomalies[1]["reason"] != "invalid_json" {
		t.Errorf("anomaly reasons = %v and %v", anomalies[0]["reason"], anomalies[1]["reason"])
	}
	if anomalies[0]["stage"] != "audience" || anomalies[0]["attempt"] != float64(1) {
		t.Errorf("anomaly does not say where it happened: %v", anomalies[0])
	}
	for _, secret := range []string{rawSentinel, messageSentinel, fieldSentinel} {
		if strings.Contains(h.logs.String(), secret) {
			t.Errorf("the log carries %q:\n%s", secret, h.logs)
		}
	}
}

// Covers: FR-LLM-03
func TestGeneration_StageTimeoutCapsTotalTimeAcrossAttempts(t *testing.T) {
	invalid := func([]byte) []llm.FieldError { return []llm.FieldError{{Message: "no"}} }

	t.Run("an attempt gets the time left in the stage when that is shorter", func(t *testing.T) {
		// 60 s attempts in a 100 s stage. The first call takes 70 s, the second 25 s.
		slow := func(d time.Duration) llmtest.Step {
			s := llmtest.Answer(`{"n":1}`)
			s.Advance = d
			return s
		}
		h := newHarness(t, 100*time.Second, slow(70*time.Second), slow(25*time.Second), slow(time.Second))

		res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, invalid))
		if llm.CodeOf(err) != llm.CodeGenerationFailed {
			t.Fatalf("error = %v, want generation_failed", err)
		}
		var budgets []time.Duration
		for _, c := range h.client.Calls() {
			budgets = append(budgets, c.Timeout)
		}
		want := []time.Duration{60 * time.Second, 30 * time.Second, 5 * time.Second}
		if fmt.Sprint(budgets) != fmt.Sprint(want) {
			t.Errorf("attempt budgets = %v, want %v (the shorter of 60 s and the time left)", budgets, want)
		}
		for i, a := range res.Attempts {
			if a.Budget != want[i] {
				t.Errorf("attempt %d record has budget %v, want %v", i+1, a.Budget, want[i])
			}
		}
	})

	t.Run("no attempt starts once the stage time is used up", func(t *testing.T) {
		slow := func(d time.Duration) llmtest.Step {
			s := llmtest.Answer(`{"n":1}`)
			s.Advance = d
			return s
		}
		h := newHarness(t, 100*time.Second, slow(60*time.Second), slow(40*time.Second), llmtest.Answer(`{"n":3}`))

		res, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, invalid))
		if got := llm.CodeOf(err); got != llm.CodeTimeout {
			t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeTimeout)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the error does not wrap context.DeadlineExceeded: %v", err)
		}
		if n := len(h.client.Calls()); n != 2 || h.client.Remaining() != 1 {
			t.Errorf("%d calls and %d steps left; the third attempt must not start", n, h.client.Remaining())
		}
		if res.Output != nil || len(res.Attempts) != 2 {
			t.Errorf("result = %+v", res)
		}
	})

	t.Run("a call that outlasts the time left in the stage is cut off at that time", func(t *testing.T) {
		// The attempt's own deadline is 60 s, but only 50 ms of the stage is left.
		h := newHarness(t, 50*time.Millisecond, llmtest.Hang(), llmtest.Answer(`{"n":3}`))
		// Hang returns only when the call's context ends, so a missing deadline would
		// block it; within turns that into a failure that names the cause.
		var res llm.Result
		var err error
		llmtest.Within(t, 2*time.Second, "the 50 ms left in the stage was not applied to the attempt's context", func(ctx context.Context) {
			res, err = h.gen.Generate(ctx, newTask(llm.StageAudience, invalid))
		})
		if got := llm.CodeOf(err); got != llm.CodeTimeout {
			t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeTimeout)
		}
		if len(res.Attempts) != 1 || res.Attempts[0].Reason != llm.ReasonTimeout || res.Attempts[0].Budget != 50*time.Millisecond || h.client.Remaining() != 1 {
			t.Errorf("attempts = %+v, steps left %d", res.Attempts, h.client.Remaining())
		}
	})
}

// cancelOnCall cancels a context when a call to the wrapped client starts.
type cancelOnCall struct {
	llm.Client
	cancel context.CancelFunc
}

func (c cancelOnCall) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	c.cancel()
	return c.Client.Complete(ctx, req)
}

// Covers: FR-CNT-08
func TestGeneration_CancelEndsStageWithoutAnotherAttempt(t *testing.T) {
	// The caller cancels while the first call is in flight: the wrapper does it when the
	// call starts, so the order is fixed and no timer is involved.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := newWrappedHarness(t, 180*time.Second, func(c llm.Client) llm.Client {
		return cancelOnCall{Client: c, cancel: cancel}
	}, llmtest.Hang(), llmtest.Answer(`{"n":3}`))

	// The call uses the test's own context, the one the wrapper cancels. If the cancel
	// did not reach the call, Hang would block; within fails the test instead.
	var res llm.Result
	var err error
	llmtest.Within(t, 2*time.Second, "the caller's cancel did not end the call in flight", func(context.Context) {
		res, err = h.gen.Generate(ctx, newTask(llm.StageAudience, (&numbered{}).validate))
	})
	if got := llm.CodeOf(err); got != llm.CodeCanceled {
		t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeCanceled)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the error does not wrap context.Canceled: %v", err)
	}
	if h.client.Remaining() != 1 || len(res.Attempts) != 1 || res.Attempts[0].Outcome != llm.OutcomeCanceled {
		t.Errorf("attempts = %+v, steps left %d; a cancel must end the stage", res.Attempts, h.client.Remaining())
	}
	if got := attemptCounts(t, h.reg); !maps.Equal(got, map[string]float64{"audience/canceled/canceled": 1}) {
		t.Errorf("scc_llm_attempts_total = %v", got)
	}
}

// Covers: FR-CNT-08
func TestGeneration_RepairNoticeIsBounded(t *testing.T) {
	h := newHarness(t, 180*time.Second, llmtest.Answer(`{"n":1}`), llmtest.Answer(`{"n":3}`))
	long := strings.Repeat("x", 5000)
	validate := func(raw []byte) []llm.FieldError {
		if strings.Contains(string(raw), `"n":3`) {
			return nil
		}
		var errs []llm.FieldError
		for i := range 40 {
			errs = append(errs, llm.FieldError{Field: fmt.Sprintf("f%d", i), Message: long + "\nsecond line"})
		}
		return errs
	}
	if _, err := h.gen.Generate(context.Background(), newTask(llm.StageContent, validate)); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	notice := strings.TrimPrefix(h.client.Calls()[1].Data, testData)
	if !strings.Contains(notice, "and 20 more problems") {
		t.Errorf("the notice does not cap the error count: %d bytes", len(notice))
	}
	if len(notice) > 20*(100+300+16)+300 {
		t.Errorf("the notice is %d bytes; messages are not clipped", len(notice))
	}
	if strings.Contains(notice, "second line") {
		t.Errorf("an error spans several lines in the notice")
	}
}

// Covers: FR-CNT-08
func TestGeneration_RejectsAnIncompleteTask(t *testing.T) {
	h := newHarness(t, 180*time.Second, llmtest.Answer(`{"n":3}`))
	valid := (&numbered{}).validate

	noValidator := newTask(llm.StageAudience, nil)
	noTimeout := newTask(llm.StageAudience, valid)
	noTimeout.AttemptTimeout = 0
	noStage := newTask("", valid)
	for name, task := range map[string]llm.Task{"no validator": noValidator, "no attempt timeout": noTimeout, "no stage": noStage} {
		if _, err := h.gen.Generate(context.Background(), task); err == nil {
			t.Errorf("%s: Generate accepted the task", name)
		}
	}
	if len(h.client.Calls()) != 0 {
		t.Errorf("an incomplete task reached the client")
	}
	if _, err := llm.NewGenerator(llm.Options{}); err == nil {
		t.Error("NewGenerator accepted empty options")
	}
}
