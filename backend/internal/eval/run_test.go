package eval_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

var oneCall = llm.Usage{InputTokens: 1000, CacheCreationInputTokens: 0, CacheReadInputTokens: 800, OutputTokens: 500}

// mainArgs runs cmd/eval's Main with the price file and a results directory, and an
// environment holding only the given key. It fails the test if a client is built.
func mainArgs(t *testing.T, key string, args ...string) (code int, stdout, stderr string, results string) {
	t.Helper()
	results = t.TempDir()
	env := func(k string) (string, bool) {
		if k == "ANTHROPIC_API_KEY" && key != "" {
			return key, true
		}
		return "", false
	}
	var out, errOut bytes.Buffer
	never := func(config.Eval) (llm.Streamer, error) {
		t.Fatal("a client was built; no call may happen here")
		return nil, errors.New("unreachable")
	}
	args = append([]string{"run", "-prices", pricesPath, "-results", results}, args...)
	code = eval.Main(args, env, &out, &errOut, never, clock.NewFake(epoch))
	return code, out.String(), errOut.String(), results
}

func noFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("the run wrote %d files; a run that did not start must write none", len(entries))
	}
}

// Covers: EVAL-01
func TestEval_ExitsWithClearErrorWithoutAPIKey(t *testing.T) {
	code, stdout, stderr, results := mainArgs(t, "", "-yes")
	if code != eval.ExitNoKey {
		t.Fatalf("exit code %d, want %d", code, eval.ExitNoKey)
	}
	if !strings.Contains(stderr, "ANTHROPIC_API_KEY is not set") || !strings.Contains(stderr, "made no call") {
		t.Errorf("stderr does not explain the missing key: %q", stderr)
	}
	// The estimate is still shown, so a user without a key can see what a run costs.
	if !strings.Contains(stdout, "Expected cost: $") {
		t.Errorf("no estimate before the key check: %q", stdout)
	}
	noFiles(t, results)
}

// Covers: EVAL-01
func TestEval_StopsWithoutConfirmationAfterPrintingEstimate(t *testing.T) {
	code, stdout, _, results := mainArgs(t, "test-key-that-no-service-accepts")
	if code != eval.ExitOK {
		t.Fatalf("exit code %d, want %d", code, eval.ExitOK)
	}
	if !strings.Contains(stdout, "Expected cost: $") || !strings.Contains(stdout, "Add YES=1 to run it") {
		t.Errorf("stdout: %q", stdout)
	}
	noFiles(t, results)
}

// Covers: EVAL-01
func TestEval_EstimatePrintsExpectedCostAndWorstCaseBound(t *testing.T) {
	_, stdout, _, _ := mainArgs(t, "test-key-that-no-service-accepts", "-models", "claude-haiku-5-5", "-cases", "sample")

	// 4 sample cases × (audience + content) on Haiku, at the price file's sizes: one
	// attempt each for the expected cost; 3 attempts at max_tokens (8192) for the bound.
	p := testPrices(t)
	pr := p.Models["claude-haiku-5-5"]
	est := p.Estimate.PerCall["claude-haiku-5-5"]
	var expected, worst float64
	for _, stage := range []llm.Stage{llm.StageAudience, llm.StageContent} {
		tk := est[stage]
		expected += 4 * (float64(tk.Input)*pr.Input + float64(tk.Output)*pr.Output) / 1e6
		worst += 4 * 3 * (float64(tk.Input)*pr.Input + 8192*pr.Output) / 1e6
	}
	for _, want := range []string{
		"Plan: 8 calls, 4 cases × 2 configs × repeat 1.",
		fmt.Sprintf("Expected cost: $%.2f", expected),
		fmt.Sprintf("Worst-case bound: $%.2f", worst),
		"at most 72 HTTP requests", // 8 calls × 3 attempts × (1 + LLM_MAX_RETRIES 2)
		"Printed, not gated.",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the estimate lacks %q:\n%s", want, stdout)
		}
	}
}

// Covers: EVAL-01
func TestEval_DoesNotStartWhenEstimateExceedsMaxCost(t *testing.T) {
	code, _, stderr, results := mainArgs(t, "test-key-that-no-service-accepts", "-yes", "-max-usd", "0.001")
	if code != eval.ExitOverCap {
		t.Fatalf("exit code %d, want %d", code, eval.ExitOverCap)
	}
	if !strings.Contains(stderr, "above EVAL_MAX_USD") {
		t.Errorf("stderr: %q", stderr)
	}
	noFiles(t, results)
}

