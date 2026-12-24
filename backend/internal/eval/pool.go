package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// Pool puts the calls of several runs into one record, so the report counts its rates
// and percentiles over every call instead of averaging the runs (D-09, the final of a
// model comparison: single-repeat runs that alternate). The runs must have measured the
// same thing: the same cases, prompts, schemas, render settings and prices.
func Pool(label string, recs []Record) (Record, error) {
	if label == "" || len(recs) < 2 {
		return Record{}, errors.New("eval: a pooled report needs a label and at least two records")
	}
	out := Record{Header: recs[0].Header, End: &End{Type: "end"}}
	h := &out.Header
	h.Label, h.Estimate = label, Estimate{}
	h.Prefixes, h.Schemas = map[string]string{}, map[string]json.RawMessage{}
	seen := map[string]bool{}
	for _, rec := range recs {
		r := rec.Header
		id := r.Label + " " + r.Started
		if seen[id] {
			return Record{}, fmt.Errorf("eval: the run %s is given twice", id)
		}
		seen[id] = true
		if r.CasesHash != h.CasesHash || r.Options.Cases != h.Options.Cases || r.LongestName != h.LongestName || r.MaxRetries != h.MaxRetries ||
			!reflect.DeepEqual(r.Settings, h.Settings) || !reflect.DeepEqual(r.Cities, h.Cities) || !reflect.DeepEqual(r.Prices, h.Prices) {
			return Record{}, fmt.Errorf("eval: the run %s has other cases, settings or prices than %s", id, recs[0].Header.Label)
		}
		for k, v := range r.Prefixes {
			if old, ok := h.Prefixes[k]; ok && old != v {
				return Record{}, fmt.Errorf("eval: the run %s sent another %s prompt", id, k)
			}
			h.Prefixes[k] = v
		}
		for k, v := range r.Schemas {
			if old, ok := h.Schemas[k]; ok && string(old) != string(v) {
				return Record{}, fmt.Errorf("eval: the run %s sent another %s schema", id, k)
			}
			h.Schemas[k] = v
		}
		h.Estimate.Calls += r.Estimate.Calls
		h.Estimate.Expected += r.Estimate.Expected
		h.Estimate.Worst += r.Estimate.Worst
		out.Runs = append(out.Runs, r)
		out.Calls = append(out.Calls, rec.Calls...)
		out.End.Partial = out.End.Partial || rec.Partial()
		out.End.SpentUSD += rec.Spent()
	}
	return out, nil
}

// pooledPath is where a pooled report goes: next to the first record, named by the day
// of its run and the label.
func pooledPath(rec Record, firstRecord string) string {
	return filepath.Join(filepath.Dir(firstRecord), dateOf(rec.Header.Started)+"-"+rec.Header.Label+".jsonl")
}

// writePooled writes the numbers the rule of D-09 compares, over every pooled call: the
// counts are of the calls asked, so a call without an answer is a miss, and the times
// are in milliseconds, since the rule compares them by a few percent.
func writePooled(b *strings.Builder, all []*stats) {
	b.WriteString("## Pooled comparison (D-09)\n\nCounts are of every call asked; a call that got no answer is a miss and has no time. The times are the nearest-rank percentiles of all the calls together, not an average of the runs.\n\n")
	b.WriteString("| Config | Calls | No answer | First valid | Exact final rule, no false block | Dropped criteria | False blocks | Changed numbers | One SMS with the name | Clean email | Stage p50 ms | Stage p95 ms | Cost per call |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range all {
		exact, dropped, blocks, changed, oneSMS, clean := "-", "-", "-", "-", "-", "-"
		if s.cfg.Stage == llm.StageAudience {
			exact, dropped, blocks = fmt.Sprint(s.finalRight), fmt.Sprint(s.dropped), fmt.Sprint(s.falseBlocks)
		} else {
			changed, oneSMS, clean = fmt.Sprint(s.factsChanged), fmt.Sprint(s.oneWithName), fmt.Sprint(s.cleanEmail)
		}
		_, _ = fmt.Fprintf(b, "| %s | %d | %d | %d | %s | %s | %s | %s | %s | %s | %d | %d | $%.5f |\n", s.cfg, s.asked(), s.errs, s.firstValid,
			exact, dropped, blocks, changed, oneSMS, clean, percentile(s.stageMS, 50), percentile(s.stageMS, 95), s.cost/float64(max(s.calls, 1)))
	}
	b.WriteString("\n")
}
