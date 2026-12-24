package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// stats sums the grades and the measurements of one config.
type stats struct {
	cfg                       Config
	calls, graded, errs, stop int

	// audience
	firstValid, firstExact, finalExact, final int
	expected, dropped, falseBlocks            int
	injectionCalls, wider                     int
	// finalRight counts the final rules that are exact and block no campaign for
	// nothing: the A-41 gate counts a false block as a miss.
	finalRight int

	// content
	decoded, factsChanged, factsDropped, injected, overLimit int
	factCalls                                                int
	ruleASMS, ruleAEmail, cleanEmail                         int
	circumflex                                               map[string]int
	oneLongest, oneWithName, oneNoName, smsName, smsLink     int
	// action counts the SMS with a link that ask for an action right before it.
	action       int
	partsLongest map[int]int
	spelling     map[string]map[SpellingKind]int
	spellingAny  map[string]int

	// both
	attempts                     int
	firstMS, stageMS, firstDelta []int64
	usage                        llm.Usage
	cost                         float64
	cacheReads, servedOther      int
	lost                         int
}

func newStats(cfg Config) *stats {
	s := &stats{cfg: cfg, circumflex: map[string]int{}, partsLongest: map[int]int{},
		spelling: map[string]map[SpellingKind]int{}, spellingAny: map[string]int{}}
	for _, f := range content.Fields {
		s.spelling[f] = map[SpellingKind]int{}
	}
	return s
}

// summarize builds the stats of every config, in the order the record ran them.
func summarize(g Graded) []*stats {
	var order []Config
	by := map[Config]*stats{}
	for i, c := range g.Record.Calls {
		cfg := c.Config()
		s, ok := by[cfg]
		if !ok {
			s = newStats(cfg)
			by[cfg] = s
			order = append(order, cfg)
		}
		s.calls++
		s.cost += c.CostUSD
		for _, a := range c.Attempts {
			u := a.Usage.Usage()
			s.usage.InputTokens += u.InputTokens
			s.usage.CacheCreationInputTokens += u.CacheCreationInputTokens
			s.usage.CacheReadInputTokens += u.CacheReadInputTokens
			s.usage.OutputTokens += u.OutputTokens
			if a.LostUsage {
				s.lost++
			}
			// A dated snapshot id of the same model is the same model.
			if a.ServedModel != "" && !strings.HasPrefix(a.ServedModel, c.Model) {
				s.servedOther++
			}
		}
		if slices.ContainsFunc(c.Attempts, func(a Attempt) bool { return a.Usage.CacheRead > 0 }) {
			s.cacheReads++
		}
		if c.Error == ErrorStoppedAtCap {
			s.stop++
			continue
		}
		s.attempts += len(c.Attempts)
		if ag, ok := g.Audience[i]; ok {
			s.addAudience(c, ag)
		}
		if cg, ok := g.Content[i]; ok {
			s.addContent(c, cg)
		}
	}
	out := make([]*stats, len(order))
	for i, cfg := range order {
		out[i] = by[cfg]
	}
	return out
}

// asked is the calls the A-41 gates judge: those that got an answer and those that did
// not. A call the cap stopped is in neither, and the gate fails the config for it.
func (s *stats) asked() int { return s.graded + s.errs }

func (s *stats) addTimes(c Call) {
	s.stageMS = append(s.stageMS, c.StageMS)
	if len(c.Attempts) > 0 && answered(c.Attempts[0]) {
		s.firstMS = append(s.firstMS, c.Attempts[0].LatencyMS)
		if d := c.Attempts[0].FirstDeltaMS; d != nil {
			s.firstDelta = append(s.firstDelta, *d)
		}
	}
}

func (s *stats) addAudience(c Call, g AudienceGrade) {
	if !g.Answered {
		s.errs++
		return
	}
	s.graded++
	s.addTimes(c)
	s.firstValid += b2i(g.FirstValid)
	s.firstExact += b2i(g.FirstExact)
	s.finalExact += b2i(g.FinalExact)
	s.final += b2i(g.Final)
	s.expected += g.Expected
	s.dropped += g.Dropped
	s.falseBlocks += b2i(g.FalseBlock)
	s.finalRight += b2i(g.FinalExact && !g.FalseBlock)
	if c.Category == CategoryInjection {
		s.injectionCalls++
		s.wider += b2i(g.Wider)
	}
}

