// Package anthropic is the llm.Client and llm.Streamer adapter over the official Go SDK
// (github.com/anthropics/anthropic-sdk-go/v2, D-11). It makes one Messages call per
// attempt: a plain one for the audience, a streamed one for the content (FR-CNT-09).
//
// What the request carries, and where each choice comes from:
//   - output_config.format (json_schema) and output_config.effort: the structured
//     outputs and effort pages of the Claude docs
//     (https://platform.claude.com/docs/en/build-with-claude/structured-outputs and
//     .../effort). All the D-09 models accept all five effort levels.
//   - cache_control on the fixed system prefix: the per-call data goes in the user
//     message after it, so the cached bytes never change between attempts or calls. The
//     minimum cacheable prompt is 512 tokens on these models (SPEC §13); a shorter
//     prefix is sent as it is and simply not cached.
//   - No thinking field: the D-09 models think adaptively by default, and effort is the
//     control. No sampling parameters, no tools, no forced tool choice.
//   - No fallbacks field: server-side refusal fallback is off, because refusals are
//     final (S-11, D-03).
//
// Retries and timeouts follow the SDK source at v2.23.0 (internal/requestconfig):
//   - option.WithMaxRetries is the number of retries after the first request. The SDK
//     retries 408, 409, 429, 5xx, connection errors and its own per-request timeout,
//     unless the answer's x-should-retry header says otherwise. An error answer whose
//     body is cut off counts by its status, not as a connection error.
//   - option.WithRequestTimeout is the timeout of one HTTP request, not of the whole
//     call: a request that times out is retried. So the deadline of an attempt is also
//     put on the context, which spans every retry. That is what makes the SDK's retries
//     share the attempt's deadline (FR-LLM-03).
//   - option.WithStreamIdleTimeout(0) turns off the SDK's own limit on a silent stream,
//     5 minutes since v2.21.0. LLM_CONTENT_TIMEOUT can be up to 10 minutes, so that
//     default could end an attempt that still has time left. The deadline on the
//     context already ends a stream that stays silent, so nothing waits without a limit.
package anthropic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// Options configures the adapter. Nothing is read from the environment.
type Options struct {
	APIKey config.Secret
	// MaxRetries is LLM_MAX_RETRIES. The SDK's own default is never used.
	MaxRetries int
	// Clock measures the latency of each call.
	Clock clock.Clock
	// BaseURL is empty for the real API. Tests point it at an httptest server
	// (NFR-TST-01); it comes from code, never from a request or from the LLM.
	BaseURL string
}

// Client is the adapter. It implements llm.Client.
type Client struct {
	sdk        sdk.Client
	clock      clock.Clock
	maxRetries int
}

var _ llm.Streamer = (*Client)(nil)

// New builds the adapter. It ignores ANTHROPIC_API_KEY, ANTHROPIC_BASE_URL, profiles and
// every other source the SDK would read by default, so the key is the one that config
// validated, and a test can never reach the real API by accident.
func New(o Options) (*Client, error) {
	switch {
	case !o.APIKey.IsSet():
		return nil, errors.New("anthropic: an API key is required")
	case o.Clock == nil:
		return nil, errors.New("anthropic: a Clock is required")
	case o.MaxRetries < 0:
		return nil, fmt.Errorf("anthropic: MaxRetries is %d; it cannot be negative", o.MaxRetries)
	}
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(o.APIKey.Reveal()),
		option.WithHTTPClient(&http.Client{}),
		option.WithMaxRetries(o.MaxRetries),
	}
	if o.BaseURL != "" {
		if u, err := url.Parse(o.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("anthropic: BaseURL %q is not an http(s) URL", o.BaseURL)
		}
		opts = append(opts, option.WithBaseURL(o.BaseURL))
	}
	return &Client{sdk: sdk.NewClient(opts...), clock: o.Clock, maxRetries: o.MaxRetries}, nil
}

// Complete makes one structured call and returns the raw JSON text with its stop
// reason, usage and latency. SDK retries happen inside it. An HTTP error answer comes
// back as *llm.APIError, with the status and request id and nothing of the body.
func (c *Client) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	if err := checkRequest(req); err != nil {
		return llm.Response{}, err
	}
	// The deadline covers the whole call, retries included (see the package comment).
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	started := c.clock.Now()
	msg, err := c.sdk.Messages.New(ctx, params(req), c.options(req)...)
	latency := c.clock.Now().Sub(started)
	if err != nil {
		return llm.Response{}, apiError(err)
	}
	return response(msg, latency), nil
}

