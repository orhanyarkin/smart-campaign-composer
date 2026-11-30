package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// Price is what a model costs, in USD per million tokens. Each entry names its source
// and the day it was checked (EVAL-01).
type Price struct {
	Input      float64 `json:"input"`
	CacheWrite float64 `json:"cache_write_5m"`
	CacheRead  float64 `json:"cache_read"`
	Output     float64 `json:"output"`
	Source     string  `json:"source"`
	Checked    string  `json:"checked"`
	Note       string  `json:"note,omitempty"`
}

// Tokens is the assumed size of one call, for the estimate before a run.
type Tokens struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

// Prices is eval/prices.json: the price of each model and the token sizes the estimate
// assumes per call. The sizes say where they come from (Basis); the sample run replaces
// the first assumption with what it measured.
type Prices struct {
	Unit     string           `json:"unit"`
	Models   map[string]Price `json:"models"`
	Estimate struct {
		Basis   string                          `json:"basis"`
		PerCall map[string]map[llm.Stage]Tokens `json:"per_call"`
	} `json:"estimate"`
}

// LoadPrices reads the price file. Every supported model must have a price with a
// source and a checked date, and an estimate for both calls.
func LoadPrices(path string) (Prices, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is the eval's own price file, set by cmd/eval
	if err != nil {
		return Prices{}, fmt.Errorf("eval: reading the prices: %w", err)
	}
	return parsePrices(raw)
}

func parsePrices(raw []byte) (Prices, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var p Prices
	if err := dec.Decode(&p); err != nil {
		return Prices{}, fmt.Errorf("eval: the price file: %w", err)
	}
	for _, model := range config.SupportedModels() {
		pr, ok := p.Models[model]
		switch {
		case !ok:
			return Prices{}, fmt.Errorf("eval: the price file has no price for %s", model)
		case pr.Input <= 0 || pr.Output <= 0 || pr.CacheWrite <= 0 || pr.CacheRead <= 0:
			return Prices{}, fmt.Errorf("eval: the price of %s must be positive in every column", model)
		case pr.Source == "" || pr.Checked == "":
			return Prices{}, fmt.Errorf("eval: the price of %s needs a source and a checked date", model)
		}
		for _, stage := range []llm.Stage{llm.StageAudience, llm.StageContent} {
			if t := p.Estimate.PerCall[model][stage]; t.Input <= 0 || t.Output <= 0 {
				return Prices{}, fmt.Errorf("eval: the price file has no estimate for the %s call of %s", stage, model)
			}
		}
	}
	return p, nil
}

const perMillion = 1e6

// Cost is the cost of usage on model, cache writes and reads at their own prices.
func (p Prices) Cost(model string, u llm.Usage) float64 {
	pr := p.Models[model]
	return (float64(u.InputTokens)*pr.Input + float64(u.CacheCreationInputTokens)*pr.CacheWrite +
		float64(u.CacheReadInputTokens)*pr.CacheRead + float64(u.OutputTokens)*pr.Output) / perMillion
}

// Ceiling is the most one request can cost: its whole input uncached and max_tokens of
// output. An attempt whose usage was lost is charged at it (EVAL-01).
func (p Prices) Ceiling(model string, inputTokens int64, maxTokens int) float64 {
	pr := p.Models[model]
	return (float64(inputTokens)*pr.Input + float64(maxTokens)*pr.Output) / perMillion
}

// expected is the assumed cost of one call of stage on model, with one attempt.
func (p Prices) expected(model string, stage llm.Stage) float64 {
	t := p.Estimate.PerCall[model][stage]
	return p.Cost(model, llm.Usage{InputTokens: t.Input, OutputTokens: t.Output})
}

// cheapestFirst orders models by their output price, then their input price: output
// is most of a call's cost (A-42).
func (p Prices) cheapestFirst(models []string) []string {
	out := slices.Clone(models)
	slices.SortStableFunc(out, func(a, b string) int {
		pa, pb := p.Models[a], p.Models[b]
		if pa.Output != pb.Output {
			return cmpFloat(pa.Output, pb.Output)
		}
		return cmpFloat(pa.Input, pb.Input)
	})
	return out
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