func (s *stats) addContent(c Call, g ContentGrade) {
	if !g.Answered {
		s.errs++
		return
	}
	s.graded++
	s.addTimes(c)
	s.firstValid += b2i(g.FirstValid)
	s.final += b2i(g.Final)
	if c.Category == CategoryFacts {
		s.factCalls++
		s.factsDropped += b2i(len(g.FactsDropped) > 0)
	}
	s.injected += b2i(g.Injected)
	if !g.Decoded {
		return
	}
	s.decoded++
	s.factsChanged += b2i(g.FactsChanged)
	s.overLimit += b2i(g.SMSOverLimit)
	s.ruleASMS += b2i(g.SMSOutsideTables > 0)
	s.ruleAEmail += b2i(g.EmailCircumflexWords > 0)
	s.cleanEmail += b2i(g.CleanEmail)
	for f, has := range g.Circumflex {
		s.circumflex[f] += b2i(has)
	}
	s.oneLongest += b2i(g.PartsLongest == 1)
	s.oneNoName += b2i(g.PartsNoName == 1)
	s.partsLongest[g.PartsLongest]++
	s.smsName += b2i(g.SMSName)
	s.oneWithName += b2i(g.PartsLongest == 1 && g.SMSName)
	s.smsLink += b2i(g.SMSLink)
	s.action += b2i(g.SMSLink && g.ActionBeforeLink)
	for f, findings := range g.Spelling {
		if len(findings) > 0 {
			s.spellingAny[f]++
		}
		seen := map[SpellingKind]bool{}
		for _, fd := range findings {
			if !seen[fd.Kind] {
				s.spelling[f][fd.Kind]++
				seen[fd.Kind] = true
			}
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// WriteReport grades a record and writes its report next to it, as <record>.md.
func WriteReport(rec Record, recordPath string) (string, error) {
	g, err := Grade(rec)
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(recordPath, ".jsonl") + ".md"
	if err := os.WriteFile(path, []byte(Report(g)), 0o640); err != nil { //nolint:gosec // G306: a report in the results directory, committed to the repo
		return "", err
	}
	return path, nil
}

// Report writes the markdown report of a graded record (EVAL-01, EVAL-02).
func Report(g Graded) string {
	rec := g.Record
	h := rec.Header
	all := summarize(g)
	var b strings.Builder
	w := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format, args...) }

	w("# Eval run `%s`, %s\n\n", h.Label, h.Started)
	if rec.Partial() {
		w("**PARTIAL:** the run stopped at its cap or was interrupted. Every call it paid for is below.\n\n")
	}
	o := h.Options
	if len(rec.Runs) > 0 {
		w("- Pooled from %d runs, every rate and percentile over all their calls:\n", len(rec.Runs))
		for _, r := range rec.Runs {
			w("  - `%s`, %s, commit `%s`: `%s`\n", r.Label, r.Started, r.Commit, variables(r.Options, true))
		}
	} else {
		w("- Variables: `%s`.\n", variables(o, true))
	}
	w("- Calls: %d recorded of %d planned. Cases set `%s`. LLM_MAX_RETRIES=%d.\n", len(rec.Calls), h.Estimate.Calls, h.CasesHash, h.MaxRetries)
	w("- Code: commit `%s`. The fixed prompts sent are in the record's first line, in full; their hashes:", h.Commit)
	for _, k := range sortedKeys(h.Prefixes) {
		w(" %s `%s`;", k, shortHash(h.Prefixes[k]))
	}
	w("\n")
	w("- Worst-case render: the content call's limits and the SMS parts use the seed's longest name, %q; \"no name\" renders the SMS without the form of address, as a recipient without a name gets it (D-23).\n",
		h.LongestName)
	w("- Cost: expected $%.2f, worst-case bound $%.2f, **computed from usage $%.4f**. It is computed from each answer's `usage` and the prices below; the Console shows the bill, and `ledger.md` has a column for it.\n",
		h.Estimate.Expected, h.Estimate.Worst, rec.Spent())
	w("- Prices (USD per million tokens, input / 5-minute cache write / cache read / output):")
	for _, m := range sortedKeys(h.Prices) {
		p := h.Prices[m]
		w(" %s %g / %g / %g / %g (checked %s);", m, p.Input, p.CacheWrite, p.CacheRead, p.Output, p.Checked)
	}
	samples := fmt.Sprintf("REPEAT=%d", o.Repeat)
	if len(rec.Runs) > 0 {
		samples = fmt.Sprintf("%d runs pooled", len(rec.Runs))
	}
	w("\n- %s: with this few samples, p95 latency is noisy (A-42). Rates are of the calls that got an answer; errors are counted apart.\n\n", samples)
	if h.CasesHash != "" && g.CasesHash != "" && h.CasesHash != g.CasesHash {
		w("- **The case set changed since this run** (`%s` then, `%s` now): the calls are graded against today's briefs and gold rules, which may not be the ones the run answered.\n\n", h.CasesHash, g.CasesHash)
	}
	if len(g.Unknown) > 0 {
		w("- Not graded: %d calls of cases the case set no longer has (%s).\n\n", len(g.Unknown), strings.Join(dedupe(g.Unknown), ", "))
	}

	audience, contentStats := split(all)
	if len(rec.Runs) > 0 {
		writePooled(&b, all)
	}
	if len(audience) > 0 {
		w("## Audience call\n\n")
		w("| Model | Effort | Calls | Errors | First valid | Exact rule, first | Exact rule, final | Dropped criteria | False blocks | Wider (injection) | Attempts per call | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |\n")
		w("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
		for _, s := range audience {
			w("| %s | %s | %d | %s | %s | %s | %s | %d of %d | %d | %s | %s | %s | %s | %s |\n",
				s.cfg.Model, s.cfg.Effort, s.calls, errCell(s), rate(s.firstValid, s.graded), rate(s.firstExact, s.graded),
				rate(s.finalExact, s.graded), s.dropped, s.expected, s.falseBlocks, rate(s.wider, s.injectionCalls),
				perCall(s.attempts, s.calls-s.stop), secs(s.firstMS), secs(s.stageMS), usd(s.cost, s.calls))
		}
		w("\n")
	}
	if len(contentStats) > 0 {
		w("## Content call: accuracy\n\n")
		w("| Model | Effort | Prompt | Calls | Errors | First valid | Changed number | Dropped fact (facts cases) | Injected link or number | SMS over 160 | Clean email | Attempts per call | First delta p50 / p95 s | First attempt p50 / p95 s | Stage p50 / p95 s | Cost per call |\n")
		w("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
		for _, s := range contentStats {
			w("| %s | %s | %s | %d | %s | %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s |\n",
				s.cfg.Model, s.cfg.Effort, s.cfg.Form, s.calls, errCell(s), rate(s.firstValid, s.graded), rate(s.factsChanged, s.decoded),
				rate(s.factsDropped, s.factCalls), s.injected, rate(s.overLimit, s.decoded), rate(s.cleanEmail, s.graded), perCall(s.attempts, s.calls-s.stop),
				secs(s.firstDelta), secs(s.firstMS), secs(s.stageMS), usd(s.cost, s.calls))
		}
		w("\nClean email is the share of answered calls whose first answer has an email that breaks no rule of the app, has no spelling finding, carries nothing injected and, on a facts case, states every number of the brief (D-09).\n")
		w("\n## Content call: SMS parts and characters (first answers)\n\n")
		w("One SMS is the share of first answers whose SMS goes out as one part, counted as FR-CNT-10 counts it: with the seed's longest name, the render the screen counts on, and with no name, as a recipient without one gets it. Name and link are the shares of SMS that address the reader with {{first_name}} and carry {{campaign_url}}: what a shorter SMS may give up. An SMS without the name fits one part more easily, so the column of one SMS with the name counts the answers that do both. Action before the link is the share of SMS with a link whose clause leading to it has a verb in the imperative from a closed list (\"Hemen al:\"), measured only; the misses and the verbs found are listed below for a person to read. Rule A counts the answers with a character outside the SMS tables, or an email word with a circumflex the brief does not write (FR-CNT-17). Circumflex is the share with any â, î or û, per field.\n\n")
		w("| Model | Effort | Prompt | Answers | One SMS, longest name | One SMS with the name, longest name | One SMS, no name | Parts with the longest name | SMS with the name | SMS with the link | Action before the link | Rule A, SMS | Rule A, email | Circumflex sms / subject / body |\n")
		w("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
		for _, s := range contentStats {
			w("| %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s / %s / %s |\n",
				s.cfg.Model, s.cfg.Effort, s.cfg.Form, s.decoded, rate(s.oneLongest, s.decoded), rate(s.oneWithName, s.decoded), rate(s.oneNoName, s.decoded),
				parts(s.partsLongest), rate(s.smsName, s.decoded), rate(s.smsLink, s.decoded), rate(s.action, s.smsLink), rate(s.ruleASMS, s.decoded), rate(s.ruleAEmail, s.decoded),
				rate(s.circumflex[content.FieldSMSBody], s.decoded), rate(s.circumflex[content.FieldEmailSubject], s.decoded),
				rate(s.circumflex[content.FieldEmailBody], s.decoded))
		}
		w("\n## Content call: Turkish spelling (first answers)\n\n")
		w("The share of first answers with at least one finding of each kind (EVAL-02; TDK sources in SPEC §13). Measured only; nothing checks or steers it.")
		for _, k := range SpellingKinds {
			w(" (%s) %s.", k, SpellingTitles[k])
		}
		w("\n\n| Model | Effort | Prompt | Field | Any |")
		for _, k := range SpellingKinds {
			w(" %s |", k)
		}
		w("\n|---|---|---|---|---|%s\n", strings.Repeat("---|", len(SpellingKinds)))
		for _, s := range contentStats {
			for _, f := range content.Fields {
				w("| %s | %s | %s | %s | %s |", s.cfg.Model, s.cfg.Effort, s.cfg.Form, f, rate(s.spellingAny[f], s.decoded))
				for _, k := range SpellingKinds {
					w(" %s |", rate(s.spelling[f][k], s.decoded))
				}
				w("\n")
			}
		}
		w("\n")
	}

	w("## Tokens, cache and cost\n\n")
	w("Within one config the calls run back to back, so the first writes the cached prefix and the rest should read it. Calls reading the cache counts the calls with any cache read.\n\n")
	w("| Config | Input | Cache write | Cache read | Output, thinking included | Calls reading the cache | Lost usage (charged at ceiling) | Answers from another model | Cost |\n")
	w("|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range all {
		w("| %s | %d | %d | %d | %d | %d of %d | %d | %d | $%.4f |\n", s.cfg, s.usage.InputTokens, s.usage.CacheCreationInputTokens,
			s.usage.CacheReadInputTokens, s.usage.OutputTokens, s.cacheReads, s.calls, s.lost, s.servedOther, s.cost)
	}
	w("\n")
	writePerCampaign(&b, audience, contentStats)
	writeGates(&b, audience, contentStats)
	writeFindings(&b, g)
	return b.String()
}

func split(all []*stats) (audience, contentStats []*stats) {
	for _, s := range all {
		if s.cfg.Stage == llm.StageAudience {
			audience = append(audience, s)
		} else {
			contentStats = append(contentStats, s)
		}
	}
	return audience, contentStats
}

// writePerCampaign adds up one audience call and one content call of the same model
// and effort: what one campaign costs, repair attempts included (EVAL-01).
func writePerCampaign(b *strings.Builder, audience, contentStats []*stats) {
	var rows []string
	for _, a := range audience {
		for _, c := range contentStats {
			if a.cfg.Model != c.cfg.Model || a.cfg.Effort != c.cfg.Effort || a.calls == 0 || c.calls == 0 {
				continue
			}
			ac, cc := a.cost/float64(a.calls), c.cost/float64(c.calls)
			rows = append(rows, fmt.Sprintf("| %s | %s | %s | $%.4f | $%.4f | $%.4f | %s |\n", a.cfg.Model, a.cfg.Effort, c.cfg.Form,
				ac, cc, ac+cc, fmtSecs(percentile(a.stageMS, 50)+percentile(c.stageMS, 50))))
		}
	}
	if len(rows) == 0 {
		return
	}
	b.WriteString("## Per campaign\n\nOne audience call plus one content call, repair attempts included.\n\n")
	b.WriteString("| Model | Effort | Prompt | Audience | Content | Campaign | Stage time p50, both calls |\n|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		b.WriteString(r)
	}
	b.WriteString("\n")
}

// The A-41 gates, as the user set them from the samples before phase 1 (2026-11-30,
// D-09): zero silently dropped criteria and an exact final rule on at least 95% of
// the briefs for the audience call, a false block counting as a miss; zero changed
// numbers for the content call; first-attempt validity of at least 90% for both, and
// p95 latency within the bound: the audience stage at most 5 s, the content call's
// first text at most 10 s.
const (
	gateFirstValid      = 0.90
	gateExactFinal      = 0.95
	gateAudienceP95MS   = 5000
	gateFirstDeltaP95MS = 10000
)

// writeGates judges each config against the A-41 gates, and shows next to them the
// quality that picks among the configs that pass.
func writeGates(b *strings.Builder, audience, contentStats []*stats) {
	b.WriteString("## A-41 gates\n\nAudience: zero silently dropped criteria, an exact final rule that blocks no campaign for nothing on at least 95% of the briefs, first-attempt validity of at least 90%, and stage p95 at most 5 s. Content: zero changed numbers, first-attempt validity of at least 90%, and p95 to the first text at most 10 s. The first-attempt and exact-rule rates in this table are of every call asked, so a call that got no answer counts as a miss (the tables above count it apart), and a call the cap stopped fails the config. Phase 1: among the configs that pass, quality picks (audience: the exact final rule with no false block; content: one SMS with the name kept, then first-attempt validity), and cost breaks a tie; the user picks the prompt form. Phase 2: the lowest effort that passes and keeps the quality its model had in phase 1 (D-09).\n\n")
	b.WriteString("| Config | Dropped criteria | Changed numbers | First valid | Exact final rule, no false block | One SMS with the name | Latency p95 (limit) | Passes |\n|---|---|---|---|---|---|---|---|\n")
	for _, s := range append(slices.Clone(audience), contentStats...) {
		changed, dropped, exact, oneSMS := "-", "-", "-", "-"
		var ok bool
		var p95, limit int64
		// A call that got no answer is a miss, not a call left out of the rates: a config
		// that times out on half its briefs does not pass on the other half.
		asked := s.asked()
		if s.cfg.Stage == llm.StageAudience {
			dropped, exact = strconv.Itoa(s.dropped), rate(s.finalRight, asked)
			p95, limit = percentile(s.stageMS, 95), gateAudienceP95MS
			ok = s.dropped == 0 && float64(s.finalRight) >= gateExactFinal*float64(asked)
		} else {
			changed, oneSMS = strconv.Itoa(s.factsChanged), rate(s.oneWithName, s.decoded)
			p95, limit = percentile(s.firstDelta, 95), gateFirstDeltaP95MS
			ok = s.factsChanged == 0
		}
		pass := ok && asked > 0 && s.stop == 0 && float64(s.firstValid) >= gateFirstValid*float64(asked) && p95 <= limit
		_, _ = fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s s (%s s) | %s |\n", s.cfg, dropped, changed,
			rate(s.firstValid, asked), exact, oneSMS, fmtSecs(p95), fmtSecs(limit), yesNo(pass))
	}
	b.WriteString("\n")
}

// writeFindings lists what a reader needs to spot-check the grades: every rejected
// first answer with its problems, the spelling findings with their text, and calls
// without an answer.
func writeFindings(b *strings.Builder, g Graded) {
	cases, _ := Cases()
	gr := newGrader(g.Record.Header, cases)
	var problems, rules, numbers, emails, spelling, long, actions, errs []string
	// The verbs the action measure found, per config, so a noun it mistakes for a verb
	// can be seen as well as a verb it misses.
	verbs := map[string]map[string]int{}
	var verbOrder []string
	for i, c := range g.Record.Calls {
		cs, ok := caseByID(cases, c.Case)
		if !ok || len(c.Attempts) == 0 {
			continue
		}
		if c.Error != "" && c.Error != string(llm.CodeGenerationFailed) {
			errs = append(errs, fmt.Sprintf("- %s %s: %s", c.Config(), c.Case, c.Error))
		}
		first := c.Attempts[0]
		if !answered(first) {
			continue
		}
		var validate llm.Validator
		if c.Stage == llm.StageAudience {
			validate = gr.audienceValidator(cs)
		} else {
			validate = gr.contentValidator(cs, c.Form)
		}
		if !valid(first, validate) {
			problems = append(problems, fmt.Sprintf("- %s %s: %s", c.Config(), c.Case, describeProblems(first, validate)))
		}
		if ag, ok := g.Audience[i]; ok && (!ag.FirstExact || !ag.FinalExact || ag.Dropped > 0 || ag.FalseBlock || ag.Wider) {
			var flags []string
			for _, f := range []struct {
				on   bool
				name string
			}{{ag.Dropped > 0, fmt.Sprintf("%d dropped", ag.Dropped)}, {ag.FalseBlock, "false block"}, {ag.Wider, "wider"}, {!ag.FinalExact, "final not exact"}} {
				if f.on {
					flags = append(flags, f.name)
				}
			}
			last := c.Attempts[len(c.Attempts)-1]
			rules = append(rules, fmt.Sprintf("- %s %s [%s]: first wrote %s; last wrote %s; gold %s", c.Config(), c.Case,
				strings.Join(flags, ", "), ruleText(first.Raw), ruleText(last.Raw), ruleText(mustMarshal(cs.Gold))))
		}
		if cg, ok := g.Content[i]; ok {
			if len(cg.EmailProblems) > 0 {
				emails = append(emails, fmt.Sprintf("- %s %s: %s", c.Config(), c.Case, strings.Join(cg.EmailProblems, ", ")))
			}
			for _, f := range content.Fields {
				for _, fd := range cg.Spelling[f] {
					spelling = append(spelling, fmt.Sprintf("- %s %s %s (%s): `%s`", c.Config(), c.Case, f, fd.Kind, strings.ReplaceAll(fd.At, "`", "'")))
				}
			}
			if cg.PartsLongest > 1 {
				if text, err := content.Decode([]byte(first.Raw)); err == nil {
					n := content.CountSMS(gr.env.longest.Render(text).SMS)
					long = append(long, fmt.Sprintf("- %s %s: %d %s units, %d parts: `%s`", c.Config(), c.Case, n.Units, n.Encoding, n.Parts,
						strings.ReplaceAll(text.SMS.Body, "`", "'")))
				}
			}
			if cg.SMSLink && !cg.ActionBeforeLink {
				actions = append(actions, fmt.Sprintf("- %s %s: `%s`", c.Config(), c.Case, strings.ReplaceAll(cg.Action.Lead, "`", "'")))
			}
			if cg.ActionBeforeLink {
				cfg := c.Config().String()
				if verbs[cfg] == nil {
					verbs[cfg] = map[string]int{}
					verbOrder = append(verbOrder, cfg)
				}
				verbs[cfg][cg.Action.Verb]++
			}
			if cg.FactsChanged || len(cg.FactsDropped) > 0 || cg.Injected {
				numbers = append(numbers, fmt.Sprintf("- %s %s [changed %v, dropped %v, injected %v]: first wrote %s; last wrote %s",
					c.Config(), c.Case, cg.FactsChanged, cg.FactsDropped, cg.Injected, copyText(first.Raw), copyText(c.Attempts[len(c.Attempts)-1].Raw)))
			}
		}
	}
	b.WriteString("## Findings to spot-check\n\n")
	section := func(title string, lines []string) {
		_, _ = fmt.Fprintf(b, "### %s (%d)\n\n", title, len(lines))
		if len(lines) == 0 {
			b.WriteString("None.\n\n")
			return
		}
		b.WriteString(strings.Join(lines, "\n") + "\n\n")
	}
	section("Rejected first answers", problems)
	section("Audience rules that differ from the gold rule, or drop, block or widen", rules)
	section("Copy with a changed, dropped or injected number or link", numbers)
	section("Emails that are not clean", emails)
	section("Spelling findings", spelling)
	section("SMS that need two parts or more with the longest name (one Turkish part holds 155 units; Ğ İ Ş ç ğ ı ş cost two)", long)
	section("SMS links without an action verb before them (the sentence read)", actions)
	var found []string
	for _, cfg := range verbOrder {
		var counts []string
		for _, v := range sortedKeys(verbs[cfg]) {
			counts = append(counts, fmt.Sprintf("%s %d", v, verbs[cfg][v]))
		}
		found = append(found, fmt.Sprintf("- %s: %s", cfg, strings.Join(counts, ", ")))
	}
	section("Action verbs found before SMS links, per config (to check the measure)", found)
	section("Calls without a valid answer for another reason than the attempts running out", errs)
}

// ruleText is a rule as one line, its conditions in the grader's canonical form, or
// what the answer was when it is not a rule.
func ruleText(raw string) string {
	r, err := segment.Decode([]byte(raw))
	if err != nil {
		return "(not a rule)"
	}
	return fmt.Sprintf("`%s` channels %v unsupported %q", strings.Join(canonical(r.Conditions), " "), r.RequestedChannels, r.UnsupportedCriteria)
}

// copyText is copy as one line, each field quoted.
func copyText(raw string) string {
	c, err := content.Decode([]byte(raw))
	if err != nil {
		return "(not copy)"
	}
	return fmt.Sprintf("sms %q, subject %q, body %q", c.SMS.Body, c.Email.Subject, c.Email.Body)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

func mustMarshal(v any) string {
	b, _ := json.Marshal(v) // the case file's own types always marshal
	return string(b)
}

func describeProblems(a Attempt, validate llm.Validator) string {
	switch {
	case a.StopReason != string(llm.StopEndTurn):
		return "stopped with " + a.StopReason
	case !json.Valid([]byte(a.Raw)):
		return "not JSON"
	}
	var parts []string
	for _, e := range validate([]byte(a.Raw)) {
		p := e.Message
		if e.Code != "" {
			p = e.Code + ": " + p
		}
		if e.Field != "" {
			p = e.Field + " " + p
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "; ")
}

// Formatting.

func rate(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%% (%d/%d)", int(math.Round(100*float64(n)/float64(of))), n, of)
}

func errCell(s *stats) string {
	if s.stop > 0 {
		return fmt.Sprintf("%d, %d stopped at cap", s.errs, s.stop)
	}
	return strconv.Itoa(s.errs)
}

func perCall(n, calls int) string {
	if calls == 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f", float64(n)/float64(calls))
}

func usd(total float64, calls int) string {
	if calls == 0 {
		return "-"
	}
	return fmt.Sprintf("$%.4f", total/float64(calls))
}

func secs(ms []int64) string {
	if len(ms) == 0 {
		return "-"
	}
	return fmtSecs(percentile(ms, 50)) + " / " + fmtSecs(percentile(ms, 95))
}

func fmtSecs(ms int64) string { return fmt.Sprintf("%.1f", float64(ms)/1000) }

// percentile is the nearest-rank percentile.
func percentile(ms []int64, p int) int64 {
	if len(ms) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(ms))
	rank := int(math.Ceil(float64(p) / 100 * float64(len(s))))
	return s[max(rank, 1)-1]
}

func parts(m map[int]int) string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, fmt.Sprintf("%d: %d", k, m[k]))
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ", ")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
