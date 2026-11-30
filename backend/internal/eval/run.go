package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// The ways a run ends before its first call. cmd/eval turns each into an exit code.
var (
	// ErrNoKey: there is no ANTHROPIC_API_KEY, so nothing was called.
	ErrNoKey = errors.New("ANTHROPIC_API_KEY is not set, so the eval made no call. Put the key of the project's workspace in .env (README, Eval)")
	// ErrOverCap: the expected cost is above EVAL_MAX_USD.
	ErrOverCap = errors.New("the expected cost is above EVAL_MAX_USD, so the eval did not start. Raise EVAL_MAX_USD or run fewer models, cases or efforts")
	// ErrNotConfirmed: YES=1 was not given. Printing the estimate was all it did.
	ErrNotConfirmed = errors.New("this was the estimate only. Add YES=1 to run it; that spends real money")
)

// errCapReached is what the capped client returns instead of making a request once the
// run's spend reached its cap.
var errCapReached = errors.New("eval: the run's cap was reached")

// Runner runs the eval. Everything that touches the outside world comes in here.
type Runner struct {
	// NewClient makes the real client. It is called only after every check passed, so a
	// run that stops at a check never builds one.
	NewClient func() (llm.Streamer, error)
	KeySet    bool
	Clock     clock.Clock
	Out       io.Writer
	// ResultsDir is where the record, the report and the ledger go.
	ResultsDir string
	Prices     Prices
	Settings   content.Settings
	// The app's time limits and retries (config.LoadEval).
	AudienceTimeout time.Duration
	ContentTimeout  time.Duration
	StageTimeout    time.Duration
	MaxRetries      int
	// Commit names the code the run is built from (make passes the git revision).
	Commit string
}

// promptKey names a config's fixed prompt: the call, and for the content call its form.
func promptKey(c Config) string {
	if c.Form == "" {
		return string(c.Stage)
	}
	return string(c.Stage) + " " + string(c.Form)
}

// Result is a finished run, partial or not.
type Result struct {
	RecordPath string
	ReportPath string
	Partial    bool
	Spent      float64
}

// maxTokens returns the max_tokens of each call, as the app sets them.
func maxTokens() map[llm.Stage]int {
	call := config.LLMCall{Model: "x", Effort: "x", Timeout: time.Second}
	return map[llm.Stage]int{
		llm.StageAudience: campaign.AudienceTask(segment.Catalog{}, call, "x").MaxTokens,
		llm.StageContent:  campaign.ContentTask(call, campaign.AppContentForm, "x", "x", content.Check{}).MaxTokens,
	}
}

// Run prints the plan and its estimate, checks the key, the cap and the confirmation,
// then runs every call one at a time and writes the record, the report and the ledger
// row. A run that the cap stops is a Result with Partial set, not an error.
func (r *Runner) Run(ctx context.Context, o Options) (Result, error) {
	all, err := Cases()
	if err != nil {
		return Result{}, err
	}
	plan, err := NewPlan(o, all, r.Prices)
	if err != nil {
		return Result{}, err
	}
	est := plan.Estimate(r.Prices, maxTokens(), r.MaxRetries)
	r.printPlan(plan, est, o)

	switch {
	case !r.KeySet:
		return Result{}, ErrNoKey
	case est.Expected > o.MaxUSD:
		return Result{}, ErrOverCap
	case !o.Yes:
		return Result{}, ErrNotConfirmed
	}
	client, err := r.NewClient()
	if err != nil {
		return Result{}, err
	}
	return r.execute(ctx, plan, est, o, client)
}

func (r *Runner) printPlan(p Plan, e Estimate, o Options) {
	_, _ = fmt.Fprintf(r.Out, "Plan: %d calls, %d cases × %d configs × repeat %d. Calls run one at a time.\n", e.Calls, len(p.Cases), len(p.Configs), p.Repeat)
	for _, c := range p.Configs {
		_, _ = fmt.Fprintf(r.Out, "  %s\n", c)
	}
	_, _ = fmt.Fprintf(r.Out, "Expected cost: $%.2f (one attempt per call; %s).\n", e.Expected, r.Prices.Estimate.Basis)
	_, _ = fmt.Fprintf(r.Out, "Worst-case bound: $%.2f (every call using all %d attempts at max_tokens; at most %d HTTP requests). Printed, not gated.\n",
		e.Worst, llm.MaxAttempts, e.MaxRequests)
	_, _ = fmt.Fprintf(r.Out, "Cap (EVAL_MAX_USD): $%.2f. The run stops when its spend reaches it, within one attempt.\n", o.MaxUSD)
}

