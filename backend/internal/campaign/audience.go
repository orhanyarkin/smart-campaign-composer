package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// audienceMaxTokens bounds one audience answer. Thinking counts toward max_tokens on these
// models, so it leaves room well beyond the rule itself, which is a few hundred tokens.
const audienceMaxTokens = 8192

// Audience runs the audience step (FR-AUD, SPEC §4.1 step 2): Claude turns the brief
// into a rule, the backend validates it, counts the audience per channel and saves it.
type Audience struct {
	DB     *pgxpool.Pool
	Clock  clock.Clock
	Logger *slog.Logger
	// Client returns the LLM for a catalog: the Anthropic adapter, or the demo LLM,
	// which needs the city names.
	Client  func(segment.Catalog) llm.Client
	Metrics *llm.Metrics
	// Call is the model, effort and attempt deadline of the audience call;
	// StageTimeout caps the whole run (FR-LLM-03).
	Call         config.LLMCall
	StageTimeout time.Duration
	// Zone formats the times the marketer sees; it never changes a count (FR-AUD-08).
	Zone *time.Location
}

// Window is one rolling window of the rule, in the display zone.
type Window struct {
	Days  int    `json:"days"`
	Start string `json:"start"` // RFC 3339 in the display zone
	End   string `json:"end"`
}

// Preview is the outcome of a run. A blocked run lists what the whitelist cannot
// express and the supported fields; a ready run has the description, the counts and
// the windows.
type Preview struct {
	Campaign Campaign `json:"campaign"`
	// Attempts is how many answers the rule needed, 1 to 3 (FR-AUD-11).
	Attempts int `json:"attempts"`

	Blocked             bool                `json:"blocked"`
	UnsupportedCriteria []string            `json:"unsupported_criteria"`
	Catalog             []segment.FieldInfo `json:"catalog,omitempty"`

	Description *segment.Description `json:"description,omitempty"`
	Counts      *segment.Counts      `json:"counts,omitempty"`
	AsOf        string               `json:"as_of,omitempty"` // RFC 3339 in the display zone
	Zone        string               `json:"zone"`
	Windows     []Window             `json:"windows,omitempty"`

	// Approval is set once the campaign is approved: the counts are then the frozen
	// ones, as of the approval, for the selected channels (FR-APR-01).
	Approval *Approval `json:"approval,omitempty"`
}

// RunError is a run that ended without a rule. Attempts says how many answers were
// asked for before it ended.
type RunError struct {
	Attempts int
	Err      error
	// Errors are the problems of the last rejected answer, for generation_failed.
	Errors []llm.FieldError
}

func (e *RunError) Error() string { return e.Err.Error() }
func (e *RunError) Unwrap() error { return e.Err }

// Run generates, validates and saves the audience of campaign id. Cancelling ctx, as a
// client that goes away does, cancels the LLM call; the campaign then keeps its state
// and gets no rule (FR-AUD-11). Every attempt is recorded either way.
func (a *Audience) Run(ctx context.Context, id string) (Preview, error) {
	c, err := Get(ctx, a.DB, id)
	if err != nil {
		return Preview{}, err
	}
	if c.Status == Approved || c.Status == Sending || c.Status == Completed {
		return Preview{}, ErrApproved
	}
	cat, err := segment.LoadCatalog(ctx, a.DB)
	if err != nil {
		return Preview{}, err
	}

	gen, err := llm.NewGenerator(llm.Options{
		Client: a.Client(cat), Clock: a.Clock, Logger: a.Logger, Metrics: a.Metrics, StageTimeout: a.StageTimeout,
	})
	if err != nil {
		return Preview{}, err
	}
	res, genErr := gen.Generate(ctx, AudienceTask(cat, a.Call, c.Brief))
	// The attempts are recorded even when the caller went away, so the record survives
	// the cancel that ended the run.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := recordAttempts(recordCtx, a.DB, c.ID, newRunID(), llm.StageAudience, res.Attempts, a.Clock.Now()); err != nil {
		return Preview{}, err
	}
	if genErr != nil {
		return Preview{}, &RunError{Attempts: len(res.Attempts), Err: genErr}
	}

	rule, err := segment.Decode(res.Output)
	if err != nil {
		// The validator accepted this exact output, so this is a bug, not bad output. The
		// decoder's text is left out: it can repeat a key the model wrote.
		return Preview{}, errors.New("campaign: a validated rule did not decode")
	}
	p, err := a.preview(ctx, rule)
	if err != nil {
		return Preview{}, err
	}
	p.Attempts = len(res.Attempts)
	// A blocked rule is kept for display and the campaign stays draft (FR-AUD-05).
	p.Campaign, err = SaveAudience(ctx, a.DB, c.ID, c.BriefRevision, rule, !p.Blocked, a.Clock.Now())
	return p, err
}

// ErrNoAudience is a campaign without a stored rule.
var ErrNoAudience = errors.New("the campaign has no audience rule yet")

// Show recounts the stored rule of campaign id at now, without the LLM, so a reloaded
// page shows what the last run found (FR-AUD-08). Attempts is 0: the run is not repeated.
func (a *Audience) Show(ctx context.Context, id string) (Preview, error) {
	c, err := Get(ctx, a.DB, id)
	if err != nil {
		return Preview{}, err
	}
	if c.Rule == nil {
		return Preview{}, ErrNoAudience
	}
	if c.ShortCode != "" {
		return a.frozen(ctx, c)
	}
	p, err := a.preview(ctx, *c.Rule)
	p.Campaign = c
	return p, err
}