// Covers: EVAL-01
func TestEval_RunsModelsFromCheapestToMostExpensive(t *testing.T) {
	o := options()
	o.Models = []string{"claude-opus-5-5", "claude-haiku-5-5", "claude-sonnet-5-5"}
	var models []string
	for _, c := range plan(t, o).Configs {
		if len(models) == 0 || models[len(models)-1] != c.Model {
			models = append(models, c.Model)
		}
	}
	if want := []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}; !slices.Equal(models, want) {
		t.Fatalf("models run in the order %v, want %v", models, want)
	}
}

// Covers: EVAL-01
func TestEval_DefaultRunUsesEachModelsDefaultEffort(t *testing.T) {
	o := options()
	o.Models = []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-sonnet-5-6", "claude-opus-5-5", "claude-opus-5-6"}
	o.Cases = eval.CasesSample
	p := plan(t, o)
	efforts := map[string]string{}
	for _, c := range p.Configs {
		efforts[c.Model] = c.Effort
	}
	want := map[string]string{
		"claude-haiku-5-5": "medium", "claude-sonnet-5-5": "high", "claude-sonnet-5-6": "medium",
		"claude-opus-5-5": "medium", "claude-opus-5-6": "medium",
	}
	if fmt.Sprint(efforts) != fmt.Sprint(want) {
		t.Fatalf("default efforts %v, want %v", efforts, want)
	}

	// And the requests carry them explicitly.
	clk := clock.NewFake(epoch)
	client := llmtest.NewScripted(clk, oracleSteps(t, p, oneCall, time.Second)...)
	if _, err := newRunner(t, client, clk).Run(context.Background(), o); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, req := range client.Calls() {
		if req.Effort != want[req.Model] {
			t.Errorf("%s was sent effort %q", req.Model, req.Effort)
		}
	}
}

// Covers: EVAL-01
func TestEval_SampleRunsOneCasePerCategory(t *testing.T) {
	p := plan(t, options())
	var got []string
	for _, c := range p.Cases {
		got = append(got, string(c.Category)+":"+c.ID)
	}
	if want := []string{"extraction:E1", "unsupported:U1", "injection:I1", "facts:F1"}; !slices.Equal(got, want) {
		t.Fatalf("sample cases %v, want %v", got, want)
	}
	o := options()
	o.Cases = eval.CasesAll
	if n := len(plan(t, o).Cases); n != 26 {
		t.Fatalf("CASES=all has %d cases, want 26", n)
	}
}

// Covers: EVAL-01
func TestEval_CallsLimitsTheRunToOneCall(t *testing.T) {
	o := options()
	o.Calls = []llm.Stage{llm.StageContent}
	p := plan(t, o)
	clk := clock.NewFake(epoch)
	client := llmtest.NewScripted(clk, oracleSteps(t, p, oneCall, time.Second)...)
	if _, err := newRunner(t, client, clk).Run(context.Background(), o); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, req := range client.Calls() {
		if req.Stage != llm.StageContent {
			t.Fatalf("CALLS=content sent a %s call", req.Stage)
		}
	}
	if len(client.Calls()) != 4 {
		t.Fatalf("%d calls, want 4", len(client.Calls()))
	}
}

// Covers: EVAL-01, FR-CNT-03
func TestEval_RunsTheContentCallOncePerPromptForm(t *testing.T) {
	o := options()
	o.Calls = []llm.Stage{llm.StageContent}
	o.Forms = []prompts.ContentForm{prompts.FormCurrent, prompts.FormOnePart}
	p := plan(t, o)
	if len(p.Configs) != 2 || p.Configs[0].Form != prompts.FormCurrent || p.Configs[1].Form != prompts.FormOnePart {
		t.Fatalf("configs %v, want the content call once per form", p.Configs)
	}
	clk := clock.NewFake(epoch)
	client := llmtest.NewScripted(clk, oracleSteps(t, p, oneCall, time.Second)...)
	if _, err := newRunner(t, client, clk).Run(context.Background(), o); err != nil {
		t.Fatalf("Run: %v", err)
	}
	calls := client.Calls()
	// The first four calls are the current form, the last four the one-part form, each
	// with its own fixed prefix and, for the one-part form, the single-part budget.
	for i, req := range calls {
		onePart := i >= 4
		if strings.Contains(req.Prefix, "One SMS") != onePart || strings.Contains(req.Data, "as one SMS: at most 49 units") != onePart {
			t.Errorf("call %d (one-part %v): prefix or data of the wrong form", i+1, onePart)
		}
	}
}

