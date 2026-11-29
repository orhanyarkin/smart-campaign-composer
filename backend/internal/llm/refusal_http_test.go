package llm_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

// Covers: FR-CNT-08
func TestGeneration_DoesNotRetryRefusalFromTheAPI(t *testing.T) {
	// The refusal arrives as the API sends it, a 200 answer with stop_reason "refusal",
	// and goes through the real adapter. The next scripted answer is one the validator
	// accepts, so a retry would turn the refusal into a success.
	srv := newLLMServer(t,
		reply{status: http.StatusOK, text: "I can't help with that request.", stop: "refusal"},
		answer(`{"n":3}`))
	h := newHTTPHarness(t, srv.URL, 2, time.Minute)
	v := &rejectAll{}

	var res llm.Result
	var err error
	llmtest.Within(t, 10*time.Second, "a refusal must end the stage", func(ctx context.Context) {
		res, err = h.gen.Generate(ctx, newTask(llm.StageAudience, v.validate))
	})

	if got := llm.CodeOf(err); got != llm.CodeRefused {
		t.Fatalf("error code = %q (%v), want %q", got, err, llm.CodeRefused)
	}
	if n := srv.requests(); n != 1 {
		t.Errorf("the server saw %d requests, want 1: a refusal is not retried", n)
	}
	if v.calls.Load() != 0 || res.Output != nil {
		t.Errorf("%d validations, output %q; refusal text is not an answer", v.calls.Load(), res.Output)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].Outcome != llm.OutcomeRefused || res.Attempts[0].StopReason != llm.StopRefusal {
		t.Errorf("attempts = %+v", res.Attempts)
	}
	if strings.Contains(err.Error(), "can't help") {
		t.Errorf("the error carries the refusal text: %v", err)
	}
}