// frozen describes an approved campaign's audience as it was frozen: the frozen counts
// of the selected channels, as of the approval, and the windows at that time. Nothing is
// counted again (FR-APR-01).
func (a *Audience) frozen(ctx context.Context, c Campaign) (Preview, error) {
	ap, err := loadApproval(ctx, a.DB, c.ID, a.Zone)
	if err != nil {
		return Preview{}, err
	}
	desc := segment.Describe(*c.Rule)
	counts := segment.Counts{}
	if ap.Frozen.SMS != nil {
		counts.SMS = *ap.Frozen.SMS
	}
	if ap.Frozen.Email != nil {
		counts.Email = *ap.Frozen.Email
	}
	return Preview{
		Campaign: c, Description: &desc, Counts: &counts, AsOf: ap.ApprovedAt, Zone: a.Zone.String(),
		UnsupportedCriteria: c.Rule.UnsupportedCriteria, Windows: windows(*c.Rule, ap.approvedAt, a.Zone), Approval: &ap,
	}, nil
}

// preview describes a validated rule: blocked with the catalog when it lists
// unsupported criteria, otherwise its description, the counts per channel at now and
// its windows in the display zone.
func (a *Audience) preview(ctx context.Context, rule segment.Rule) (Preview, error) {
	p := Preview{Zone: a.Zone.String(), UnsupportedCriteria: rule.UnsupportedCriteria}
	if len(rule.UnsupportedCriteria) > 0 {
		p.Blocked, p.Catalog = true, segment.FieldCatalog()
		return p, nil
	}
	now := a.Clock.Now().UTC().Truncate(time.Microsecond)
	counts, err := segment.CountAudience(ctx, a.DB, rule, now)
	if err != nil {
		return Preview{}, err
	}
	desc := segment.Describe(rule)
	p.Counts, p.Description = &counts, &desc
	p.AsOf = now.In(a.Zone).Format(time.RFC3339)
	p.Windows = windows(rule, now, a.Zone)
	return p, nil
}

// AudienceTask is the audience call as the app makes it: the prompt, the schema, the
// token bound and the validator of the call's model and effort. The eval builds its
// audience calls with it, so it measures what the app sends (EVAL-01).
func AudienceTask(cat segment.Catalog, call config.LLMCall, brief string) llm.Task {
	return llm.Task{
		Request: llm.Request{
			Stage: llm.StageAudience, Model: call.Model, Effort: call.Effort, MaxTokens: audienceMaxTokens,
			Prefix: prompts.AudiencePrefix(cat), Data: prompts.AudienceData(brief), Schema: segment.Schema(cat),
		},
		AttemptTimeout: call.Timeout,
		Validate:       validator(cat),
	}
}

// validator checks one answer: strict decoding, then the whitelist (FR-AUD-01, -02). A
// decoding problem gets one fixed message, since encoding/json's text can repeat a key
// the model made up, and the repair notice must hold only our own words.
func validator(cat segment.Catalog) llm.Validator {
	return func(raw []byte) []llm.FieldError {
		r, err := segment.Decode(raw)
		if err != nil {
			return []llm.FieldError{{
				Message: "the answer does not match the rule schema: use only its keys, types and values",
				Kind:    llm.KindSchema,
			}}
		}
		var errs []llm.FieldError
		for _, e := range segment.Validate(r, cat) {
			errs = append(errs, llm.FieldError{Field: e.Path, Message: e.Message, Kind: llm.KindRule})
		}
		return errs
	}
}

// windows returns each distinct event window of the rule (segment.Window), in zone.
func windows(r segment.Rule, now time.Time, zone *time.Location) []Window {
	var days []int
	for _, c := range r.Conditions {
		if c.Field.IsEvent() && c.WithinDays != nil && !slices.Contains(days, *c.WithinDays) {
			days = append(days, *c.WithinDays)
		}
	}
	slices.Sort(days)
	out := make([]Window, 0, len(days))
	for _, d := range days {
		start, end := segment.Window(now, d)
		out = append(out, Window{Days: d, Start: start.In(zone).Format(time.RFC3339), End: end.In(zone).Format(time.RFC3339)})
	}
	return out
}

const insertAttemptSQL = "INSERT INTO generations (campaign_id, run_id, stage, attempt, outcome, reason, raw_output, " +
	"stop_reason, errors, input_tokens, cache_read_tokens, cache_creation_tokens, output_tokens, latency_ms, budget_ms, created_at) " +
	"VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)"

// recordAttempts stores the attempts of one run under its run id, raw output included
// (FR-CNT-08).
func recordAttempts(ctx context.Context, db *pgxpool.Pool, campaignID, run string, stage llm.Stage, attempts []llm.Attempt, now time.Time) error {
	if len(attempts) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, a := range attempts {
		type fieldError struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		}
		errs := make([]fieldError, 0, len(a.Errors))
		for _, e := range a.Errors {
			errs = append(errs, fieldError{e.Field, e.Message})
		}
		raw, err := json.Marshal(errs)
		if err != nil {
			return err
		}
		batch.Queue(insertAttemptSQL, campaignID, run, string(stage), a.Number, string(a.Outcome), string(a.Reason),
			a.Raw, string(a.StopReason), raw, a.Usage.InputTokens, a.Usage.CacheReadInputTokens,
			a.Usage.CacheCreationInputTokens, a.Usage.OutputTokens, a.Latency.Milliseconds(), a.Budget.Milliseconds(), now)
	}
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("recording the attempts: %w", err)
	}
	return nil
}

// Codes of a RunError for the API.
func runCode(err error) llm.Code {
	if code := llm.CodeOf(err); code != "" {
		return code
	}
	if errors.Is(err, context.Canceled) {
		return llm.CodeCanceled
	}
	return ""
}
