package eval

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// The exit codes of cmd/eval.
const (
	ExitOK      = 0
	ExitFailed  = 1
	ExitNoKey   = 2
	ExitOverCap = 3
)

// ClientFactory builds the real LLM client from the eval's configuration.
type ClientFactory func(cfg config.Eval) (llm.Streamer, error)

// Main is cmd/eval: `run` (the default) runs the eval, and `report -run <record>`
// grades a recorded run again and rewrites its report, with no call. With several records
// and a label it writes one report over all their calls. Make passes the make variables
// of EVAL-01 as the flags below.
func Main(args []string, env config.Lookup, stdout, stderr io.Writer, newClient ClientFactory, clk clock.Clock) int {
	if len(args) > 0 && args[0] == "report" {
		return mainReport(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}

	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	models := fs.String("models", "claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5", "MODELS: the models to compare, space-separated")
	efforts := fs.String("efforts", DefaultEffort, `EFFORTS: the efforts, space-separated; "default" is each model's own`)
	repeat := fs.Int("repeat", 1, "REPEAT: runs per case")
	cases := fs.String("cases", CasesAll, "CASES: all or sample (one case per category)")
	calls := fs.String("calls", "audience content", "CALLS: audience, content, or both")
	forms := fs.String("sms-prompt", "", "SMS_PROMPT: the content prompt forms, space-separated (default: the app's form)")
	maxUSD := fs.Float64("max-usd", 5, "EVAL_MAX_USD: the cap of this run")
	yes := fs.Bool("yes", false, "YES=1: run it; without it, only the estimate is printed")
	label := fs.String("label", "", "LABEL: names the run's files (default: sample or run)")
	commit := fs.String("commit", "", "the git revision the run is built from (make passes it)")
	pricesPath := fs.String("prices", "/eval/prices.json", "the price file")
	results := fs.String("results", "/eval/results", "the results directory")
	if err := fs.Parse(args); err != nil {
		return ExitFailed
	}

	cfg, err := config.LoadEval(env)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "eval:", err)
		return ExitFailed
	}
	prices, err := LoadPrices(*pricesPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return ExitFailed
	}
	formList := strings.Fields(*forms)
	if len(formList) == 0 {
		formList = []string{string(campaign.AppContentForm)}
	}
	o := Options{
		Models: strings.Fields(*models), Efforts: strings.Fields(*efforts), Repeat: *repeat, Cases: *cases,
		Calls: stages(strings.Fields(*calls)), Forms: contentForms(formList), MaxUSD: *maxUSD, Yes: *yes, Label: *label,
	}
	r := &Runner{
		NewClient: func() (llm.Streamer, error) { return newClient(cfg) },
		KeySet:    cfg.AnthropicAPIKey.IsSet(), Clock: clk, Out: stdout, ResultsDir: *results, Prices: prices,
		Settings: cfg.Content.Settings(), AudienceTimeout: cfg.AudienceTimeout, ContentTimeout: cfg.ContentTimeout,
		StageTimeout: cfg.StageTimeout, MaxRetries: cfg.MaxRetries, Commit: *commit,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	res, err := r.Run(ctx, o)
	switch {
	case errors.Is(err, ErrNotConfirmed):
		_, _ = fmt.Fprintln(stdout, "eval:", err)
		return ExitOK
	case errors.Is(err, ErrNoKey):
		_, _ = fmt.Fprintln(stderr, "eval:", err)
		return ExitNoKey
	case errors.Is(err, ErrOverCap):
		_, _ = fmt.Fprintln(stderr, "eval:", err)
		return ExitOverCap
	case err != nil:
		_, _ = fmt.Fprintln(stderr, "eval:", err)
		return ExitFailed
	}
	if res.Partial {
		_, _ = fmt.Fprintln(stdout, "The run is partial; see the report.")
	}
	return ExitOK
}

func mainReport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("eval report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	run := fs.String("run", "", "the record to grade again: eval/results/<date>-<label>.jsonl; several, space-separated, are pooled into one report")
	label := fs.String("label", "", "names a pooled report")
	if err := fs.Parse(args); err != nil {
		return ExitFailed
	}
	paths := strings.Fields(*run)
	if len(paths) == 0 {
		_, _ = fmt.Fprintln(stderr, "eval report: give the record with -run (make eval-report RUN=<file>)")
		return ExitFailed
	}
	recs := make([]Record, len(paths))
	for i, p := range paths {
		var err error
		if recs[i], err = ReadRecord(p); err != nil {
			_, _ = fmt.Fprintln(stderr, "eval report:", err)
			return ExitFailed
		}
	}
	rec, target := recs[0], paths[0]
	if len(recs) > 1 {
		var err error
		if rec, err = Pool(*label, recs); err != nil {
			_, _ = fmt.Fprintln(stderr, "eval report:", err)
			return ExitFailed
		}
		// A run's own report must not be overwritten by a pooled one.
		target = pooledPath(rec, paths[0])
		if _, err := os.Stat(target); err == nil {
			_, _ = fmt.Fprintf(stderr, "eval report: %s is a run's record; give the pooled report another label\n", target)
			return ExitFailed
		}
	}
	path, err := WriteReport(rec, target)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "eval report:", err)
		return ExitFailed
	}
	_, _ = fmt.Fprintf(stdout, "Graded %d calls again, with no API call. Report: %s\n", len(rec.Calls), path)
	return ExitOK
}

func stages(s []string) []llm.Stage {
	out := make([]llm.Stage, len(s))
	for i, v := range s {
		out[i] = llm.Stage(v)
	}
	return out
}

func contentForms(s []string) []prompts.ContentForm {
	out := make([]prompts.ContentForm, len(s))
	for i, v := range s {
		out[i] = prompts.ContentForm(v)
	}
	return out
}
