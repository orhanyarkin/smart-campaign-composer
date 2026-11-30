package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// contentMaxTokens bounds one content answer. Thinking counts toward it; the copy itself
// is a few hundred tokens.
const contentMaxTokens = 8192

// Content runs the content step (FR-CNT, SPEC §4.1 step 3): Claude writes the copy as a
// stream, the backend validates it after a worst-case render, and saves it. One
// campaign has at most one running generation in this process: a new one cancels the
// one before (FR-CNT-12).
type Content struct {
	DB      *pgxpool.Pool
	Clock   clock.Clock
	Logger  *slog.Logger
	Client  llm.Streamer
	Metrics *llm.Metrics
	// Call is the model, effort and attempt deadline of the content call; StageTimeout
	// caps the whole run (FR-LLM-03).
	Call         config.LLMCall
	StageTimeout time.Duration
	Settings     content.Settings

	mu      sync.Mutex
	running map[string]*Generation // by campaign id
}

// The errors of the content step that the API maps to a status and a code.
var (
	// ErrAudienceRequired is a campaign with no audience rule yet.
	ErrAudienceRequired = errors.New("the campaign has no audience yet")
	// ErrAudienceBlocked is a campaign whose rule lists unsupported criteria (FR-AUD-05).
	ErrAudienceBlocked = errors.New("the audience lists unsupported criteria; edit the brief first")
	// ErrSuperseded is a generation that a newer one replaced (FR-CNT-12).
	ErrSuperseded = errors.New("a newer generation replaced this one")
)

// BudgetError is an audience whose longest name leaves too little SMS for the copy:
// the generation stops before the LLM, so no tokens are spent (FR-CNT-03).
type BudgetError struct {
	WithoutLink int
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("the SMS leaves %d characters for the copy; at least %d are needed", e.WithoutLink, content.MinSMSBudget)
}

// Generation is one content run that Start claimed. Run streams it.
type Generation struct {
	owner    *Content
	campaign Campaign
	runID    string
	ctx      context.Context
	cancel   context.CancelCauseFunc
	check    content.Check
	audience string
}

// Render is the worst-case render context of the run; every attempt event carries it.
func (g *Generation) Render() content.RenderContext { return g.check.Render }

const claimContentSQL = "UPDATE campaigns SET status = 'audience_ready', " +
	"content = NULL, content_hash = NULL, content_edited = false, content_generation_id = $3::uuid, updated_at = $4 " +
	"WHERE id = $1::uuid AND brief_revision = $2 AND status IN ('audience_ready', 'content_ready') RETURNING " + columns

// Start checks that campaign id can get copy and claims the generation: it clears the
// current copy (A-26) and makes this run the only one allowed to save (FR-CNT-12). A
// draft is ErrAudienceRequired or ErrAudienceBlocked, an approved campaign ErrApproved, and an
// audience whose longest name leaves too little SMS a *BudgetError, all before the LLM.
// The run ends when ctx does, or when a newer Start supersedes it.
func (s *Content) Start(ctx context.Context, id string) (*Generation, error) {
	c, err := Get(ctx, s.DB, id)
	switch {
	case err != nil:
		return nil, err
	case c.Status == Approved || c.Status == Sending || c.Status == Completed:
		return nil, ErrApproved
	}
	rc, err := s.renderContext(ctx, c)
	if err != nil {
		return nil, err
	}
	if b := rc.SMSBudget(); b.WithoutLink < content.MinSMSBudget {
		return nil, &BudgetError{WithoutLink: b.WithoutLink}
	}

	g := &Generation{
		owner: s, runID: newRunID(),
		check:    content.Check{Brief: content.ExtractFacts(c.Brief), Render: rc},
		audience: segment.Describe(*c.Rule).Sentence,
	}
	g.ctx, g.cancel = context.WithCancelCause(ctx)

	// The claim and the registration happen under one lock, so the run the database
	// lets save is always the one registered last.
	s.mu.Lock()
	defer s.mu.Unlock()
	claimed, err := scan(s.DB.QueryRow(ctx, claimContentSQL, c.ID, c.BriefRevision, g.runID, s.Clock.Now()))
	if errors.Is(err, ErrNotFound) {
		err = whyUnchanged(ctx, s.DB, c.ID, c.BriefRevision)
	}
	if err != nil {
		g.cancel(err)
		return nil, err
	}
	g.campaign = claimed
	if s.running == nil {
		s.running = map[string]*Generation{}
	}
	if prev := s.running[c.ID]; prev != nil {
		prev.cancel(ErrSuperseded)
	}
	s.running[c.ID] = g
	return g, nil
}

