package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
)

// MaxAttempts is how many answers one stage may ask for: the first, and two repairs
// (FR-CNT-08). The SDK's own retries after a 429, a 5xx or a connection error happen
// inside one attempt and never start another (FR-LLM-01), so one stage makes at most
// MaxAttempts × (1 + the SDK retry count) HTTP requests.
const MaxAttempts = 3

// Task is one stage to run: a request, its per-attempt deadline and its validator.
type Task struct {
	// Request is sent on every attempt. Its Timeout is ignored: Generate sets it. On a
	// repair attempt Data gets the previous field errors appended.
	Request
	// AttemptTimeout is the deadline of one attempt, SDK retries included
	// (LLM_AUDIENCE_TIMEOUT or LLM_CONTENT_TIMEOUT).
	AttemptTimeout time.Duration
	Validate       Validator
}

// Attempt is the record of one attempt. The caller stores it; nothing here does.
type Attempt struct {
	Number  int
	Outcome Outcome
	Reason  Reason
	// Raw is the model text, "" when no answer came back. It is untrusted. It goes only
	// into the attempt row, never into a log line or a metric (FR-CNT-08).
	Raw        string
	StopReason StopReason
	// Errors are the validator's problems with this answer, or one generic problem when
	// the answer was cut off or was not JSON.
	Errors  []FieldError
	Usage   Usage
	Latency time.Duration
	// Budget is the time this attempt was given: the shorter of its own deadline and the
	// time left in the stage.
	Budget time.Duration
	// HTTPStatus is the status of an error answer from the LLM API, 0 otherwise. The log
	// carries it, so an operator can tell a wrong key (401) from a wrong model (404).
	HTTPStatus int
}

// Result is what Generate returns, with or without an error.
type Result struct {
	// Output is the raw JSON of the first answer the validator accepted. It is nil when
	// Generate returns an error: unvalidated output is never returned (D-03).
	Output []byte
	// Attempts holds every attempt that was made, in order.
	Attempts []Attempt
}

// Options configures a Generator.
type Options struct {
	Client Client
	Clock  clock.Clock
	Logger *slog.Logger
	// Metrics is optional; without it nothing is counted.
	Metrics *Metrics
	// StageTimeout caps the total time of one stage across all attempts
	// (LLM_STAGE_TIMEOUT).
	StageTimeout time.Duration
}

// Generator runs the repair loop of FR-CNT-08 over a Client.
type Generator struct {
	client       Client
	clock        clock.Clock
	logger       *slog.Logger
	metrics      *Metrics
	stageTimeout time.Duration
}

// NewGenerator checks the options and returns a Generator.
func NewGenerator(o Options) (*Generator, error) {
	switch {
	case o.Client == nil:
		return nil, errors.New("llm: a Client is required")
	case o.Clock == nil:
		return nil, errors.New("llm: a Clock is required")
	case o.Logger == nil:
		return nil, errors.New("llm: a Logger is required")
	case o.StageTimeout <= 0:
		return nil, errors.New("llm: StageTimeout must be positive")
	}
	return &Generator{client: o.Client, clock: o.Clock, logger: o.Logger, metrics: o.Metrics, stageTimeout: o.StageTimeout}, nil
}

// Generate runs one stage: it asks for an answer, validates it, and on a validation
// failure asks again with the field errors, up to MaxAttempts times.
//
//   - A max_tokens stop counts as an invalid answer.
//   - A refusal is final: CodeRefused, no retry.
//   - A call that returns no answer (timeout, 429/5xx after the SDK's retries, LLM
//     unreachable, a request the API rejects) ends the stage with CodeTimeout,
//     CodeUnavailable or CodeRejected. It never uses up a repair attempt, and never
//     starts another.
//   - When the attempts run out, the error is CodeGenerationFailed.
//
// Each attempt gets the shorter of task.AttemptTimeout and the time left in the stage;
// when none is left, the stage ends with CodeTimeout. Cancelling ctx ends it with
// CodeCanceled.
//
// The returned error is a *Error. The Result carries the attempts either way.
func (g *Generator) Generate(ctx context.Context, task Task) (Result, error) {
	return g.run(ctx, task, nil)
}