// execute runs the plan with the capped client.
func (r *Runner) execute(ctx context.Context, plan Plan, est Estimate, o Options, inner llm.Streamer) (Result, error) {
	if err := os.MkdirAll(r.ResultsDir, 0o750); err != nil {
		return Result{}, err
	}
	started := r.Clock.Now().UTC()
	path, f, err := createRecord(r.ResultsDir, started, label(o))
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = f.Close() }()
	w := recordWriter{f: f}

	header := Header{
		Type: "run", Label: label(o), Started: started.Format(time.RFC3339), Options: o, CasesHash: CasesHash(),
		Settings: r.Settings, LongestName: seed.LongestName, Cities: seed.Cities(), Estimate: est,
		MaxRetries: r.MaxRetries, Prices: r.Prices.Models, Commit: r.Commit, Prefixes: map[string]string{},
	}
	env := newCallEnv(header)
	header.Schemas = map[string]json.RawMessage{}
	for _, cfg := range plan.Configs {
		task := env.task(cfg, plan.Cases[0], r)
		header.Prefixes[promptKey(cfg)] = task.Prefix
		schema, err := json.Marshal(task.Schema)
		if err != nil {
			return Result{}, err
		}
		header.Schemas[string(cfg.Stage)] = schema
	}
	if err := w.write(header); err != nil {
		return Result{}, err
	}

	capped := &cappedClient{inner: inner, prices: r.Prices, cap: o.MaxUSD}
	gen, err := llm.NewGenerator(llm.Options{
		Client: capped, Clock: r.Clock, Logger: slog.New(slog.DiscardHandler), StageTimeout: r.StageTimeout,
	})
	if err != nil {
		return Result{}, err
	}

	done, partial := 0, false
	total := plan.Calls()
run:
	for _, cfg := range plan.Configs {
		for _, c := range plan.Cases {
			for rep := 1; rep <= plan.Repeat; rep++ {
				if capped.reached() {
					partial = true
					break run
				}
				call := r.runCall(ctx, gen, capped, env, cfg, c, rep)
				if err := w.write(call); err != nil {
					return Result{}, err
				}
				done++
				r.progress(done, total, call, capped.spentUSD())
				if call.Error == ErrorStoppedAtCap {
					partial = true
					break run
				}
				if ctx.Err() != nil {
					partial = true
					break run
				}
			}
		}
	}

	end := End{Type: "end", Finished: r.Clock.Now().UTC().Format(time.RFC3339), Partial: partial, SpentUSD: capped.spentUSD()}
	if err := w.write(end); err != nil {
		return Result{}, err
	}
	rec, err := ReadRecord(path)
	if err != nil {
		return Result{}, err
	}
	reportPath, err := WriteReport(rec, path)
	if err != nil {
		return Result{}, err
	}
	if err := AppendLedger(filepath.Join(r.ResultsDir, "ledger.md"), rec, filepath.Base(reportPath)); err != nil {
		return Result{}, err
	}
	if partial {
		_, _ = fmt.Fprintf(r.Out, "PARTIAL: the run stopped at its cap or was interrupted after %d of %d calls. Everything it paid for is in the record.\n", done, total)
	}
	_, _ = fmt.Fprintf(r.Out, "Spent (computed from usage): $%.4f. Record: %s. Report: %s.\n", capped.spentUSD(), path, reportPath)
	return Result{RecordPath: path, ReportPath: reportPath, Partial: partial, Spent: capped.spentUSD()}, nil
}

func (r *Runner) progress(done, total int, c Call, spent float64) {
	status := "valid"
	if c.Error != "" {
		status = c.Error
	}
	_, _ = fmt.Fprintf(r.Out, "[%d/%d] %s %s: %s in %d attempt(s), %.1fs, $%.4f (run $%.4f)\n",
		done, total, c.Config(), c.Case, status, len(c.Attempts), float64(c.StageMS)/1000, c.CostUSD, spent)
}

// callEnv is what every call of a run is built from: the catalog and the worst-case
// render context, as the header records them, so grading again builds the same ones.
type callEnv struct {
	catalog segment.Catalog
	longest content.RenderContext
}

func newCallEnv(h Header) callEnv {
	return callEnv{
		catalog: segment.Catalog{Cities: h.Cities},
		longest: content.NewRenderContext(h.Settings, h.LongestName),
	}
}

// task builds the app's call for a case.
func (e callEnv) task(cfg Config, c Case, r *Runner) llm.Task {
	if cfg.Stage == llm.StageAudience {
		return campaign.AudienceTask(e.catalog, config.LLMCall{Model: cfg.Model, Effort: cfg.Effort, Timeout: r.AudienceTimeout}, c.Brief)
	}
	chk := content.Check{Brief: content.ExtractFacts(c.Brief), Render: e.longest}
	call := config.LLMCall{Model: cfg.Model, Effort: cfg.Effort, Timeout: r.ContentTimeout}
	return campaign.ContentTask(call, cfg.Form, c.Brief, segment.Describe(c.Gold).Sentence, chk)
}