// renderContext is the worst-case render context of a campaign's audience now. It needs
// a usable audience: ErrAudienceRequired or ErrAudienceBlocked otherwise.
func (s *Content) renderContext(ctx context.Context, c Campaign) (content.RenderContext, error) {
	switch {
	case c.Rule == nil:
		return content.RenderContext{}, ErrAudienceRequired
	case c.Status == Draft:
		return content.RenderContext{}, ErrAudienceBlocked
	case c.ShortCode != "":
		// Approved: the worst case is the frozen audience's, never a live recount, and the
		// links are the campaign's own (FR-APR-01).
		var sms, email *string
		if err := s.DB.QueryRow(ctx, frozenLongestSQL, c.ID).Scan(&sms, &email); err != nil {
			return content.RenderContext{}, fmt.Errorf("reading the frozen audience's longest name: %w", err)
		}
		return content.NewRenderContextFor(s.Settings, longer(deref(sms), deref(email)), c.ShortCode), nil
	}
	counts, err := segment.CountAudience(ctx, s.DB, *c.Rule, s.Clock.Now().UTC())
	if err != nil {
		return content.RenderContext{}, err
	}
	return content.NewRenderContext(s.Settings, longer(counts.Longest.SMS, counts.Longest.Email)), nil
}

// View is the content step of a campaign as a reloaded page needs it: the copy, if any,
// and the context its counters count with.
type View struct {
	Content       *content.Content      `json:"content"`
	ContentHash   string                `json:"content_hash,omitempty"`
	RenderContext content.RenderContext `json:"render_context"`
}

// Show returns the content step of campaign id, without the LLM.
func (s *Content) Show(ctx context.Context, id string) (View, error) {
	c, err := Get(ctx, s.DB, id)
	if err != nil {
		return View{}, err
	}
	rc, err := s.renderContext(ctx, c)
	if err != nil {
		return View{}, err
	}
	return View{Content: c.Content, ContentHash: c.ContentHash, RenderContext: rc}, nil
}

// frozenLongestSQL finds the longest first name per channel among an approved
// campaign's recipients, read now, as the send renders them, and ranked as the segment
// package's byNameLength ranks them. The rule is written again here because the SQL
// guard reads only constants of the same package (NFR-SEC-06).
const frozenLongestSQL = "SELECT " +
	"(array_agg(u.first_name ORDER BY char_length(btrim(u.first_name)) DESC, u.first_name) FILTER (WHERE d.channel = 'sms'))[1], " +
	"(array_agg(u.first_name ORDER BY char_length(btrim(u.first_name)) DESC, u.first_name) FILTER (WHERE d.channel = 'email'))[1] " +
	"FROM deliveries d JOIN users u ON u.id = d.user_id WHERE d.campaign_id = $1::uuid"

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// longer returns the longer of two names by trimmed length, as the count query ranks
// them.
func longer(a, b string) string {
	if utf8.RuneCountInString(strings.TrimSpace(b)) > utf8.RuneCountInString(strings.TrimSpace(a)) {
		return b
	}
	return a
}

const saveContentSQL = "UPDATE campaigns SET status = 'content_ready', content = $3, content_hash = $4, content_edited = false, updated_at = $5 " +
	"WHERE id = $1::uuid AND content_generation_id = $2::uuid AND status = 'audience_ready' RETURNING " + columns