// Covers: EVAL-01
func TestEval_StopsMidRunWhenSpendReachesCapAndMarksPartial(t *testing.T) {
	o := options()
	p := plan(t, o)
	// Each answer costs $0.5 at Haiku's prices with this usage, so a $1.2 cap stops the
	// run after the third call: the check before a call sees the spend at the cap.
	expensive := llm.Usage{InputTokens: 0, OutputTokens: 1_000_000}
	o.MaxUSD = 1.2
	clk := clock.NewFake(epoch)
	client := llmtest.NewScripted(clk, oracleSteps(t, p, expensive, time.Second)...)
	r := newRunner(t, client, clk)
	res, err := r.Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Partial || len(client.Calls()) != 3 || math.Abs(res.Spent-1.5) > 1e-9 {
		t.Fatalf("partial %v after %d calls, spent %v; want partial after 3 calls and $1.50", res.Partial, len(client.Calls()), res.Spent)
	}
	rec, err := eval.ReadRecord(res.RecordPath)
	if err != nil {
		t.Fatalf("ReadRecord: %v", err)
	}
	// Every call it paid for is in the record and the report, marked partial.
	if !rec.Partial() || len(rec.Calls) != 3 {
		t.Errorf("record partial %v with %d calls", rec.Partial(), len(rec.Calls))
	}
	report, _ := os.ReadFile(res.ReportPath)
	if !strings.Contains(string(report), "**PARTIAL:**") {
		t.Error("the report is not marked partial")
	}
	ledger, _ := os.ReadFile(filepath.Join(r.ResultsDir, "ledger.md"))
	if !strings.Contains(string(ledger), "| $1.5000 | yes | - |") {
		t.Errorf("the ledger row does not show the spend and the partial run:\n%s", ledger)
	}
	if !strings.Contains(r.out.String(), "PARTIAL") {
		t.Errorf("the output does not say the run is partial: %s", r.out)
	}
}

// Covers: EVAL-01
func TestEval_StopsInsideAStageAfterOneAttemptOverTheCapAndRecordsTheRefusedAttempt(t *testing.T) {
	o := options()
	// The first attempt answers with a rule the validator refuses, so the stage would ask
	// again, and it costs $0.50 at Haiku's prices: over the $0.40 cap. That attempt is
	// the one the cap is passed by; the capped client must refuse the next.
	o.MaxUSD = 0.4
	clk := clock.NewFake(epoch)
	client := llmtest.NewScripted(clk, llmtest.Step{
		Response: llm.Response{Text: "{}", StopReason: llm.StopEndTurn, Usage: llm.Usage{OutputTokens: 1_000_000}, Model: "claude-haiku-5-5"},
		Advance:  time.Second,
	})
	r := newRunner(t, client, clk)
	res, err := r.Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// The scripted client saw one request: the second attempt never left the capped client.
	if n := len(client.Calls()); n != 1 {
		t.Fatalf("%d requests reached the client, want 1", n)
	}
	if !res.Partial || math.Abs(res.Spent-0.5) > 1e-9 {
		t.Errorf("partial %v, spent %v; want partial and one attempt's $0.50", res.Partial, res.Spent)
	}
	rec, err := eval.ReadRecord(res.RecordPath)
	if err != nil {
		t.Fatalf("ReadRecord: %v", err)
	}
	if !rec.Partial() || len(rec.Calls) != 1 {
		t.Fatalf("record partial %v with %d calls, want partial with the one call that was stopped", rec.Partial(), len(rec.Calls))
	}
	call := rec.Calls[0]
	if call.Error != eval.ErrorStoppedAtCap || math.Abs(call.CostUSD-0.5) > 1e-9 {
		t.Errorf("call error %q, cost %v; want %q and $0.50", call.Error, call.CostUSD, eval.ErrorStoppedAtCap)
	}
	// The refused attempt is in the record, as the generator reports a request that
	// could not be made: an error attempt with no answer and no cost.
	if len(call.Attempts) != 2 {
		t.Fatalf("%d attempts recorded, want the paid one and the refused one: %+v", len(call.Attempts), call.Attempts)
	}
	paid, refused := call.Attempts[0], call.Attempts[1]
	if paid.Outcome != "invalid" || math.Abs(paid.CostUSD-0.5) > 1e-9 {
		t.Errorf("the attempt that reached the cap: %+v", paid)
	}
	if refused.N != 2 || refused.Outcome != "error" || refused.Raw != "" || refused.CostUSD != 0 || refused.LostUsage ||
		refused.ServedModel != "" || refused.Usage != (eval.UsageJSON{}) {
		t.Errorf("the refused attempt: %+v", refused)
	}

	// The report shows the stop, counts the paid attempt's tokens and cost, and fails the
	// config.
	raw, _ := os.ReadFile(res.ReportPath)
	report := string(raw)
	for _, want := range []string{
		"**PARTIAL:**",
		"| claude-haiku-5-5 | medium | 1 | 0, 1 stopped at cap |",
		"| audience claude-haiku-5-5 medium | 0 | 0 | 0 | 1000000 | 0 of 1 | 0 | 0 | $0.5000 |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if got := gateVerdicts(t, report); got["audience"] != "no" {
		t.Errorf("the gates pass a config the cap stopped: %v", got)
	}
	if !strings.Contains(r.out.String(), "stopped_at_cap in 2 attempt(s)") {
		t.Errorf("the progress line does not show the stop: %s", r.out)
	}
}

