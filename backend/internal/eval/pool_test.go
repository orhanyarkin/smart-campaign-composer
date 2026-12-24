package eval_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
)

// poolRun is the record of one run of the content call, 10 calls that took the given
// milliseconds. The first invalid ones have a first answer that is not copy.
func poolRun(t *testing.T, label string, ms []int64, invalid int) eval.Record {
	t.Helper()
	c := caseByID(t, "E1")
	h := header(t)
	h.Label = label
	h.Prefixes = map[string]string{"content current": "the prompt"}
	h.Schemas = map[string]json.RawMessage{"content": json.RawMessage(`{"type":"object"}`)}
	h.Estimate.Calls = len(ms)
	rec := eval.Record{Header: h, End: &eval.End{Type: "end", SpentUSD: 0.01 * float64(len(ms))}}
	for i, took := range ms {
		raws := []string{mustJSON(t, c.Reference)}
		if i < invalid {
			raws = []string{"{}", raws[0]}
		}
		call := recorded(c, llm.StageContent, raws...)
		call.StageMS, call.CostUSD = took, 0.01
		rec.Calls = append(rec.Calls, call)
	}
	return rec
}

// Covers: EVAL-01
func TestEvalReport_PoolsRunsOverEveryCallNotTheirAverages(t *testing.T) {
	// Percentiles by nearest rank: the runs' p50 are 500, 5000 and 100 (average 1867) and
	// their p95 1000, 9000 and 100 (average 3367). Over the 30 calls, rank 15 is 500 and
	// rank 29 is 9000.
	slow := []int64{1000, 2000, 3000, 4000, 5000, 6000, 7000, 8000, 9000, 9000}
	fast := []int64{100, 200, 300, 400, 500, 600, 700, 800, 900, 1000}
	flat := []int64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100}
	recs := []eval.Record{poolRun(t, "a", fast, 1), poolRun(t, "b", slow, 0), poolRun(t, "c", flat, 3)}
	pooled, err := eval.Pool("final", recs)
	if err != nil {
		t.Fatal(err)
	}
	if len(pooled.Calls) != 30 || pooled.Header.Estimate.Calls != 30 || pooled.Partial() || fmt.Sprintf("%.2f", pooled.Spent()) != "0.30" {
		t.Fatalf("pooled %d of %d calls, partial %v, spent %v", len(pooled.Calls), pooled.Header.Estimate.Calls, pooled.Partial(), pooled.Spent())
	}
	g, err := eval.Grade(pooled)
	if err != nil {
		t.Fatal(err)
	}
	report := eval.Report(g)
	// 26 first answers of 30 are valid and have a clean email; E1's reference SMS has no
	// name, so none counts as one SMS with the name.
	for _, want := range []string{
		"- Pooled from 3 runs", "  - `a`, ", "  - `c`, ",
		"| content claude-haiku-5-5 medium current | 30 | 0 | 26 | - | - | - | 0 | 0 | 26 | 500 | 9000 | $0.01000 |",
		"| claude-haiku-5-5 | medium | current | 30 | 0 | 87% (26/30) |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if t.Failed() {
		t.Log(report)
	}
}

// Covers: EVAL-01
func TestEvalReport_CountsAPooledCallWithoutAnAnswerAsAMiss(t *testing.T) {
	e := caseByID(t, "E1")
	blocked := e.Gold
	blocked.UnsupportedCriteria = []string{"hatırlatma"}
	right, falseBlock := recorded(e, llm.StageAudience, mustJSON(t, e.Gold)), recorded(e, llm.StageAudience, mustJSON(t, blocked))
	right.StageMS, falseBlock.StageMS = 1000, 3000
	a, b := poolRun(t, "a", nil, 0), poolRun(t, "b", nil, 0)
	a.Calls = []eval.Call{right, falseBlock}
	b.Calls = []eval.Call{right, noAnswer(e, llm.StageAudience)}
	pooled, err := eval.Pool("final", []eval.Record{a, b})
	if err != nil {
		t.Fatal(err)
	}
	g, err := eval.Grade(pooled)
	if err != nil {
		t.Fatal(err)
	}
	// Four calls: two right, one false block, one without an answer, which has no time.
	report := eval.Report(g)
	if want := "| audience claude-haiku-5-5 medium | 4 | 1 | 3 | 2 | 0 | 1 | - | - | - | 1000 | 3000 |"; !strings.Contains(report, want) {
		t.Errorf("the report lacks %q\n%s", want, report)
	}
}