// run is the loop of Generate and GenerateStream. With emit, each attempt streams and
// reports its progress (stream.go).
func (g *Generator) run(ctx context.Context, task Task, emit func(Event)) (Result, error) {
	if err := task.check(); err != nil {
		return Result{}, err
	}
	var res Result
	var feedback []FieldError
	stageStart := g.clock.Now()

	for n := 1; n <= MaxAttempts; n++ {
		if err := ctx.Err(); err != nil {
			return res, callerStopped(err)
		}
		left := g.stageTimeout - g.clock.Now().Sub(stageStart)
		if left <= 0 {
			return res, &Error{Code: CodeTimeout, Message: "the stage time limit was reached", Err: context.DeadlineExceeded}
		}
		budget := min(task.AttemptTimeout, left)

		req := task.Request
		req.Timeout = budget
		if n > 1 {
			req.Data += repairNotice(feedback)
		}

		att := Attempt{Number: n, Budget: budget}
		if emit != nil {
			emit(Event{Kind: EventAttempt, Attempt: n, Budget: budget})
		}
		actx, cancel := context.WithTimeout(ctx, budget)
		started := g.clock.Now()
		resp, callErr := g.call(actx, req, emit, n)
		cancel()
		att.Latency = g.clock.Now().Sub(started)

		var failure *Error
		if callErr != nil {
			failure = g.failedCall(ctx, &att, callErr)
		} else {
			if resp.Latency > 0 {
				att.Latency = resp.Latency
			}
			att.Raw, att.StopReason, att.Usage = resp.Text, resp.StopReason, resp.Usage
			failure = g.judge(&att, task.Validate)
		}
		g.report(ctx, task.Stage, att)
		res.Attempts = append(res.Attempts, att)
		if emit != nil && att.Outcome == OutcomeInvalid {
			emit(Event{Kind: EventInvalid, Attempt: n, Errors: att.Errors})
		}

		switch {
		case failure != nil:
			return res, failure
		case att.Outcome == OutcomeValid:
			res.Output = []byte(att.Raw)
			return res, nil
		}
		feedback = att.Errors
	}
	return res, &Error{Code: CodeGenerationFailed, Message: fmt.Sprintf("the model did not produce a valid answer in %d attempts", MaxAttempts)}
}

func (t Task) check() error {
	switch {
	case !t.Stage.valid():
		return fmt.Errorf("llm: unknown stage %q", t.Stage)
	case t.Validate == nil:
		return errors.New("llm: a Validator is required")
	case t.AttemptTimeout <= 0:
		return errors.New("llm: AttemptTimeout must be positive")
	}
	return nil
}

// failedCall records a call that returned no answer and returns the controlled error
// that ends the stage.
func (g *Generator) failedCall(ctx context.Context, att *Attempt, err error) *Error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		// The caller's own context ended, not the attempt's.
		failure := callerStopped(ctxErr)
		if failure.Code == CodeCanceled {
			att.Outcome, att.Reason = OutcomeCanceled, ReasonCanceled
		} else {
			att.Outcome, att.Reason = OutcomeError, ReasonTimeout
		}
		return failure
	}
	att.Outcome = OutcomeError
	if netErr, ok := errors.AsType[net.Error](err); errors.Is(err, context.DeadlineExceeded) || (ok && netErr.Timeout()) {
		att.Reason = ReasonTimeout
		return &Error{Code: CodeTimeout, Message: "the model call exceeded its time limit", Err: context.DeadlineExceeded}
	}
	apiErr, isAPIErr := errors.AsType[*APIError](err)
	if isAPIErr {
		att.HTTPStatus = apiErr.Status
	}
	if isAPIErr && rejected(apiErr.Status) {
		att.Reason = ReasonRequestRejected
		return &Error{Code: CodeRejected, Message: "the LLM API rejected the request", Err: err}
	}
	att.Reason = ReasonUnavailable
	return &Error{Code: CodeUnavailable, Message: "the LLM could not be reached", Err: err}
}

// rejected reports whether an HTTP status is a client error that a retry would not fix.
// The SDK retries 408, 409 and 429 itself, so those that reach here are exhausted
// retries, which count as the LLM being unavailable.
func rejected(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return false
	}
	return status >= 400 && status < 500
}

func callerStopped(err error) *Error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: CodeTimeout, Message: "the caller's deadline passed", Err: err}
	}
	return &Error{Code: CodeCanceled, Message: "the generation was canceled", Err: err}
}

