package eval_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

// The tests here grade records built by hand: each call is one recorded stage, so a test
// can break the one thing a gate reads and leave everything else passing.

// gateCase is the i-th of the first four extraction cases, in turn.
func gateCase(t *testing.T, i int) eval.Case {
	t.Helper()
	return caseByID(t, []string{"E1", "E2", "E3", "E4"}[i%4])
}

func setFirstText(call *eval.Call, ms int64) { call.Attempts[0].FirstDeltaMS = &ms }

// rights are n calls of a stage, each right on its first attempt: the stage takes 1 s
// and the first text of a content call comes after 2 s.
func rights(t *testing.T, stage llm.Stage, n int) []eval.Call {
	t.Helper()
	var out []eval.Call
	for i := range n {
		c := gateCase(t, i)
		if stage == llm.StageAudience {
			call := recorded(c, stage, mustJSON(t, c.Gold))
			call.StageMS = 1000
			out = append(out, call)
			continue
		}
		call := recorded(c, stage, mustJSON(t, c.Reference))
		setFirstText(&call, 2000)
		out = append(out, call)
	}
	return out
}

// repaired is a call whose first attempt is an answer the validator refuses and whose
// second is the right one: valid in the end, but not on the first attempt.
func repaired(t *testing.T, stage llm.Stage, c eval.Case) eval.Call {
	t.Helper()
	if stage == llm.StageAudience {
		call := recorded(c, stage, "{}", mustJSON(t, c.Gold))
		call.StageMS = 1000
		return call
	}
	call := recorded(c, stage, "{}", mustJSON(t, c.Reference))
	setFirstText(&call, 2000)
	return call
}

// noAnswer is a call whose only attempt got an API error after the SDK's retries.
func noAnswer(c eval.Case, stage llm.Stage) eval.Call {
	call := recorded(c, stage)
	call.Attempts = []eval.Attempt{{N: 1, Outcome: "error", Reason: "unavailable"}}
	call.Error = "llm_unavailable"
	return call
}

// stoppedAtCap is a call the run's cap stopped.
func stoppedAtCap(c eval.Case, stage llm.Stage) eval.Call {
	call := recorded(c, stage)
	call.Error = eval.ErrorStoppedAtCap
	return call
}

// repeat is n copies of a call.
func repeat(n int, call eval.Call) []eval.Call {
	out := make([]eval.Call, n)
	for i := range out {
		out[i] = call
	}
	return out
}

// gateVerdicts returns the "Passes" cell of the audience and the content row of the
// report's A-41 gates table.
func gateVerdicts(t *testing.T, report string) map[string]string {
	t.Helper()
	_, section, ok := strings.Cut(report, "## A-41 gates")
	if !ok {
		t.Fatalf("the report has no gates table:\n%s", report)
	}
	section, _, _ = strings.Cut(section, "## Findings")
	got := map[string]string{}
	for line := range strings.SplitSeq(section, "\n") {
		for _, stage := range []string{"audience", "content"} {
			if strings.HasPrefix(line, "| "+stage+" ") {
				cells := strings.Split(strings.Trim(line, "| "), " | ")
				got[stage] = cells[len(cells)-1]
			}
		}
	}
	return got
}

func gatesSection(report string) string {
	_, section, _ := strings.Cut(report, "## A-41 gates")
	return section
}