// Covers: EVAL-02
func TestEvalReport_NamesTheSMSThatNeedTwoParts(t *testing.T) {
	// Both SMS have 49 characters of their own; one Turkish letter costs a unit more, so
	// only the second needs two parts with the longest name.
	c := caseByID(t, "E1")
	sms := func(own string) eval.Call {
		copyText := c.Reference
		copyText.SMS.Body = "{{first_name}} " + own + "{{campaign_url}}"
		return recorded(c, llm.StageContent, mustJSON(t, copyText))
	}
	fits, long := sms(strings.Repeat("a", 48)), sms("ş"+strings.Repeat("a", 47))
	g, err := eval.Grade(eval.Record{Header: header(t), Calls: []eval.Call{fits, long}, End: &eval.End{Type: "end"}})
	if err != nil {
		t.Fatal(err)
	}
	report := eval.Report(g)
	_, section, _ := strings.Cut(report, "### SMS that need two parts or more")
	section, _, _ = strings.Cut(section, "\n### ")
	if !strings.Contains(section, "(1)\n") || !strings.Contains(section, " E1: 156 ") || !strings.Contains(section, "2 parts: `{{first_name}} şaaa") {
		t.Errorf("section: %s", section)
	}
}

// Covers: EVAL-01
func TestEvalReport_RefusesToPoolRunsThatMeasuredDifferentThings(t *testing.T) {
	ms := []int64{100}
	for name, change := range map[string]func(*eval.Record){
		"another case set": func(r *eval.Record) { r.Header.CasesHash = "0000000000000000" },
		"only the sample":  func(r *eval.Record) { r.Header.Options.Cases = eval.CasesSample },
		"another prompt":   func(r *eval.Record) { r.Header.Prefixes = map[string]string{"content current": "changed"} },
		"another schema": func(r *eval.Record) {
			r.Header.Schemas = map[string]json.RawMessage{"content": json.RawMessage(`{"type":"array"}`)}
		},
		"other settings":     func(r *eval.Record) { r.Header.Settings.PublicBaseURL = "https://other.example.com" },
		"another name":       func(r *eval.Record) { r.Header.LongestName = "Ali" },
		"other cities":       func(r *eval.Record) { r.Header.Cities = []string{"Ankara"} },
		"other retry counts": func(r *eval.Record) { r.Header.MaxRetries++ },
		"other prices":       func(r *eval.Record) { r.Header.Prices = map[string]eval.Price{"claude-haiku-5-5": {Input: 1}} },
		"the same run":       func(r *eval.Record) { r.Header.Label = "a" },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := poolRun(t, "a", ms, 0), poolRun(t, "b", ms, 0)
			if _, err := eval.Pool("final", []eval.Record{a, b}); err != nil {
				t.Fatalf("two runs of the same thing: %v", err)
			}
			change(&b)
			if _, err := eval.Pool("final", []eval.Record{a, b}); err == nil {
				t.Error("pooled")
			}
		})
	}

	// A run the cap stopped makes the pooled record partial as well.
	a, b := poolRun(t, "a", ms, 0), poolRun(t, "b", ms, 0)
	b.End.Partial = true
	if p, err := eval.Pool("final", []eval.Record{a, b}); err != nil || !p.Partial() {
		t.Errorf("partial %v, err %v; want a partial record", p.Partial(), err)
	}
}

// Covers: EVAL-01
func TestEval_WritesAPooledReportWithoutTouchingTheRunsOwn(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, label := range []string{"r1", "r2"} {
		rec := poolRun(t, label, []int64{100, 200}, 0)
		lines := []string{mustJSON(t, rec.Header)}
		for _, c := range rec.Calls {
			lines = append(lines, mustJSON(t, c))
		}
		path := filepath.Join(dir, "2026-11-30-"+label+".jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(append(lines, mustJSON(t, rec.End)), "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	report := func(label string) (int, string) {
		var out, errOut bytes.Buffer
		never := func(config.Eval) (llm.Streamer, error) {
			t.Fatal("a report built a client")
			return nil, nil
		}
		code := eval.Main([]string{"report", "-run", strings.Join(paths, " "), "-label", label}, noEnv, &out, &errOut, never, clock.NewFake(epoch))
		return code, errOut.String()
	}
	if code, stderr := report("final"); code != eval.ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	raw, err := os.ReadFile(filepath.Join(dir, dateOnly(epoch)+"-final.md")) //nolint:gosec // G304: a report in the test's own directory
	if err != nil || !strings.Contains(string(raw), "- Pooled from 2 runs") {
		t.Fatalf("pooled report: %v\n%s", err, raw)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.md")); len(left) != 1 {
		t.Errorf("reports %v, want only the pooled one", left)
	}
	for _, label := range []string{"", "r1"} { // no label, and the label of a run
		if code, _ := report(label); code != eval.ExitFailed {
			t.Errorf("label %q: exit %d, want %d", label, code, eval.ExitFailed)
		}
	}
}

func dateOnly(at time.Time) string { return at.Format(time.DateOnly) }