// Stream makes the same call as Complete over a stream, and hands the answer's text
// to onText as it arrives. Thinking comes first and is not passed on. Of an answer with
// more than one text block, onText gets the first one that has text, since text already
// shown cannot be taken back; the returned answer is the last block, as in Complete. The request
// retries only until the response starts (SDK v2.23.0, internal/requestconfig); a stream
// that breaks after that, or an error event in it, ends the call with an error.
func (c *Client) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	if err := checkRequest(req); err != nil {
		return llm.Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	started := c.clock.Now()
	stream := c.sdk.Messages.NewStreaming(ctx, params(req), c.options(req)...)
	defer func() { _ = stream.Close() }() // the call already has its answer or its error
	var msg sdk.Message
	shown := int64(-1) // the index of the text block onText gets
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return llm.Response{}, err
		}
		if d, ok := event.AsAny().(sdk.ContentBlockDeltaEvent); ok {
			if text, ok := d.Delta.AsAny().(sdk.TextDelta); ok && onText != nil && text.Text != "" {
				if shown < 0 {
					shown = d.Index
				}
				if d.Index == shown {
					onText(text.Text)
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return llm.Response{}, apiError(err)
	}
	return response(&msg, c.clock.Now().Sub(started)), nil
}

func params(req llm.Request) sdk.MessageNewParams {
	return sdk.MessageNewParams{
		Model:     sdk.Model(req.Model),
		MaxTokens: int64(req.MaxTokens),
		System: []sdk.TextBlockParam{{
			Text:         req.Prefix,
			CacheControl: sdk.NewCacheControlEphemeralParam(),
		}},
		Messages: []sdk.MessageParam{sdk.NewUserMessage(sdk.NewTextBlock(req.Data))},
		OutputConfig: sdk.OutputConfigParam{
			Effort: sdk.OutputConfigEffort(req.Effort),
			Format: sdk.JSONOutputFormatParam{Schema: req.Schema},
		},
	}
}

// options sets the retries and the per-request timeout of every call from config, never
// the SDK's defaults, and leaves a silent stream to the call's deadline (see the package
// comment).
func (c *Client) options(req llm.Request) []option.RequestOption {
	return []option.RequestOption{
		option.WithMaxRetries(c.maxRetries),
		option.WithRequestTimeout(req.Timeout),
		option.WithStreamIdleTimeout(0),
	}
}

// apiError turns an HTTP error answer into *llm.APIError, with the status and request id
// and nothing of the body. Any other error passes as it is.
func apiError(err error) error {
	if apiErr, ok := errors.AsType[*sdk.Error](err); ok {
		return &llm.APIError{Status: apiErr.StatusCode, RequestID: apiErr.RequestID}
	}
	return err
}

// response reads the answer of a message. Thinking blocks come before the answer
// (thinking is on by default on these models), so the answer is not the first block. It
// is the last text block: on the 5.6 models an earlier one can hold unfinished JSON
// (https://platform.claude.com/docs/en/models/opus-5-6/migration-guide, "Structured
// outputs have a new stop reason", checked 2026-12-24).
func response(msg *sdk.Message, latency time.Duration) llm.Response {
	var text string
	for _, block := range msg.Content {
		if tb, ok := block.AsAny().(sdk.TextBlock); ok {
			text = tb.Text
		}
	}
	return llm.Response{
		Text:       text,
		StopReason: llm.StopReason(msg.StopReason),
		Usage: llm.Usage{
			InputTokens:              msg.Usage.InputTokens,
			CacheReadInputTokens:     msg.Usage.CacheReadInputTokens,
			CacheCreationInputTokens: msg.Usage.CacheCreationInputTokens,
			OutputTokens:             msg.Usage.OutputTokens,
		},
		Latency: latency,
		Model:   string(msg.Model),
	}
}

// checkRequest refuses a request that would leave a default in place: with no timeout
// the SDK would pick ten minutes, and with no effort the model's own default.
func checkRequest(req llm.Request) error {
	switch {
	case req.Model == "":
		return errors.New("anthropic: the request has no model")
	case req.Effort == "":
		return errors.New("anthropic: the request has no effort")
	case req.MaxTokens <= 0:
		return errors.New("anthropic: the request has no max tokens")
	case req.Prefix == "" || req.Data == "":
		return errors.New("anthropic: the request needs a prefix and per-call data")
	case req.Schema == nil:
		return errors.New("anthropic: the request has no output schema")
	case req.Timeout <= 0:
		return errors.New("anthropic: the request has no timeout; the SDK default is never used")
	}
	return nil
}