// judge sets the outcome and reason of an attempt that got an answer, and runs the
// validator on it when the stop reason allows. It returns a controlled error only for a
// refusal, which ends the stage.
func (g *Generator) judge(att *Attempt, validate Validator) *Error {
	switch {
	case att.StopReason == StopRefusal:
		att.Outcome, att.Reason = OutcomeRefused, ReasonRefusal
		return &Error{Code: CodeRefused, Message: "the model declined to answer"}
	case att.StopReason == StopMaxTokens:
		// The answer was cut off, so it is not valid whatever its text looks like.
		att.Outcome, att.Reason = OutcomeInvalid, ReasonMaxTokens
		att.Errors = []FieldError{{Message: "the answer was cut off at the token limit; make it shorter and complete the JSON", Kind: KindSchema}}
	case att.StopReason != StopEndTurn:
		att.Outcome, att.Reason = OutcomeInvalid, ReasonUnexpectedStop
		att.Errors = []FieldError{{Message: "the answer ended unexpectedly; answer again with the complete JSON", Kind: KindSchema}}
	case !json.Valid([]byte(att.Raw)):
		att.Outcome, att.Reason = OutcomeInvalid, ReasonInvalidJSON
		att.Errors = []FieldError{{Message: "the answer is not valid JSON", Kind: KindSchema}}
	default:
		att.Errors = validate([]byte(att.Raw))
		switch {
		case len(att.Errors) == 0:
			att.Outcome, att.Reason = OutcomeValid, ReasonNone
		case hasKind(att.Errors, KindSchema):
			att.Outcome, att.Reason = OutcomeInvalid, ReasonSchemaViolation
		default:
			att.Outcome, att.Reason = OutcomeInvalid, ReasonRuleViolation
		}
	}
	return nil
}

func hasKind(errs []FieldError, kind ErrorKind) bool {
	for _, e := range errs {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

// report counts and logs one attempt. Nothing in it comes from the model: not the raw
// text, not the validator's messages, not the field paths (a path can echo a key that the
// model made up).
func (g *Generator) report(ctx context.Context, stage Stage, att Attempt) {
	g.metrics.record(stage, att.Outcome, att.Reason, att.Latency)
	attrs := []any{
		"stage", string(stage),
		"attempt", att.Number,
		"outcome", string(att.Outcome),
		"reason", string(att.Reason),
		"latency_ms", att.Latency.Milliseconds(),
		"input_tokens", att.Usage.InputTokens,
		"cache_read_tokens", att.Usage.CacheReadInputTokens,
		"cache_creation_tokens", att.Usage.CacheCreationInputTokens,
		"output_tokens", att.Usage.OutputTokens,
	}
	if att.HTTPStatus != 0 {
		// The status only, never the body (FR-CNT-08).
		attrs = append(attrs, "http_status", att.HTTPStatus)
	}
	g.logger.InfoContext(ctx, "llm_attempt", attrs...)
	if att.Reason == ReasonInvalidJSON || att.Reason == ReasonSchemaViolation {
		g.logger.WarnContext(ctx, "llm_output_anomaly",
			"stage", string(stage),
			"attempt", att.Number,
			"reason", string(att.Reason),
			"output_bytes", len(att.Raw),
			"error_count", len(att.Errors),
		)
	}
}

// The repair notice is capped, so a validator with many findings cannot make the
// prompt grow without bound.
const (
	maxNoticeErrors   = 20
	maxNoticeFieldLen = 100
	maxNoticeTextLen  = 300
)

// repairNotice is appended to the per-call data of a repair attempt, after the cached
// prefix, so the prefix stays byte-identical across attempts.
func repairNotice(errs []FieldError) string {
	var b strings.Builder
	b.WriteString("\n\n<validation_errors>\n")
	b.WriteString("Your previous answer was rejected. Correct every problem below and answer again with the complete JSON.\n")
	for i, e := range errs {
		if i == maxNoticeErrors {
			fmt.Fprintf(&b, "- and %d more problems\n", len(errs)-maxNoticeErrors)
			break
		}
		if e.Field != "" {
			fmt.Fprintf(&b, "- %s: %s\n", clip(e.Field, maxNoticeFieldLen), clip(e.Message, maxNoticeTextLen))
		} else {
			fmt.Fprintf(&b, "- %s\n", clip(e.Message, maxNoticeTextLen))
		}
	}
	b.WriteString("</validation_errors>")
	return b.String()
}

// clip cuts s to at most n runes and puts every error on one line.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
