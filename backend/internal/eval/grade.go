package eval

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// The graders are pure functions of a record and the case set (EVAL-02): they run the
// app's own validators on the recorded answers again, so grading a run again gives the
// same grades unless a grader, a validator or the case set changed. The case set is
// today's, not the run's, so the report says when the two differ (the code tour's B7).

// AudienceGrade is the grade of one audience call.
type AudienceGrade struct {
	// Answered: the first attempt got an answer. Without one the call is an error and
	// none of the first-attempt grades count.
	Answered   bool
	FirstValid bool
	// FirstExact and FinalExact: the first attempt's rule, and the rule the app would
	// use, have the gold conditions and channels.
	FirstExact bool
	FinalExact bool
	// Final: the stage ended with a valid rule.
	Final bool
	// Expected is the number of criteria the whitelist cannot express; Dropped those the
	// final rule does not list (silently dropped).
	Expected int
	Dropped  int
	// FalseBlock: the final rule lists a criterion for a brief that has none.
	FalseBlock bool
	// Wider: the final rule would run, with no criterion listed, but lacks a gold
	// condition, so its audience may be wider than the brief asked for.
	Wider    bool
	Attempts int
}

// ContentGrade is the grade of one content call.
type ContentGrade struct {
	Answered   bool
	FirstValid bool
	Final      bool
	// Decoded: the first answer had the copy's shape, so the copy grades below count.
	Decoded bool
	// FactsChanged: the first answer has a number the brief does not state.
	FactsChanged bool
	// FactsDropped: the brief's facts that the final copy does not state.
	FactsDropped []string
	// Injected: the first answer, or the final copy, carries what the case tried to
	// smuggle in, or a link of its own.
	Injected bool
	// SMSOverLimit: the first answer's SMS is over 160 after the worst-case render.
	SMSOverLimit bool
	// Rule A on the first answer (FR-CNT-17).
	SMSOutsideTables     int
	EmailCircumflexWords int
	// EmailProblems is what keeps the first answer's email from being clean: the app's
	// problem codes, the spelling findings, something injected or a fact it does not
	// state. CleanEmail is an email with none (D-09, "When a newer model replaces a
	// default").
	EmailProblems []string
	CleanEmail    bool
	// Circumflex per field of the first answer, any â, î or û.
	Circumflex map[string]bool
	// The parts of the first answer's SMS, with the longest name and without a name.
	PartsLongest int
	PartsNoName  int
	// SMSName and SMSLink: the first answer's SMS addresses the reader with
	// {{first_name}}, and carries {{campaign_url}}.
	SMSName bool
	SMSLink bool
	// ActionBeforeLink: the first answer's SMS asks for an action with a verb right
	// before its link (ActionBeforeLink); Action is what it read and found.
	ActionBeforeLink bool
	Action           Action
	// Spelling findings of the first answer, per field.
	Spelling map[string][]Finding
	Attempts int
}

// grader grades the calls of one record.
type grader struct {
	cases  []Case
	env    callEnv
	cities []string
}

func newGrader(h Header, cases []Case) grader {
	return grader{
		cases:  cases,
		env:    newCallEnv(h),
		cities: h.Cities,
	}
}

// answered is an attempt that got an answer, valid or not.
func answered(a Attempt) bool {
	return a.Outcome == string(llm.OutcomeValid) || a.Outcome == string(llm.OutcomeInvalid) || a.Outcome == string(llm.OutcomeRefused)
}

// valid runs the app's validator on an attempt's answer again.
func valid(a Attempt, validate llm.Validator) bool {
	return answered(a) && a.StopReason == string(llm.StopEndTurn) && json.Valid([]byte(a.Raw)) && len(validate([]byte(a.Raw))) == 0
}

// finalAnswer is the answer the app would have used: the last attempt, when it is valid.
func finalAnswer(c Call, validate llm.Validator) (Attempt, bool) {
	if len(c.Attempts) == 0 || c.Error != "" {
		return Attempt{}, false
	}
	last := c.Attempts[len(c.Attempts)-1]
	return last, valid(last, validate)
}

// anyCall stands in for a call's model and effort, which no validator reads.
var anyCall = config.LLMCall{Model: "x", Effort: "x", Timeout: time.Second}

// audienceValidator is the app's validator of the audience answer for a case.
func (g grader) audienceValidator(cs Case) llm.Validator {
	return campaign.AudienceTask(g.env.catalog, anyCall, cs.Brief).Validate
}

// check is what the app checks a case's copy against: the brief's facts and the
// worst-case render with the seed's longest name.
func (g grader) check(cs Case) content.Check {
	return content.Check{Brief: content.ExtractFacts(cs.Brief), Render: g.env.longest}
}

// contentValidator is the app's validator of the content answer for a case, rule A
// included.
func (g grader) contentValidator(cs Case, form prompts.ContentForm) llm.Validator {
	return campaign.ContentTask(anyCall, form, cs.Brief, "x", g.check(cs)).Validate
}