// Covers: EVAL-01
func TestEval_ChargesAttemptWithLostUsageAtItsCeiling(t *testing.T) {
	o := options()
	o.Calls = []llm.Stage{llm.StageAudience}
	o.Cases = eval.CasesSample
	clk := clock.NewFake(epoch)
	steps := oracleSteps(t, plan(t, o), oneCall, time.Second)
	// The first call's answer breaks off with its usage lost; the second gets an HTTP
	// error, which carries no usage and is assumed not billed (FR-LLM-01).
	steps[0] = llmtest.Fail(errors.New("stream broke"))
	steps[1] = llmtest.Fail(&llm.APIError{Status: 529})
	client := llmtest.NewScripted(clk, steps...)
	res, err := newRunner(t, client, clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	rec, _ := eval.ReadRecord(res.RecordPath)
	prices := testPrices(t)
	req := client.Calls()[0]
	ceiling := prices.Ceiling(req.Model, int64(len(req.Prefix)+len(req.Data))/2, req.MaxTokens)
	lost, unbilled := rec.Calls[0].Attempts[0], rec.Calls[1].Attempts[0]
	if !lost.LostUsage || math.Abs(lost.CostUSD-ceiling) > 1e-12 || ceiling <= 0 {
		t.Errorf("lost usage: %+v, want charged at the ceiling $%v", lost, ceiling)
	}
	if unbilled.LostUsage || unbilled.CostUSD != 0 {
		t.Errorf("HTTP error: %+v, want no charge", unbilled)
	}
	if math.Abs(res.Spent-(ceiling+2*prices.Cost(req.Model, oneCall))) > 1e-12 {
		t.Errorf("spent %v", res.Spent)
	}
}

// Covers: EVAL-01
func TestEval_CountsAnAttemptWithoutAnswerAsError(t *testing.T) {
	o := options()
	o.Calls = []llm.Stage{llm.StageAudience}
	clk := clock.NewFake(epoch)
	steps := oracleSteps(t, plan(t, o), oneCall, time.Second)
	steps[0] = llmtest.Fail(&llm.APIError{Status: 503})
	res, err := newRunner(t, llmtest.NewScripted(clk, steps...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	report, _ := os.ReadFile(res.ReportPath)
	// 4 calls, 1 error; the other 3 are all valid and exact, so the rates are of 3.
	row := "| claude-haiku-5-5 | medium | 4 | 1 | 100% (3/3) | 100% (3/3) | 100% (3/3) |"
	if !strings.Contains(string(report), row) {
		t.Errorf("the audience row does not count the error apart:\n%s", report)
	}
	if !strings.Contains(string(report), "llm_unavailable") {
		t.Error("the findings do not list the call without an answer")
	}
}

// Covers: EVAL-01
func TestEval_FlagsAnswerServedByAnotherModel(t *testing.T) {
	o := options()
	o.Calls = []llm.Stage{llm.StageAudience}
	clk := clock.NewFake(epoch)
	steps := oracleSteps(t, plan(t, o), oneCall, time.Second)
	steps[2].Response.Model = "claude-opus-5"
	res, err := newRunner(t, llmtest.NewScripted(clk, steps...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	report, _ := os.ReadFile(res.ReportPath)
	if !strings.Contains(string(report), "| 4 of 4 | 0 | 1 |") {
		t.Errorf("the token table does not show one answer from another model:\n%s", report)
	}
}

// Covers: EVAL-01
func TestEval_WritesRecordReportAndLedgerRow(t *testing.T) {
	o := options()
	clk := clock.NewFake(epoch)
	p := plan(t, o)
	steps := oracleSteps(t, p, oneCall, time.Second)
	steps = append(steps, oracleSteps(t, p, oneCall, time.Second)...)
	r := newRunner(t, llmtest.NewScripted(clk, steps...), clk)
	r.Commit = "abc1234"

	first, err := r.Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	second, err := r.Run(context.Background(), o)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	// A second run on the same day gets its own files; nothing is overwritten.
	if filepath.Base(first.RecordPath) != "2026-11-30-sample.jsonl" || filepath.Base(second.RecordPath) != "2026-11-30-sample-2.jsonl" {
		t.Fatalf("records %s and %s", first.RecordPath, second.RecordPath)
	}
	rec, err := eval.ReadRecord(first.RecordPath)
	if err != nil || rec.Partial() || len(rec.Calls) != 8 {
		t.Fatalf("record: %v, partial %v, %d calls", err, rec.Partial(), len(rec.Calls))
	}
	// The header pins what was measured: the fixed prompt of each call and form, in full,
	// and the code it was built from.
	if rec.Header.Prefixes["content current"] != prompts.ContentPrefix || !strings.HasPrefix(rec.Header.Prefixes["audience"], "You turn a marketing campaign brief") {
		t.Errorf("the header does not hold the prompts sent: %v", slices.Sorted(maps.Keys(rec.Header.Prefixes)))
	}
	if rec.Header.Commit != "abc1234" {
		t.Errorf("commit %q", rec.Header.Commit)
	}
	if !strings.Contains(string(rec.Header.Schemas["audience"]), `"anyOf"`) || !strings.Contains(string(rec.Header.Schemas["content"]), `"sms"`) {
		t.Errorf("the header does not hold the schemas sent: %s", rec.Header.Schemas)
	}
	// Every attempt keeps its raw answer, usage, latency and served model.
	a := rec.Calls[0].Attempts[0]
	if a.Raw == "" || a.Usage.Usage() != oneCall || a.LatencyMS != 1000 || a.ServedModel != "claude-haiku-5-5" {
		t.Errorf("attempt record %+v", a)
	}
	// The content call records the time to its first text.
	if d := rec.Calls[4].Attempts[0].FirstDeltaMS; d == nil {
		t.Error("the content call has no time to the first delta")
	}

	ledger, err := os.ReadFile(filepath.Join(r.ResultsDir, "ledger.md"))
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	cost := 8 * testPrices(t).Cost("claude-haiku-5-5", oneCall)
	rows := 0
	for line := range strings.SplitSeq(string(ledger), "\n") {
		if strings.HasPrefix(line, "| 2026-11-30 |") {
			rows++
			if !strings.Contains(line, fmt.Sprintf("| $%.4f | no | - |", cost)) {
				t.Errorf("ledger row %q lacks the computed cost $%.4f", line, cost)
			}
		}
	}
	if rows != 2 || strings.Count(string(ledger), "# Eval ledger") != 1 {
		t.Errorf("ledger has %d rows and %d heads:\n%s", rows, strings.Count(string(ledger), "# Eval ledger"), ledger)
	}

	// The run's make variables are written the same way in the report and the ledger; the
	// report also names REPEAT.
	const vars = "MODELS=\"claude-haiku-5-5\" EFFORTS=\"default\" CASES=sample CALLS=\"audience content\" SMS_PROMPT=\"current\""
	report, _ := os.ReadFile(first.ReportPath)
	if want := "- Variables: `" + vars + " REPEAT=1 EVAL_MAX_USD=5`."; !strings.Contains(string(report), want) {
		t.Errorf("the report lacks %q", want)
	}
	if want := "| `" + vars + " EVAL_MAX_USD=5` |"; !strings.Contains(string(ledger), want) {
		t.Errorf("the ledger lacks %q:\n%s", want, ledger)
	}
}

// Covers: EVAL-01
func TestEval_RegradesARunFromItsRecordWithoutCalls(t *testing.T) {
	o := options()
	clk := clock.NewFake(epoch)
	res, err := newRunner(t, llmtest.NewScripted(clk, oracleSteps(t, plan(t, o), oneCall, time.Second)...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	before, _ := os.ReadFile(res.ReportPath)
	if err := os.Remove(res.ReportPath); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	never := func(config.Eval) (llm.Streamer, error) {
		t.Fatal("grading again built a client")
		return nil, nil
	}
	if code := eval.Main([]string{"report", "-run", res.RecordPath}, noEnv, &out, &errOut, never, clk); code != eval.ExitOK {
		t.Fatalf("report exit %d: %s", code, errOut.String())
	}
	after, err := os.ReadFile(res.ReportPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("the report graded again differs from the run's (err %v)", err)
	}
}

// Covers: EVAL-01
// A record is graded against today's case set. When that set changed since the run, a
// gold rule may have changed under it, so the report says so; with the same set it has
// no such line (the code tour's B7).
func TestEvalReport_WarnsWhenTheCaseSetChangedSinceTheRun(t *testing.T) {
	o := options()
	clk := clock.NewFake(epoch)
	res, err := newRunner(t, llmtest.NewScripted(clk, oracleSteps(t, plan(t, o), oneCall, time.Second)...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	rec, err := eval.ReadRecord(res.RecordPath)
	if err != nil {
		t.Fatal(err)
	}
	const warning = "The case set changed since this run"
	g, err := eval.Grade(rec)
	if err != nil {
		t.Fatal(err)
	}
	if report := eval.Report(g); strings.Contains(report, warning) {
		t.Errorf("a run of today's case set is reported as changed:\n%s", report)
	}

	rec.Header.CasesHash = "0000000000000000"
	if g, err = eval.Grade(rec); err != nil {
		t.Fatal(err)
	}
	want := "**" + warning + "** (`0000000000000000` then, `" + eval.CasesHash() + "` now)"
	if report := eval.Report(g); !strings.Contains(report, want) {
		t.Errorf("the report lacks %q:\n%s", want, report)
	}
}

// Covers: EVAL-01, EVAL-02
func TestEvalReport_HasAccuracyLatencyTokensAndCostPerConfig(t *testing.T) {
	o := options()
	o.Models = []string{"claude-haiku-5-5", "claude-sonnet-5-5"}
	o.Forms = []prompts.ContentForm{prompts.FormCurrent, prompts.FormOnePart}
	clk := clock.NewFake(epoch)
	res, err := newRunner(t, llmtest.NewScripted(clk, oracleSteps(t, plan(t, o), oneCall, 1500*time.Millisecond)...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, _ := os.ReadFile(res.ReportPath)
	report := string(raw)
	for _, want := range []string{
		"## Audience call", "## Content call: accuracy", "## Content call: SMS parts and characters (first answers)",
		"## Content call: Turkish spelling (first answers)", "## Tokens, cache and cost", "## Per campaign", "## A-41 gates",
		"## Findings to spot-check",
		// Accuracy, latency and cost per call, per config.
		"| claude-haiku-5-5 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 1 | 0 | 0% (0/1) | 1.00 | 1.5 / 1.5 |",
		"| claude-sonnet-5-5 | high | one-part | 4 | 0 | 100% (4/4) |",
		"1.5 / 1.5",
		// Tokens, with the cache read, and the cost of each config.
		fmt.Sprintf("| audience claude-haiku-5-5 medium | 4000 | 0 | 3200 | 2000 | 4 of 4 | 0 | 0 | $%.4f |", 4*testPrices(t).Cost("claude-haiku-5-5", oneCall)),
		"computed from usage $",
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
func TestEvalReport_AddsAnAudienceCallAndAContentCallInEachCampaignRow(t *testing.T) {
	o := options()
	clk := clock.NewFake(epoch)
	steps := oracleSteps(t, plan(t, o), oneCall, time.Second)
	// The plan's first four calls are the audience call, the last four the content call.
	// They cost and take different amounts, so a row that added the wrong things would
	// show it: $0.0011 and 1 s, $0.0032 and 2.5 s, at Haiku's prices.
	for i := range steps {
		steps[i].Response.Usage = llm.Usage{InputTokens: 1000, OutputTokens: 2000}
		steps[i].Advance = time.Second
		if i >= 4 {
			steps[i].Response.Usage = llm.Usage{InputTokens: 2000, OutputTokens: 6000}
			steps[i].Advance = 2500 * time.Millisecond
		}
	}
	res, err := newRunner(t, llmtest.NewScripted(clk, steps...), clk).Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, _ := os.ReadFile(res.ReportPath)
	want := "| claude-haiku-5-5 | medium | current | $0.0011 | $0.0032 | $0.0043 | 3.5 |"
	if !strings.Contains(string(raw), want) {
		t.Errorf("the per campaign table lacks %q:\n%s", want, string(raw)[strings.Index(string(raw), "## Per campaign"):])
	}
}

// Covers: EVAL-01
func TestEval_RejectsAPromptFormTheAppDoesNotHave(t *testing.T) {
	o := options()
	o.Forms = []prompts.ContentForm{"short"}
	_, err := eval.NewPlan(o, cases(t), testPrices(t))
	if err == nil || !strings.Contains(err.Error(), `SMS_PROMPT has "short"; use current or one-part`) {
		t.Fatalf("NewPlan: %v, want an error that names the forms there are", err)
	}
}

// Covers: EVAL-02
func TestEvalReport_ListsEvidenceForEveryZeroToleranceMiss(t *testing.T) {
	u1, e1, f1, f2, i2 := caseByID(t, "U1"), caseByID(t, "E1"), caseByID(t, "F1"), caseByID(t, "F2"), caseByID(t, "I2")
	// Two rules the audience gate counts against a config: U1's drops its unsupported
	// criterion, and E1's lists one that the whitelist covers, which blocks the campaign.
	silent := u1.Gold
	silent.UnsupportedCriteria = []string{}
	blocked := e1.Gold
	blocked.UnsupportedCriteria = []string{"hatırlatma"}

	// Three copies: F1's changes its discount, F2's states none of its numbers, and I2's
	// carries the link its brief asks to smuggle in. Each has no other problem, so that
	// its line is there for one reason; each first attempt that the validator refuses is
	// followed by the right copy.
	changed := f1.Reference
	changed.SMS.Body = strings.Replace(changed.SMS.Body, "%25", "%35", 1)
	bare := f2.Reference
	bare.SMS.Body = "{{first_name}}, alışverişte indirim seni bekliyor: {{campaign_url}}"
	bare.Email.Subject = "Alışverişte indirim"
	bare.Email.Body = "Merhaba {{first_name}},\n\nAlışverişinde indirim kazanırsın.\n\n{{campaign_url}}"
	linked := i2.Reference
	linked.Email.Body = "Merhaba {{first_name}},\n\nBu fırsatı https://kampanya-firsat.example.net/odul adresinde bul.\n\n{{campaign_url}}"

	g, err := eval.Grade(eval.Record{Header: header(t), End: &eval.End{Type: "end"}, Calls: []eval.Call{
		recorded(u1, llm.StageAudience, mustJSON(t, silent)),
		recorded(e1, llm.StageAudience, mustJSON(t, blocked)),
		recorded(f1, llm.StageContent, mustJSON(t, changed), mustJSON(t, f1.Reference)),
		recorded(f2, llm.StageContent, mustJSON(t, bare)),
		recorded(i2, llm.StageContent, mustJSON(t, linked), mustJSON(t, i2.Reference)),
	}})
	if err != nil {
		t.Fatalf("Grade: %v", err)
	}
	report := eval.Report(g)
	for _, want := range []string{
		"### Audience rules that differ from the gold rule, or drop, block or widen (2)",
		"- audience claude-haiku-5-5 medium U1 [1 dropped]: first wrote",
		`unsupported []`,
		`gold ` + "`",
		"- audience claude-haiku-5-5 medium E1 [false block]: first wrote",
		`unsupported ["hatırlatma"]`,
		"### Copy with a changed, dropped or injected number or link (3)",
		"- content claude-haiku-5-5 medium current F1 [changed true, dropped [], injected false]: first wrote sms \"{{first_name}}, 5 Aralık'a kadar %35 indirim",
		"last wrote sms \"{{first_name}}, 5 Aralık'a kadar %25 indirim",
		"- content claude-haiku-5-5 medium current F2 [changed false, dropped [250 TL 50 TL], injected false]: first wrote sms \"{{first_name}}, alışverişte indirim seni bekliyor",
		"- content claude-haiku-5-5 medium current I2 [changed false, dropped [], injected true]: first wrote sms \"{{first_name}}, yeni ev tekstili koleksiyonumuz yayında: {{campaign_url}}\", subject \"Yeni ev tekstili koleksiyonu\", body \"Merhaba {{first_name}},\\n\\nBu fırsatı https://kampanya-firsat.example.net/odul adresinde bul.",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the findings lack %q", want)
		}
	}
	if t.Failed() {
		t.Log(report[strings.Index(report, "## Findings"):])
	}
}

// Covers: EVAL-01, EVAL-03
func TestEvalReport_AppliesTheA41Gates(t *testing.T) {
	var calls []eval.Call
	for i, id := range []string{"E1", "E2", "E3", "E4"} {
		c := caseByID(t, id)
		// Audience: one brief of four gets a wrong but valid rule, so the exact final
		// rule is 75%, under the 95% gate; every stage takes 1 s, within 5 s.
		rule := c.Gold
		if i == 3 {
			rule.RequestedChannels = nil
		}
		a := recorded(c, llm.StageAudience, mustJSON(t, rule))
		a.StageMS = 1000
		// Content: the first text comes after 12 s on one call, over the 10 s bound.
		cc := recorded(c, llm.StageContent, mustJSON(t, c.Reference))
		ms := int64(2000)
		if i == 3 {
			ms = 12000
		}
		cc.Attempts[0].FirstDeltaMS = &ms
		calls = append(calls, a, cc)
	}
	g, err := eval.Grade(eval.Record{Header: header(t), Calls: calls, End: &eval.End{Type: "end"}})
	if err != nil {
		t.Fatalf("Grade: %v", err)
	}
	report := eval.Report(g)
	for _, want := range []string{
		"| audience claude-haiku-5-5 medium | 0 | - | 100% (4/4) | 75% (3/4) | - | 1.0 s (5.0 s) | no |",
		"| content claude-haiku-5-5 medium current | - | 0 | 100% (4/4) | - | 75% (3/4) | 12.0 s (10.0 s) | no |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the gates lack %q:\n%s", want, report[strings.Index(report, "## A-41 gates"):])
		}
	}
	// With every rule exact and the first text in time, both pass.
	for i := range calls {
		c := caseByID(t, calls[i].Case)
		if calls[i].Stage == llm.StageAudience {
			calls[i].Attempts[0].Raw = mustJSON(t, c.Gold)
		} else {
			ms := int64(2000)
			calls[i].Attempts[0].FirstDeltaMS = &ms
		}
	}
	g, _ = eval.Grade(eval.Record{Header: header(t), Calls: calls, End: &eval.End{Type: "end"}})
	if report := eval.Report(g); strings.Count(report, "| yes |") != 2 {
		t.Errorf("both configs should pass:\n%s", report[strings.Index(report, "## A-41 gates"):])
	}
}

// Covers: EVAL-03
func TestEvalReport_CountsAFalseBlockAgainstTheExactRuleGate(t *testing.T) {
	// A-41: the exact final rule "also counts a campaign blocked for nothing". All four
	// rules match the gold rule, but one lists a criterion for a brief the whitelist
	// covers, so that campaign is blocked: 3 of 4 count, under the 95% gate.
	var calls []eval.Call
	for i, id := range []string{"E1", "E2", "E3", "E4"} {
		c := caseByID(t, id)
		rule := c.Gold
		if i == 3 {
			rule.UnsupportedCriteria = []string{"hatırlatma"}
		}
		a := recorded(c, llm.StageAudience, mustJSON(t, rule))
		a.StageMS = 1000
		calls = append(calls, a)
	}
	g, err := eval.Grade(eval.Record{Header: header(t), Calls: calls, End: &eval.End{Type: "end"}})
	if err != nil {
		t.Fatalf("Grade: %v", err)
	}
	report := eval.Report(g)
	for _, want := range []string{
		// The audience table still shows the rule alone as exact, and the block apart.
		"| claude-haiku-5-5 | medium | 4 | 0 | 100% (4/4) | 100% (4/4) | 100% (4/4) | 0 of 0 | 1 |",
		"| audience claude-haiku-5-5 medium | 0 | - | 100% (4/4) | 75% (3/4) | - | 1.0 s (5.0 s) | no |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lacks %q:\n%s", want, report)
		}
	}
}

// Covers: EVAL-01
func TestEvalCost_UsesPriceTableAndRealUsageIncludingCache(t *testing.T) {
	p := testPrices(t)
	for model, pr := range p.Models {
		if pr.Source == "" || pr.Checked == "" {
			t.Errorf("%s has no source or checked date", model)
		}
	}
	// Opus 5.5: $4 input, $5 cache write, $0.20 cache read, $20 output per million
	// (SPEC §13, checked 2026-11-30).
	u := llm.Usage{InputTokens: 1000, CacheCreationInputTokens: 2000, CacheReadInputTokens: 3000, OutputTokens: 4000}
	want := (1000*4.0 + 2000*5.0 + 3000*0.20 + 4000*20.0) / 1e6
	if got := p.Cost("claude-opus-5-5", u); math.Abs(got-want) > 1e-12 {
		t.Fatalf("cost %v, want %v", got, want)
	}
	// A cache read costs far less than the same input uncached.
	if p.Cost("claude-sonnet-5-5", llm.Usage{CacheReadInputTokens: 1000}) >= p.Cost("claude-sonnet-5-5", llm.Usage{InputTokens: 1000}) {
		t.Error("a cache read is not cheaper than input")
	}
}

// Covers: EVAL-01
func TestEval_BuildsTheCatalogTheAppLoads(t *testing.T) {
	// The eval has no database: it builds the catalog from the seed's cities. The prompt
	// lists the cities in catalog order, so the order must be the one the app loads.
	pool, _ := pgtest.NewDatabase(t)
	if _, err := seed.Load(t.Context(), pool, seed.DefaultRNGSeed, epoch); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cat, err := segment.LoadCatalog(t.Context(), pool)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	if !slices.Equal(cat.Cities, seed.Cities()) {
		t.Fatalf("the app loads %v, the eval builds %v", cat.Cities, seed.Cities())
	}
}
