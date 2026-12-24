package llm

import (
	"context"
	"errors"
	"time"
)

// Streamer is a Client that can also stream an answer: it hands each piece of the
// answer's text to onText as it arrives, in order, and returns the whole answer as
// Complete does. The returned answer is the one to use: when a model writes more than one
// text block, the pieces are of the first and the answer is the last. A stream that breaks after it started returns an error, like a call
// that got no answer: the SDK does not retry it (FR-CNT-09).
type Streamer interface {
	Client
	Stream(ctx context.Context, req Request, onText func(string)) (Response, error)
}

// EventKind says what an Event reports.
type EventKind uint8

// The events of a streamed stage, in the order they come for each attempt: one
// EventAttempt, any number of EventDelta, and EventInvalid when the answer was
// rejected. How the stage ends is GenerateStream's return value.
const (
	EventAttempt EventKind = iota + 1
	EventDelta
	EventInvalid
)

// Event is the progress of a streamed stage (FR-CNT-09). Its text is model output that
// nothing has validated yet: it is for showing, never for using (D-03).
type Event struct {
	Kind    EventKind
	Attempt int
	// Budget is the attempt's time (EventAttempt).
	Budget time.Duration
	// Delta is new text of one string value of the answer (EventDelta).
	Delta FieldDelta
	// Errors are the rejected answer's problems (EventInvalid).
	Errors []FieldError
}

// ErrCannotStream is a GenerateStream over a client that is not a Streamer.
var ErrCannotStream = errors.New("llm: the client cannot stream")

// GenerateStream runs one stage like Generate, streaming each attempt: emit gets the
// events as they happen, on the calling goroutine. The deltas are the string values the
// incremental parser finds in the answer so far, by path (DeltaParser).
func (g *Generator) GenerateStream(ctx context.Context, task Task, emit func(Event)) (Result, error) {
	if _, ok := g.client.(Streamer); !ok {
		return Result{}, ErrCannotStream
	}
	if emit == nil {
		emit = func(Event) {}
	}
	return g.run(ctx, task, emit)
}

// call makes one attempt's call: a plain one, or with emit a streamed one whose text
// goes through a fresh parser.
func (g *Generator) call(ctx context.Context, req Request, emit func(Event), attempt int) (Response, error) {
	if emit == nil {
		return g.client.Complete(ctx, req)
	}
	parser := &DeltaParser{}
	return g.client.(Streamer).Stream(ctx, req, func(text string) {
		for _, d := range parser.Write(text) {
			emit(Event{Kind: EventDelta, Attempt: attempt, Delta: d})
		}
	})
}