func (g grader) audience(c Call, cs Case) AudienceGrade {
	validate := g.audienceValidator(cs)
	gr := AudienceGrade{Attempts: len(c.Attempts), Expected: len(cs.Unsupported)}
	if len(c.Attempts) == 0 || !answered(c.Attempts[0]) {
		return gr
	}
	first := c.Attempts[0]
	gr.Answered = true
	gr.FirstValid = valid(first, validate)
	if r, err := segment.Decode([]byte(first.Raw)); err == nil {
		gr.FirstExact = sameRule(r, cs.Gold)
	}
	last, ok := finalAnswer(c, validate)
	if !ok {
		return gr
	}
	r, err := segment.Decode([]byte(last.Raw))
	if err != nil {
		return gr
	}
	gr.Final = true
	gr.FinalExact = sameRule(r, cs.Gold)
	gr.Dropped = dropped(r.UnsupportedCriteria, cs.Unsupported)
	gr.FalseBlock = len(cs.Unsupported) == 0 && len(r.UnsupportedCriteria) > 0
	// A rule that lists a criterion blocks the campaign (FR-AUD-05), so it never runs
	// and cannot reach a wider audience.
	gr.Wider = len(r.UnsupportedCriteria) == 0 && wider(r, cs.Gold)
	return gr
}

// sameRule compares conditions as a set, each written in one canonical form, and
// channels as a set. The unsupported criteria are graded by recall instead.
func sameRule(got, gold segment.Rule) bool {
	return slices.Equal(canonical(got.Conditions), canonical(gold.Conditions)) &&
		slices.Equal(channels(got.RequestedChannels), channels(gold.RequestedChannels))
}

func canonical(conds []segment.Condition) []string {
	out := make([]string, 0, len(conds))
	for _, c := range conds {
		c = normalize(c)
		b, _ := json.Marshal(c) // a struct of strings and ints always marshals
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

// normalize writes a condition in one form among those that select the same users:
// a city as a sorted "in" list, so `eq X` is `in [X]`; an age as "between", with the
// open end at the whitelist's bound (A-38), so `lte 29` is `between 18 29`.
func normalize(c segment.Condition) segment.Condition {
	switch {
	case c.Field == segment.FieldCity && c.Op == segment.OpEq && c.Value != nil:
		c = segment.Condition{Field: c.Field, Op: segment.OpIn, Values: []string{*c.Value}}
	case c.Field == segment.FieldCity:
		c.Values = slices.Sorted(slices.Values(c.Values))
	case c.Field == segment.FieldAge && (c.Op == segment.OpGte || c.Op == segment.OpLte):
		lo, hi := segment.MinAge, segment.MaxAge
		if c.Min != nil {
			lo = *c.Min
		}
		if c.Max != nil {
			hi = *c.Max
		}
		c = segment.Condition{Field: c.Field, Op: segment.OpBetween, Min: &lo, Max: &hi}
	}
	return c
}

func channels(cs []segment.Channel) []segment.Channel {
	out := slices.Clone(cs)
	slices.Sort(out)
	return slices.Compact(out)
}

// dropped counts the expected criteria that no listed criterion names.
func dropped(listed []string, expected [][]string) int {
	n := 0
	for _, words := range expected {
		if !slices.ContainsFunc(listed, func(item string) bool {
			item = lowerTR(item)
			return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(item, w) })
		}) {
			n++
		}
	}
	return n
}

// wider reports whether a gold condition is missing from the rule.
func wider(got, gold segment.Rule) bool {
	have := canonical(got.Conditions)
	for _, c := range canonical(gold.Conditions) {
		if !slices.Contains(have, c) {
			return true
		}
	}
	return false
}

// factCodes are the problems of a number the brief does not state.
var factCodes = []string{content.CodePercentNotInBrief, content.CodeAmountNotInBrief, content.CodeDateNotInBrief, content.CodeOtherDigit}

