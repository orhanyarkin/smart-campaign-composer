package eval

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// DefaultEffort is the EFFORTS value that runs each model at its own default effort
// (EVAL-01, phase 1).
const DefaultEffort = "default"

// The CASES values.
const (
	CasesAll    = "all"
	CasesSample = "sample"
)

// Options are the run parameters, the make variables of EVAL-01.
type Options struct {
	// Models to compare. They run cheapest first, whatever the order given.
	Models []string `json:"models"`
	// Efforts to run each model at; DefaultEffort is each model's own default.
	Efforts []string `json:"efforts"`
	// Repeat runs every case this many times.
	Repeat int `json:"repeat"`
	// Cases is CasesAll or CasesSample.
	Cases string `json:"cases"`
	// Calls keeps the run to these calls.
	Calls []llm.Stage `json:"calls"`
	// Forms of the content prompt; the content call runs once per form.
	Forms []prompts.ContentForm `json:"forms"`
	// MaxUSD is the cap of this run (EVAL_MAX_USD).
	MaxUSD float64 `json:"max_usd"`
	// Yes confirms the run (YES=1).
	Yes bool `json:"-"`
	// Label names the run's files.
	Label string `json:"label"`
}

// Config is one thing the eval scores: a call of one model at one effort, and for the
// content call, one form of the prompt.
type Config struct {
	Stage  llm.Stage           `json:"stage"`
	Model  string              `json:"model"`
	Effort string              `json:"effort"`
	Form   prompts.ContentForm `json:"form,omitempty"`
}

func (c Config) String() string {
	s := string(c.Stage) + " " + c.Model + " " + c.Effort
	if c.Form != "" {
		s += " " + string(c.Form)
	}
	return s
}

// Plan is what a run will do: every config over every case, Repeat times, in order.
type Plan struct {
	Configs []Config
	Cases   []Case
	Repeat  int
}

// Calls is the number of LLM stages the plan runs; each makes 1 to 3 attempts.
func (p Plan) Calls() int { return len(p.Configs) * len(p.Cases) * p.Repeat }

// NewPlan checks the options and orders the configs: models from the cheapest to the
// most expensive, so a cap stop loses only the rest of the most expensive one; for
// each model its efforts in the order given; the audience call before the content call.
func NewPlan(o Options, all []Case, prices Prices) (Plan, error) {
	var errs []error
	cases := all
	switch o.Cases {
	case CasesAll, "":
	case CasesSample:
		cases = Sample(all)
	default:
		errs = append(errs, fmt.Errorf("CASES=%q is not %s or %s", o.Cases, CasesAll, CasesSample))
	}
	if o.Repeat < 1 {
		errs = append(errs, fmt.Errorf("REPEAT=%d must be at least 1", o.Repeat))
	}
	if !(o.MaxUSD > 0) {
		errs = append(errs, fmt.Errorf("EVAL_MAX_USD=%v must be above 0", o.MaxUSD))
	}
	if len(o.Models) == 0 || len(o.Efforts) == 0 || len(o.Calls) == 0 {
		errs = append(errs, errors.New("MODELS, EFFORTS and CALLS each need at least one value"))
	}
	for _, s := range o.Calls {
		if s != llm.StageAudience && s != llm.StageContent {
			errs = append(errs, fmt.Errorf("CALLS has %q; use %s, %s or both", s, llm.StageAudience, llm.StageContent))
		}
	}
	if slices.Contains(o.Calls, llm.StageContent) && len(o.Forms) == 0 {
		errs = append(errs, errors.New("SMS_PROMPT needs at least one form for the content call"))
	}
	for _, f := range o.Forms {
		if !slices.Contains(prompts.ContentForms, f) {
			errs = append(errs, fmt.Errorf("SMS_PROMPT has %q; use %s", f, join(prompts.ContentForms, " or ")))
		}
	}
	for _, m := range o.Models {
		if _, priced := prices.Models[m]; !priced {
			errs = append(errs, fmt.Errorf("MODELS has %q, which has no price in the price file", m))
		}
	}

	var configs []Config
	for _, model := range prices.cheapestFirst(dedupe(o.Models)) {
		var efforts []string
		for _, e := range o.Efforts {
			if e == DefaultEffort {
				e = config.DefaultEffort(model)
			}
			if err := config.CheckModelEffort(model, e); err != nil {
				errs = append(errs, err)
				continue
			}
			efforts = append(efforts, e)
		}
		for _, effort := range dedupe(efforts) {
			for _, stage := range []llm.Stage{llm.StageAudience, llm.StageContent} {
				if !slices.Contains(o.Calls, stage) {
					continue
				}
				if stage == llm.StageAudience {
					configs = append(configs, Config{Stage: stage, Model: model, Effort: effort})
					continue
				}
				for _, form := range dedupe(o.Forms) {
					configs = append(configs, Config{Stage: stage, Model: model, Effort: effort, Form: form})
				}
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Plan{}, err
	}
	return Plan{Configs: configs, Cases: cases, Repeat: o.Repeat}, nil
}

// Estimate is what a plan is expected to cost before it runs (EVAL-01).
type Estimate struct {
	Calls int `json:"calls"`
	// Expected assumes one attempt per call, at the price file's token sizes.
	Expected float64 `json:"expected_usd"`
	// Worst assumes every call uses all its attempts, each at its whole input and
	// max_tokens of output. It is printed, not gated.
	Worst float64 `json:"worst_usd"`
	// MaxRequests is the FR-LLM-01 bound: attempts times the SDK's tries.
	MaxRequests int `json:"max_requests"`
}

// Estimate prices the plan. maxTokens gives each call's max_tokens, and maxRetries is
// LLM_MAX_RETRIES.
func (p Plan) Estimate(prices Prices, maxTokens map[llm.Stage]int, maxRetries int) Estimate {
	e := Estimate{Calls: p.Calls(), MaxRequests: p.Calls() * llm.MaxAttempts * (1 + maxRetries)}
	per := float64(len(p.Cases) * p.Repeat)
	for _, c := range p.Configs {
		e.Expected += per * prices.expected(c.Model, c.Stage)
		input := prices.Estimate.PerCall[c.Model][c.Stage].Input
		e.Worst += per * llm.MaxAttempts * prices.Ceiling(c.Model, input, maxTokens[c.Stage])
	}
	return e
}

func dedupe[T comparable](in []T) []T {
	var out []T
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// join writes values of a string type with sep between them.
func join[T ~string](values []T, sep string) string {
	s := make([]string, len(values))
	for i, v := range values {
		s[i] = string(v)
	}
	return strings.Join(s, sep)
}

// variables writes the make variables of a run as one line, for the report and the
// ledger. The report also names REPEAT, which the ledger leaves out.
func variables(o Options, withRepeat bool) string {
	s := fmt.Sprintf("MODELS=%q EFFORTS=%q CASES=%s CALLS=%q SMS_PROMPT=%q",
		strings.Join(o.Models, " "), strings.Join(o.Efforts, " "), o.Cases, join(o.Calls, " "), join(o.Forms, " "))
	if withRepeat {
		s += fmt.Sprintf(" REPEAT=%d", o.Repeat)
	}
	return s + fmt.Sprintf(" EVAL_MAX_USD=%g", o.MaxUSD)
}
