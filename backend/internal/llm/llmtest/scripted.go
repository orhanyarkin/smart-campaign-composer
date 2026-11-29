// Package llmtest holds the scripted LLM client that tests use in place of a real one
// (NFR-TST-01). It makes no network call and needs no key.
package llmtest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// ErrScriptExhausted is what a call gets when it comes after the last step. It makes a
// loop that asks for one call too many fail loudly.
var _ llm.Streamer = (*Scripted)(nil)

var ErrScriptExhausted = errors.New("llmtest: the script has no step left for this call")

// Step is one scripted call.
type Step struct {
	// Response is returned when Err is nil and Block is false.
	Response llm.Response
	// Err is returned instead of a response.
	Err error
	// Block makes the call wait until its context ends, then return the context's error.
	// It plays a model that does not answer in time.
	Block bool
	// Advance moves the fake clock before the call returns, so the time that the call
	// "took" counts toward the attempt and the stage.
	Advance time.Duration

	// For Stream: the answer's text goes out in pieces of chunkSize bytes, so a piece
	// can end inside a letter. With Err or Block, BreakAfter pieces go out first, so the
	// stream breaks or stalls part of the way through.
	BreakAfter int
}

// Scripted answers each call with the next step, in order.
type Scripted struct {
	clk *clock.Fake

	mu    sync.Mutex
	steps []Step
	calls []llm.Request
}

// NewScripted returns a client that plays steps. clk may be nil when no step advances time.
func NewScripted(clk *clock.Fake, steps ...Step) *Scripted {
	return &Scripted{clk: clk, steps: steps}
}

// Complete plays the next step.
func (s *Scripted) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	return s.Stream(ctx, req, nil)
}

// Stream plays the next step, handing its text to onText in pieces.
func (s *Scripted) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	s.mu.Lock()
	s.calls = append(s.calls, req)
	if len(s.steps) == 0 {
		s.mu.Unlock()
		return llm.Response{}, ErrScriptExhausted
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	s.mu.Unlock()

	if onText != nil {
		pieces := chunks(step.Response.Text, chunkSize)
		if step.Err != nil || step.Block {
			pieces = pieces[:min(step.BreakAfter, len(pieces))]
		}
		for _, p := range pieces {
			if ctx.Err() != nil {
				return llm.Response{}, ctx.Err()
			}
			onText(p)
		}
	}
	if step.Block {
		<-ctx.Done()
	}
	if step.Advance > 0 && s.clk != nil {
		s.clk.Advance(step.Advance)
	}
	switch {
	case step.Block:
		return llm.Response{}, ctx.Err()
	case step.Err != nil:
		return llm.Response{}, step.Err
	}
	return step.Response, nil
}

// chunks cuts text into pieces of size bytes, which may split a character, as a real
// stream can.
// chunkSize is the bytes of one streamed piece.
const chunkSize = 7

func chunks(text string, size int) []string {
	var out []string
	for len(text) > size {
		out = append(out, text[:size])
		text = text[size:]
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}

// Calls returns the requests received so far, in order.
func (s *Scripted) Calls() []llm.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]llm.Request(nil), s.calls...)
}

// Remaining is the number of steps that no call has played.
func (s *Scripted) Remaining() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.steps)
}

// Answer is a step that ends its turn with text.
func Answer(text string) Step {
	return Step{Response: llm.Response{Text: text, StopReason: llm.StopEndTurn}}
}

// Truncated is a step that was cut off at the token limit, with whatever text it had.
func Truncated(text string) Step {
	return Step{Response: llm.Response{Text: text, StopReason: llm.StopMaxTokens}}
}

// Refusal is a step where the model declined.
func Refusal(text string) Step {
	return Step{Response: llm.Response{Text: text, StopReason: llm.StopRefusal}}
}

// Fail is a step that returns err.
func Fail(err error) Step { return Step{Err: err} }

// Hang is a step that does not answer until its context ends.
func Hang() Step { return Step{Block: true} }
