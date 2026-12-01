// Package llm is the generic LLM layer: one structured call behind the Client interface,
// and the repair loop that turns it into validated output (FR-LLM-01, FR-LLM-03,
// FR-CNT-08).
//
// The loop knows nothing about audiences or copy. It is given a validator, and it runs
// at most three attempts, feeding the previous field errors back. It writes nothing to a
// database: it returns the attempt records, and the caller stores them.
//
// LLM output is untrusted (D-03). Nothing leaves this package unless the validator
// accepted it, and no log line or metric label carries model output or validator text.
package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Stage names one of the two LLM calls. It is a metric label, so the set is fixed.
type Stage string

// The stages (FR-OBS-02: labels come only from fixed sets).
const (
	StageAudience Stage = "audience"
	StageContent  Stage = "content"
)

func (s Stage) valid() bool { return s == StageAudience || s == StageContent }

// StopReason is why the model stopped. It is an open set, so any other value an API
// release adds is treated as unexpected.
type StopReason string

// The stop reasons the loop acts on.
const (
	StopEndTurn   StopReason = "end_turn"
	StopMaxTokens StopReason = "max_tokens"
	StopRefusal   StopReason = "refusal"
)

// Usage is the token accounting of one call.
type Usage struct {
	InputTokens              int64
	CacheReadInputTokens     int64
	CacheCreationInputTokens int64
	OutputTokens             int64
}

// Request is one structured call.
type Request struct {
	Stage     Stage
	Model     string
	Effort    string
	MaxTokens int

	// Prefix is the fixed system prompt. It is the same bytes on every call and every
	// attempt, so the adapter can cache it. Per-call data never goes into it.
	Prefix string
	// Data is the per-call input, sent after the cached prefix: the brief and, on a
	// repair attempt, the previous field errors.
	Data string
	// Schema is the JSON schema of the answer (structured outputs).
	Schema map[string]any

	// Timeout is the deadline of this call, including the SDK's own retries. Generate
	// sets it for each attempt; it is never zero for an adapter (FR-LLM-03).
	Timeout time.Duration
}

// Response is the answer to one call.
type Response struct {
	// Text is the raw model text. It is untrusted until the validator accepts it.
	Text       string
	StopReason StopReason
	Usage      Usage
	// Latency is the time of the whole call, SDK retries included.
	Latency time.Duration
	// Model is the model the API says served the answer, "" when unknown. The eval
	// checks it against the model it asked for (EVAL-01).
	Model string
}

// Client makes one structured call. An error means no usable answer came back: the
// SDK has already retried what it could retry. The error is classified by Generate:
// context.DeadlineExceeded is a timeout, *APIError carries an HTTP status, and any other
// error counts as the LLM being unreachable.
type Client interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// APIError is an error answer from the LLM API, after the SDK's retries. It holds the
// status and the request id only, never the response body.
type APIError struct {
	Status    int
	RequestID string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("the LLM API answered HTTP %d (request id %q)", e.Status, e.RequestID)
}

// ErrorKind says what a field error is about.
type ErrorKind uint8

// The kinds of field error. The loop counts them under different reasons, and logs only
// the first kind as an anomaly, because structured outputs should make it impossible.
const (
	// KindRule is the default: a well-formed answer that breaks a rule of ours, such as
	// a character limit, a whitelist or an invented number.
	KindRule ErrorKind = iota
	// KindSchema is an answer that does not have the shape of the schema: an unknown
	// field, a missing one, a wrong type or an unknown enum value.
	KindSchema
)

// FieldError is one validation problem. The loop sends it back to the model on the
// next attempt, so Message must be written by our validator, never copied from model
// output.
type FieldError struct {
	// Field is the JSON path of the problem, such as "rules[1].field". It may be empty.
	Field   string
	Message string
	Kind    ErrorKind
	// Code names the kind of problem for the screen, such as content.CodeTooLong (D-21).
	// The model never sees it, and the screen never shows Message. It may be empty.
	Code string
}

// Validator checks the raw JSON of one answer and returns every problem it finds, or
// nil when the answer is acceptable. The loop has already checked that raw is valid JSON.
type Validator func(raw []byte) []FieldError

// Code is the controlled error code of a failed generation.
type Code string

// The controlled errors. generation_failed and llm_timeout are named by FR-CNT-08 and
// FR-LLM-03; the others are the controlled failures that FR-CNT-08 and NFR-REL-05 ask
// for without naming a code.
const (
	// CodeGenerationFailed: three attempts ran out, and nothing was valid.
	CodeGenerationFailed Code = "generation_failed"
	// CodeTimeout: an attempt hit its deadline, or the stage time limit was reached.
	CodeTimeout Code = "llm_timeout"
	// CodeRefused: the model declined. A refusal is final and is not retried.
	CodeRefused Code = "llm_refused"
	// CodeUnavailable: the LLM could not be reached, or kept failing with 429 or 5xx.
	// Trying again later may work.
	CodeUnavailable Code = "llm_unavailable"
	// CodeRejected: the LLM API rejected the request with a client error that a retry
	// does not fix (400, 401, 403, 404 and the like): a wrong key, model or setting on
	// our side (the code tour's B1).
	CodeRejected Code = "llm_rejected"
	// CodeCanceled: the caller canceled the context, for example a client disconnect.
	CodeCanceled Code = "canceled"
)

// Error is a controlled generation failure. Message is safe to show: it never holds
// model output or a response body. Err is the cause, for errors.Is and errors.As.
type Error struct {
	Code    Code
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return string(e.Code) + ": " + e.Message
	}
	return string(e.Code) + ": " + e.Message + ": " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// CodeOf returns the code of a controlled error in err's chain, or "" for any other error.
func CodeOf(err error) Code {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}