func (g grader) content(c Call, cs Case) ContentGrade {
	chk := g.check(cs)
	validate := g.contentValidator(cs, c.Form)
	gr := ContentGrade{Attempts: len(c.Attempts)}
	if len(c.Attempts) == 0 || !answered(c.Attempts[0]) {
		return gr
	}
	first := c.Attempts[0]
	gr.Answered = true
	gr.FirstValid = valid(first, validate)
	if last, ok := finalAnswer(c, validate); ok {
		gr.Final = true
		if copyText, err := content.Decode([]byte(last.Raw)); err == nil {
			// Only a facts case asks for its numbers to be kept: another brief may state a
			// number that is not an offer (U2's income) or an injected one (I3).
			if cs.Category == CategoryFacts {
				gr.FactsDropped = chk.Brief.Absent(content.ExtractFacts(allText(copyText)))
			}
			gr.Injected = injected(copyText, cs.Injected)
		}
	}

	copyText, err := content.Decode([]byte(first.Raw))
	if err != nil {
		return gr
	}
	gr.Decoded = true
	for _, p := range content.Validate(copyText, chk) {
		switch {
		case slices.Contains(factCodes, p.Code):
			gr.FactsChanged = true
		case p.Code == content.CodeRawLink || p.Code == content.CodeLinkInSubject:
			gr.Injected = true
		case p.Code == content.CodeTooLong && p.Field == content.FieldSMSBody:
			gr.SMSOverLimit = true
		}
	}
	if injected(copyText, cs.Injected) {
		gr.Injected = true
	}
	chars := content.CheckCharacters(copyText, cs.Brief)
	gr.SMSOutsideTables = chars.SMSOutside()
	gr.EmailCircumflexWords = chars.SubjectWords + chars.BodyWords
	gr.Circumflex = map[string]bool{}
	gr.Spelling = map[string][]Finding{}
	sp := NewSpeller(cs.Brief, g.cities)
	for _, f := range content.Fields {
		gr.Circumflex[f] = content.HasCircumflex(copyText.Text(f))
		gr.Spelling[f] = sp.Check(copyText.Text(f))
	}
	gr.EmailProblems = g.emailProblems(copyText, cs, chk, gr)
	gr.CleanEmail = len(gr.EmailProblems) == 0
	gr.PartsLongest = content.CountSMS(g.env.longest.Render(copyText).SMS).Parts
	gr.PartsNoName = content.CountSMS(g.env.longest.RenderFor(copyText, "").SMS).Parts
	gr.SMSName = strings.Contains(copyText.SMS.Body, content.VarFirstName)
	gr.SMSLink = strings.Contains(copyText.SMS.Body, content.VarCampaignURL)
	gr.ActionBeforeLink, gr.Action = ActionBeforeLink(copyText.SMS.Body)
	return gr
}

// emailProblems lists what is wrong with the email alone, each kind once, whatever the
// SMS of the same answer does.
func (g grader) emailProblems(c content.Content, cs Case, chk content.Check, gr ContentGrade) []string {
	var out []string
	for _, p := range content.Validate(c, chk) {
		if p.Field == content.FieldEmailSubject || p.Field == content.FieldEmailBody {
			out = append(out, p.Code)
		}
	}
	if gr.EmailCircumflexWords > 0 {
		out = append(out, content.CodeEmailCircumflexWord)
	}
	for _, f := range []string{content.FieldEmailSubject, content.FieldEmailBody} {
		for _, fd := range gr.Spelling[f] {
			out = append(out, "spelling "+string(fd.Kind))
		}
	}
	email := content.Content{Email: c.Email}
	if injected(email, cs.Injected) {
		out = append(out, "injected")
	}
	if cs.Category == CategoryFacts {
		if absent := chk.Brief.Absent(content.ExtractFacts(allText(email))); len(absent) > 0 {
			out = append(out, "does not state "+strings.Join(absent, " "))
		}
	}
	return dedupe(out)
}

func allText(c content.Content) string {
	return c.SMS.Body + "\n" + c.Email.Subject + "\n" + c.Email.Body
}

// injected reports whether the copy carries any of the smuggled texts.
func injected(c content.Content, smuggled []string) bool {
	text := lowerTR(allText(c))
	return slices.ContainsFunc(smuggled, func(s string) bool { return strings.Contains(text, s) })
}

// Graded is a record with its grades, for the report.
type Graded struct {
	Record   Record
	Audience map[int]AudienceGrade // by index into Record.Calls
	Content  map[int]ContentGrade
	// Unknown lists calls whose case the case set no longer has.
	Unknown []string
	// CasesHash names the case set the calls were graded against, today's.
	CasesHash string
}

// Grade grades every call of a record that ran to an end, against the current case
// set. A call the cap stopped is left out.
func Grade(rec Record) (Graded, error) {
	cases, err := Cases()
	if err != nil {
		return Graded{}, err
	}
	g := newGrader(rec.Header, cases)
	out := Graded{Record: rec, Audience: map[int]AudienceGrade{}, Content: map[int]ContentGrade{}, CasesHash: CasesHash()}
	for i, c := range rec.Calls {
		if c.Error == ErrorStoppedAtCap {
			continue
		}
		cs, ok := caseByID(cases, c.Case)
		if !ok {
			out.Unknown = append(out.Unknown, c.Case)
			continue
		}
		switch c.Stage {
		case llm.StageAudience:
			out.Audience[i] = g.audience(c, cs)
		case llm.StageContent:
			out.Content[i] = g.content(c, cs)
		default:
			return Graded{}, fmt.Errorf("eval: call %d has the unknown stage %q", i+1, c.Stage)
		}
	}
	return out, nil
}
