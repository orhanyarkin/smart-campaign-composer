package eval_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
)

// Every test here runs on a scripted client or on recorded answers: none needs a key or
// a network (NFR-TST-01).

var epoch = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// pricesPath is the committed price file, so the tests also check that it loads.
const pricesPath = "../../../eval/prices.json"

func testPrices(t *testing.T) eval.Prices {
	t.Helper()
	p, err := eval.LoadPrices(pricesPath)
	if err != nil {
		t.Fatalf("LoadPrices: %v", err)
	}
	return p
}

func noEnv(string) (string, bool) { return "", false }

// settings are the configuration defaults, as the eval reads them with no environment.
func settings(t *testing.T) content.Settings {
	t.Helper()
	cfg, err := config.LoadEval(noEnv)
	if err != nil {
		t.Fatalf("LoadEval: %v", err)
	}
	return cfg.Content.Settings()
}

func cases(t *testing.T) []eval.Case {
	t.Helper()
	cs, err := eval.Cases()
	if err != nil {
		t.Fatalf("Cases: %v", err)
	}
	return cs
}

func caseByID(t *testing.T, id string) eval.Case {
	t.Helper()
	for _, c := range cases(t) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no case %s", id)
	return eval.Case{}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// header is a record header with the defaults the runner writes.
func header(t *testing.T) eval.Header {
	t.Helper()
	return eval.Header{
		Type: "run", Label: "test", Started: epoch.Format(time.RFC3339), Settings: settings(t),
		LongestName: seed.LongestName, Cities: seed.Cities(),
		Options: eval.Options{Repeat: 1, Cases: eval.CasesAll, MaxUSD: 1},
	}
}

// recorded is one recorded call whose attempts answered with raws, in order.
func recorded(c eval.Case, stage llm.Stage, raws ...string) eval.Call {
	call := eval.Call{Type: "call", Case: c.ID, Category: c.Category, Stage: stage, Model: "claude-haiku-5-5", Effort: "medium", Repeat: 1}
	if stage == llm.StageContent {
		call.Form = prompts.FormCurrent
	}
	for i, raw := range raws {
		call.Attempts = append(call.Attempts, eval.Attempt{N: i + 1, Outcome: "invalid", Raw: raw, StopReason: "end_turn"})
	}
	return call
}

// grade grades one recorded call.
func grade(t *testing.T, call eval.Call) eval.Graded {
	t.Helper()
	g, err := eval.Grade(eval.Record{Header: header(t), Calls: []eval.Call{call}, End: &eval.End{Type: "end"}})
	if err != nil {
		t.Fatalf("Grade: %v", err)
	}
	return g
}

// oracleSteps answers every call of a plan with its case's gold answer, as a model
// that gets everything right on the first attempt would. Each answer reports usage and
// the model that served it.
func oracleSteps(t *testing.T, plan eval.Plan, usage llm.Usage, took time.Duration) []llmtest.Step {
	t.Helper()
	var steps []llmtest.Step
	for _, cfg := range plan.Configs {
		for _, c := range plan.Cases {
			for range plan.Repeat {
				text := mustJSON(t, c.Reference)
				if cfg.Stage == llm.StageAudience {
					text = mustJSON(t, c.Gold)
				}
				steps = append(steps, llmtest.Step{
					Response: llm.Response{Text: text, StopReason: llm.StopEndTurn, Usage: usage, Model: cfg.Model},
					Advance:  took,
				})
			}
		}
	}
	return steps
}

// runner is a Runner on a scripted client, a fake clock and a temporary results
// directory. made counts the clients it built.
type runner struct {
	*eval.Runner
	out  *bytes.Buffer
	made int
}

func newRunner(t *testing.T, client llm.Streamer, clk *clock.Fake) *runner {
	t.Helper()
	r := &runner{out: &bytes.Buffer{}}
	r.Runner = &eval.Runner{
		NewClient: func() (llm.Streamer, error) { r.made++; return client, nil },
		KeySet:    true, Clock: clk, Out: r.out, ResultsDir: t.TempDir(), Prices: testPrices(t),
		Settings: settings(t), AudienceTimeout: time.Minute, ContentTimeout: 2 * time.Minute,
		StageTimeout: 3 * time.Minute, MaxRetries: 2,
	}
	return r
}

// options are phase 1's defaults on the sample, with a cap no test reaches by accident.
func options() eval.Options {
	return eval.Options{
		Models: []string{"claude-haiku-5-5"}, Efforts: []string{eval.DefaultEffort}, Repeat: 1, Cases: eval.CasesSample,
		Calls: []llm.Stage{llm.StageAudience, llm.StageContent}, Forms: []prompts.ContentForm{prompts.FormCurrent},
		MaxUSD: 5, Yes: true,
	}
}

func plan(t *testing.T, o eval.Options) eval.Plan {
	t.Helper()
	p, err := eval.NewPlan(o, cases(t), testPrices(t))
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	return p
}
