package campaign

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// The events of the content stream (FR-CNT-09), in the order they come: per attempt an
// attempt event, the deltas and, for a rejected answer, an invalid event; then one of
// validated, failed or superseded. A client that went away gets nothing more.

type attemptEvent struct {
	N             int                   `json:"n"`
	Of            int                   `json:"of"`
	StageSeconds  int                   `json:"stage_seconds"`
	RenderContext content.RenderContext `json:"render_context"`
}

type deltaEvent struct {
	Field string `json:"field"`
	Text  string `json:"text"`
}

// fieldError is one problem of a rejected answer. The screen shows a sentence for its
// code, never the message, which is the repair note written for the model (D-21).
type fieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type invalidEvent struct {
	N      int          `json:"n"`
	Errors []fieldError `json:"errors"`
}

type validatedEvent struct {
	Content     content.Content `json:"content"`
	ContentHash string          `json:"content_hash"`
	Attempts    int             `json:"attempts"`
	Campaign    Campaign        `json:"campaign"`
}

type failedEvent struct {
	Code     string       `json:"code"`
	Message  string       `json:"message"`
	Attempts int          `json:"attempts"`
	Errors   []fieldError `json:"errors"`
}

func fieldErrors(errs []llm.FieldError) []fieldError {
	out := make([]fieldError, 0, len(errs))
	for _, e := range errs {
		code := e.Code
		// An answer the loop itself refused (cut off, not JSON) has the content shape's
		// problem, from the marketer's side.
		if code == "" && e.Kind == llm.KindSchema {
			code = content.CodeShape
		}
		out = append(out, fieldError{Field: e.Field, Code: code, Message: e.Message})
	}
	return out
}

// generateContent starts a generation and streams it (POST .../content/generate). What
// can be refused before the LLM is answered with the error envelope; once the stream
// starts, the outcome is its last event. Closing the request cancels the LLM call, and
// the campaign keeps no content (FR-CNT-09).
func (a *API) generateContent(w http.ResponseWriter, r *http.Request) {
	gen, err := a.Content.Start(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	stream := httpapi.StartSSE(w, a.Content.StageTimeout+15*time.Second)
	stageSeconds := int(a.Content.StageTimeout / time.Second)

	c, attempts, err := gen.Run(func(e llm.Event) {
		switch e.Kind {
		case llm.EventAttempt:
			_ = stream.Send("attempt", attemptEvent{
				N: e.Attempt, Of: llm.MaxAttempts, StageSeconds: stageSeconds, RenderContext: gen.Render(),
			})
		case llm.EventDelta:
			// Only the three content fields are shown; anything else in an answer is for
			// the validator to refuse.
			if slices.Contains(content.Fields, e.Delta.Path) {
				_ = stream.Send("delta", deltaEvent{Field: e.Delta.Path, Text: e.Delta.Text})
			}
		case llm.EventInvalid:
			_ = stream.Send("invalid", invalidEvent{N: e.Attempt, Errors: fieldErrors(e.Errors)})
		}
	})
	if r.Context().Err() != nil {
		// The client went away (İptal or a closed page); there is nobody to tell.
		a.Logger.InfoContext(r.Context(), "content generation canceled by the client", "request_id", httpapi.RequestID(r.Context()))
		return
	}
	switch {
	case err == nil:
		_ = stream.Send("validated", validatedEvent{Content: *c.Content, ContentHash: c.ContentHash, Attempts: attempts, Campaign: a.withLimits(c)})
	case errors.Is(err, ErrSuperseded):
		_ = stream.Send("superseded", struct{}{})
	default:
		_ = stream.Send("failed", a.failure(r, err, attempts))
	}
}

// failure is the failed event of a run that ended without copy. Its message is a
// fallback: the screen has its own sentence for each code.
func (a *API) failure(r *http.Request, err error, attempts int) failedEvent {
	f := failedEvent{Attempts: attempts, Errors: []fieldError{}}
	var runErr *RunError
	if errors.As(err, &runErr) {
		f.Errors = fieldErrors(runErr.Errors)
	}
	switch code := runCode(err); {
	case code == llm.CodeGenerationFailed:
		f.Code, f.Message = string(code), "3 denemede kurallara uyan mesajlar yazılamadı."
	case code == llm.CodeRefused:
		f.Code, f.Message, f.Errors = string(code), "Bu brief için mesaj yazma isteği reddedildi.", []fieldError{}
	case code == llm.CodeTimeout:
		f.Code, f.Message = string(code), "Yanıt süresi içinde gelmedi."
	case code == llm.CodeUnavailable:
		f.Code, f.Message = string(code), "Yapay zekâ hizmetine ulaşılamadı ya da yanıt yarıda kesildi."
	case code == llm.CodeRejected:
		f.Code, f.Message = string(code), rejectedMessage
	case errors.Is(err, ErrBriefChanged):
		f.Code, f.Message = "brief_changed", "Brief bu sırada değişti. Mesajları yeniden üretin."
	case errors.Is(err, ErrApproved):
		f.Code, f.Message = "campaign_approved", "Onaylanmış bir kampanya değiştirilemez."
	default:
		a.Logger.ErrorContext(r.Context(), "content generation failed", "request_id", httpapi.RequestID(r.Context()), "error", err)
		f.Code, f.Message = "internal", "Beklenmeyen bir hata oluştu."
	}
	return f
}

func (a *API) showContent(w http.ResponseWriter, r *http.Request) {
	v, err := a.Content.Show(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, v)
}