// runCall runs one stage and records it.
func (r *Runner) runCall(ctx context.Context, gen *llm.Generator, capped *cappedClient, env callEnv, cfg Config, c Case, rep int) Call {
	task := env.task(cfg, c, r)
	capped.startStage()

	// The time to the first text of each streamed attempt.
	firstDelta := map[int]time.Duration{}
	var attemptStart time.Time
	emit := func(ev llm.Event) {
		switch ev.Kind {
		case llm.EventAttempt:
			attemptStart = r.Clock.Now()
		case llm.EventDelta:
			if _, seen := firstDelta[ev.Attempt]; !seen {
				firstDelta[ev.Attempt] = r.Clock.Now().Sub(attemptStart)
			}
		}
	}

	started := r.Clock.Now()
	var res llm.Result
	var genErr error
	if cfg.Stage == llm.StageContent {
		res, genErr = gen.GenerateStream(ctx, task, emit)
	} else {
		res, genErr = gen.Generate(ctx, task)
	}
	call := Call{
		Type: "call", Case: c.ID, Category: c.Category, Stage: cfg.Stage, Model: cfg.Model, Effort: cfg.Effort,
		Form: cfg.Form, Repeat: rep, StageMS: r.Clock.Now().Sub(started).Milliseconds(),
	}
	charges := capped.stageCharges()
	for i, a := range res.Attempts {
		rec := Attempt{
			N: a.Number, Outcome: string(a.Outcome), Reason: string(a.Reason), Raw: a.Raw, StopReason: string(a.StopReason),
			Usage: usageJSON(a.Usage), LatencyMS: a.Latency.Milliseconds(),
		}
		if d, ok := firstDelta[a.Number]; ok {
			ms := d.Milliseconds()
			rec.FirstDeltaMS = &ms
		}
		if i < len(charges) {
			rec.ServedModel, rec.LostUsage, rec.CostUSD = charges[i].servedModel, charges[i].lost, charges[i].usd
		}
		call.CostUSD += rec.CostUSD
		call.Attempts = append(call.Attempts, rec)
	}
	switch {
	case errors.Is(genErr, errCapReached):
		call.Error = ErrorStoppedAtCap
	case genErr != nil:
		call.Error = string(llm.CodeOf(genErr))
		if call.Error == "" {
			call.Error = "error"
		}
	}
	return call
}

// createRecord opens a new record file named <date>-<label>.jsonl, with -2, -3 and so
// on when the name is taken, so no run overwrites another.
func createRecord(dir string, now time.Time, label string) (string, *os.File, error) {
	base := now.Format("2006-01-02") + "-" + label
	for n := 1; n < 100; n++ {
		name := base
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		path := filepath.Join(dir, name+".jsonl")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640) //nolint:gosec // G304: a new file in the results directory
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return path, f, err
	}
	return "", nil, fmt.Errorf("eval: too many runs named %s", base)
}

func label(o Options) string {
	if o.Label != "" {
		return o.Label
	}
	if o.Cases == CasesSample {
		return "sample"
	}
	return "run"
}

// cappedClient spends through the real client until the run's cap: before each request
// it checks the spend, and after it adds the request's cost. Calls run one at a time,
// so the cap is passed by at most one attempt (EVAL-01).
type cappedClient struct {
	inner  llm.Streamer
	prices Prices
	cap    float64

	mu      sync.Mutex
	spent   float64
	charges []charge // of the current stage, one per request
}

type charge struct {
	usd         float64
	lost        bool
	servedModel string
}

var _ llm.Streamer = (*cappedClient)(nil)

func (c *cappedClient) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	return c.call(req, func() (llm.Response, error) { return c.inner.Complete(ctx, req) })
}

func (c *cappedClient) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	return c.call(req, func() (llm.Response, error) { return c.inner.Stream(ctx, req, onText) })
}

func (c *cappedClient) call(req llm.Request, do func() (llm.Response, error)) (llm.Response, error) {
	if c.reached() {
		return llm.Response{}, errCapReached
	}
	resp, err := do()
	ch := charge{servedModel: resp.Model}
	switch {
	case err == nil:
		ch.usd = c.prices.Cost(req.Model, resp.Usage)
	case isUnbilled(err):
		// An HTTP error answer after the SDK's retries: assumed not billed (FR-LLM-01).
	default:
		// The answer may have begun and been billed, but its usage is lost: a broken
		// stream, a timeout. Charge the ceiling.
		ch.usd, ch.lost = c.prices.Ceiling(req.Model, inputTokens(req), req.MaxTokens), true
	}
	c.mu.Lock()
	c.spent += ch.usd
	c.charges = append(c.charges, ch)
	c.mu.Unlock()
	return resp, err
}

// isUnbilled is an error the API answered with a status, which carries no usage.
func isUnbilled(err error) bool {
	_, ok := errors.AsType[*llm.APIError](err)
	return ok
}

// inputTokens estimates a request's input for its ceiling at two bytes per token. The
// estimate is meant to be a high one: Turkish and English text are thought to run at
// about three to four bytes per token (assumption, no source). Nothing here measures
// it, so the ceiling is only as high as that assumption holds.
func inputTokens(req llm.Request) int64 { return int64(len(req.Prefix)+len(req.Data)) / 2 }

func (c *cappedClient) reached() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spent >= c.cap
}

func (c *cappedClient) spentUSD() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spent
}

func (c *cappedClient) startStage() {
	c.mu.Lock()
	c.charges = nil
	c.mu.Unlock()
}

func (c *cappedClient) stageCharges() []charge {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]charge(nil), c.charges...)
}