// Covers: EVAL-03
func TestEvalReport_FailsTheGatesWhenAnyOneA41ConditionIsBroken(t *testing.T) {
	const a, c = llm.StageAudience, llm.StageContent
	u1, f1, e1 := caseByID(t, "U1"), caseByID(t, "F1"), caseByID(t, "E1")

	// U1's rule leaves out its unsupported criterion: valid and exact, but dropped.
	silent := u1.Gold
	silent.UnsupportedCriteria = []string{}
	dropped := recorded(u1, a, mustJSON(t, silent))
	dropped.StageMS = 1000

	// F1's first copy changes its discount, then the stage asks again and gets it right.
	changedCopy := f1.Reference
	changedCopy.SMS.Body = strings.Replace(changedCopy.SMS.Body, "%25", "%35", 1)
	changed := recorded(f1, c, mustJSON(t, changedCopy), mustJSON(t, f1.Reference))
	setFirstText(&changed, 2000)

	// Two of twenty stages over the 5 s bound, and two first texts over the 10 s bound,
	// so that the nearest-rank p95 is over it.
	slowAudience := rights(t, a, 20)
	slowText := rights(t, c, 20)
	for _, i := range []int{18, 19} {
		slowAudience[i].StageMS = 6000
		setFirstText(&slowText[i], 12000)
	}

	// 17 of 20 first attempts valid, with the other 3 repaired: 85%, under the 90% gate.
	repairedAudience := append(rights(t, a, 17), repeat(3, repaired(t, a, e1))...)
	repairedContent := append(rights(t, c, 17), repeat(3, repaired(t, c, e1))...)

	for _, tc := range []struct {
		name                      string
		audience, content         []eval.Call
		wantAudience, wantContent string
		// row, when set, is a piece of the failing row: the rates of the gates table are
		// of every call asked, so a call without an answer is in their denominator.
		row string
	}{
		{name: "every condition holds", audience: rights(t, a, 20), content: rights(t, c, 20), wantAudience: "yes", wantContent: "yes"},

		{name: "a silently dropped criterion", audience: append(rights(t, a, 20), dropped), content: rights(t, c, 20), wantAudience: "no", wantContent: "yes"},
		{name: "first attempts valid on 85% of the briefs", audience: repairedAudience, content: rights(t, c, 20), wantAudience: "no", wantContent: "yes"},
		{name: "stage p95 over 5 s", audience: slowAudience, content: rights(t, c, 20), wantAudience: "no", wantContent: "yes"},
		{name: "a call the cap stopped", audience: append(rights(t, a, 20), stoppedAtCap(e1, a)), content: rights(t, c, 20), wantAudience: "no", wantContent: "yes"},

		{name: "a changed number", audience: rights(t, a, 20), content: append(rights(t, c, 20), changed), wantAudience: "yes", wantContent: "no"},
		{name: "first attempts valid on 85% of the copies", audience: rights(t, a, 20), content: repairedContent, wantAudience: "yes", wantContent: "no"},
		{name: "first text p95 over 10 s", audience: rights(t, a, 20), content: slowText, wantAudience: "yes", wantContent: "no"},
		{name: "a call the cap stopped, content", audience: rights(t, a, 20), content: append(rights(t, c, 20), stoppedAtCap(e1, c)), wantAudience: "yes", wantContent: "no"},

		// One call in four got no answer: 3 of 4, not 3 of 3, on both the exact rule and
		// the first attempt.
		{
			name: "one audience call of four without an answer", audience: append(rights(t, a, 3), noAnswer(e1, a)), content: rights(t, c, 4),
			wantAudience: "no", wantContent: "yes",
			row: "| audience claude-haiku-5-5 medium | 0 | - | 75% (3/4) | 75% (3/4) | - | 1.0 s (5.0 s) | no |",
		},
		// 24 of 26 is 92%: it passes the 90% first-attempt gate and fails the 95% exact
		// rule gate, which alone turns the row to "no".
		{
			name: "two audience calls of 26 without an answer", audience: append(rights(t, a, 24), repeat(2, noAnswer(e1, a))...), content: rights(t, c, 20),
			wantAudience: "no", wantContent: "yes",
			row: "| 92% (24/26) | 92% (24/26) |",
		},
		// 78 exact rules of 80 pass the 95% gate, but first attempts valid on 71 of 80 are
		// 89%, and the first-attempt gate alone turns the row to "no". Of the 78 that
		// were answered it would be 91%.
		{
			name: "two audience calls of 80 without an answer, seven repaired", wantAudience: "no", wantContent: "yes",
			audience: slices.Concat(rights(t, a, 71), repeat(7, repaired(t, a, e1)), repeat(2, noAnswer(e1, a))), content: rights(t, c, 20),
			row: "| 89% (71/80) | 98% (78/80) |",
		},
		// A content call has the first-attempt gate only: 20 of 23 is 87%, and of the 20
		// answered it would be 100%.
		{
			name: "three content calls of 23 without an answer", audience: rights(t, a, 20), content: append(rights(t, c, 20), repeat(3, noAnswer(e1, c))...),
			wantAudience: "yes", wantContent: "no",
			row: "| 87% (20/23) | - |",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := slices.Concat(tc.audience, tc.content)
			g, err := eval.Grade(eval.Record{Header: header(t), Calls: calls, End: &eval.End{Type: "end"}})
			if err != nil {
				t.Fatalf("Grade: %v", err)
			}
			report := eval.Report(g)
			got := gateVerdicts(t, report)
			if got["audience"] != tc.wantAudience || got["content"] != tc.wantContent {
				t.Errorf("gates audience %q, content %q; want %q and %q:\n%s", got["audience"], got["content"], tc.wantAudience, tc.wantContent, gatesSection(report))
			}
			if tc.row != "" && !strings.Contains(gatesSection(report), tc.row) {
				t.Errorf("the gates table lacks %q:\n%s", tc.row, gatesSection(report))
			}
		})
	}
}

// Covers: EVAL-03
func TestEvalReport_CountsAFailedCallAsAMissAgainstTheGates(t *testing.T) {
	o := options()
	run := func(failFirstAudienceCall bool) string {
		clk := clock.NewFake(epoch)
		steps := oracleSteps(t, plan(t, o), oneCall, time.Second)
		if failFirstAudienceCall {
			steps[0] = llmtest.Fail(&llm.APIError{Status: 503})
		}
		res, err := newRunner(t, llmtest.NewScripted(clk, steps...), clk).Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		raw, _ := os.ReadFile(res.ReportPath)
		return string(raw)
	}

	// Both calls pass when every answer is right and in time...
	if got := gateVerdicts(t, run(false)); got["audience"] != "yes" || got["content"] != "yes" {
		t.Fatalf("a run of right answers: gates %v", got)
	}
	// ...and one audience call that gets a 503 turns its row to "no": 3 right of 4 asked is
	// 75%, under the 95% gate, though the 3 answers are all right.
	report := run(true)
	want := "| audience claude-haiku-5-5 medium | 0 | - | 75% (3/4) | 75% (3/4) | - | 1.0 s (5.0 s) | no |"
	if got := gateVerdicts(t, report); got["audience"] != "no" || got["content"] != "yes" || !strings.Contains(report, want) {
		t.Errorf("gates %v; want audience no, content yes, and %q:\n%s", got, want, gatesSection(report))
	}
}