// Run streams the generation to emit and saves the validated copy. It returns the
// campaign with its copy; a *RunError when the stage ended without valid copy; and
// ErrSuperseded when a newer generation, a new audience or a brief edit replaced this
// one, before or after its answer. Every attempt is recorded either way.
func (g *Generation) Run(emit func(llm.Event)) (Campaign, int, error) {
	s := g.owner
	defer g.finish()

	gen, err := llm.NewGenerator(llm.Options{
		Client: s.Client, Clock: s.Clock, Logger: s.Logger, Metrics: s.Metrics, StageTimeout: s.StageTimeout,
	})
	if err != nil {
		return Campaign{}, 0, err
	}
	res, genErr := gen.GenerateStream(g.ctx, ContentTask(s.Call, AppContentForm, g.campaign.Brief, g.audience, g.check), emit)
	attempts := len(res.Attempts)

	// The attempts are recorded even when the caller went away.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(g.ctx), 10*time.Second)
	defer cancel()
	if err := recordAttempts(recordCtx, s.DB, g.campaign.ID, g.runID, llm.StageContent, res.Attempts, s.Clock.Now()); err != nil {
		return Campaign{}, attempts, err
	}
	if errors.Is(context.Cause(g.ctx), ErrSuperseded) {
		return Campaign{}, attempts, ErrSuperseded
	}
	if genErr != nil {
		return Campaign{}, attempts, &RunError{Attempts: attempts, Err: genErr, Errors: lastErrors(res.Attempts)}
	}
	// A cancel that lands after the last answer still wins: the marketer was told that
	// nothing is saved, so nothing is (FR-CNT-09).
	if g.ctx.Err() != nil {
		return Campaign{}, attempts, &RunError{Attempts: attempts, Err: context.Canceled}
	}

	copyText, err := content.Decode(res.Output)
	if err != nil {
		return Campaign{}, attempts, errors.New("campaign: validated content did not decode")
	}
	raw, err := json.Marshal(copyText)
	if err != nil {
		return Campaign{}, attempts, err
	}
	saved, err := scan(s.DB.QueryRow(recordCtx, saveContentSQL, g.campaign.ID, g.runID, raw, content.Hash(copyText), s.Clock.Now()))
	if errors.Is(err, ErrNotFound) {
		// Another generation, a new audience or a brief edit took over meanwhile.
		if why := whyUnchanged(recordCtx, s.DB, g.campaign.ID, g.campaign.BriefRevision); errors.Is(why, ErrApproved) || errors.Is(why, ErrBriefChanged) {
			return Campaign{}, attempts, why
		}
		return Campaign{}, attempts, ErrSuperseded
	}
	return saved, attempts, err
}

// lastErrors are the problems of the last attempt that got an answer.
func lastErrors(attempts []llm.Attempt) []llm.FieldError {
	for i := len(attempts) - 1; i >= 0; i-- {
		if attempts[i].Outcome == llm.OutcomeInvalid {
			return attempts[i].Errors
		}
	}
	return nil
}

// finish releases the run, unless a newer one has already taken its place.
func (g *Generation) finish() {
	s := g.owner
	s.mu.Lock()
	if s.running[g.campaign.ID] == g {
		delete(s.running, g.campaign.ID)
	}
	s.mu.Unlock()
	g.cancel(context.Canceled)
}

// AppContentForm is the form of the content prompt that the app sends (FR-CNT-03). The
// user picked it from the eval's phase 1, which measured both forms (EVAL-01, D-09):
// one-part kept one SMS with the name on 100% of the briefs for Opus 5.5, against 58%.
const AppContentForm = prompts.FormOnePart

// ContentTask is the content call as the app makes it, in a form of the prompt: the
// prompt for the brief, the audience sentence and the worst-case render of chk, the
// schema, the token bound and the validator, rule A included. The eval builds its
// content calls with it, so it measures what the app sends (EVAL-01).
func ContentTask(call config.LLMCall, form prompts.ContentForm, brief, audience string, chk content.Check) llm.Task {
	return llm.Task{
		Request: llm.Request{
			Stage: llm.StageContent, Model: call.Model, Effort: call.Effort, MaxTokens: contentMaxTokens,
			Prefix: prompts.ContentPrefixFor(form), Data: prompts.ContentDataFor(form, brief, audience, chk.Render),
			Schema: content.Schema(),
		},
		AttemptTimeout: call.Timeout,
		Validate:       contentValidator(chk, brief),
	}
}

// contentValidator checks one answer: strict decoding, then every content check against
// the brief and the worst-case render (FR-CNT-01..07), then rule A (FR-CNT-17), which
// binds generated copy only, so a manual edit (FR-CNT-11) does not run it. A decoding
// problem gets one fixed message, since a decoder's text can repeat a key the model
// made up.
func contentValidator(chk content.Check, brief string) llm.Validator {
	return func(raw []byte) []llm.FieldError {
		c, err := content.Decode(raw)
		if err != nil {
			return []llm.FieldError{{Message: content.ErrShape.Error(), Kind: llm.KindSchema, Code: content.CodeShape}}
		}
		var errs []llm.FieldError
		for _, p := range append(content.Validate(c, chk), content.CheckCharacters(c, brief).Problems()...) {
			errs = append(errs, llm.FieldError{Field: p.Field, Message: p.Message, Kind: llm.KindRule, Code: p.Code})
		}
		return errs
	}
}
