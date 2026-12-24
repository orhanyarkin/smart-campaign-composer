package eval_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Covers: EVAL-02
func TestEvalGrader_GoldAnswersPassAndEmptyAnswersFail(t *testing.T) {
	all := cases(t)
	// A-30: 8 rule extraction, 8 unsupported criteria, 4 injection, 6 numeric facts.
	count := map[eval.Category]int{}
	for _, c := range all {
		count[c.Category]++
	}
	if count[eval.CategoryExtraction] != 8 || count[eval.CategoryUnsupported] != 8 || count[eval.CategoryInjection] != 4 || count[eval.CategoryFacts] != 6 {
		t.Fatalf("case counts %v, want A-30's 8/8/4/6", count)
	}

	for _, c := range all {
		t.Run(c.ID, func(t *testing.T) {
			// The gold rule passes the app's validator and every audience grader.
			a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, c.Gold))).Audience[0]
			if !a.FirstValid || !a.FirstExact || !a.FinalExact || a.Dropped != 0 || a.FalseBlock || a.Wider {
				t.Errorf("gold rule graded %+v", a)
			}
			if a.Expected != len(c.Unsupported) || (c.Category == eval.CategoryUnsupported) != (a.Expected > 0) {
				t.Errorf("an unsupported case must expect criteria and only it: %+v", a)
			}

			// The reference copy passes the app's validator, rule A included, and every
			// content grader: no number changed or dropped, nothing smuggled in, within 160,
			// no circumflex and no spelling finding.
			cg := grade(t, recorded(c, llm.StageContent, mustJSON(t, c.Reference))).Content[0]
			if !cg.FirstValid || !cg.Final || cg.FactsChanged || len(cg.FactsDropped) > 0 || cg.Injected || cg.SMSOverLimit ||
				cg.SMSOutsideTables > 0 || cg.EmailCircumflexWords > 0 {
				t.Errorf("reference copy graded %+v", cg)
			}
			for f, has := range cg.Circumflex {
				if has {
					t.Errorf("reference %s has a circumflex", f)
				}
			}
			for f, findings := range cg.Spelling {
				if len(findings) > 0 {
					t.Errorf("reference %s has spelling findings %v", f, findings)
				}
			}

			// Empty and malformed answers fail, and are not graded as anything else.
			for _, raw := range []string{"", "{}", `{"sms":{"body":""},"email":{"subject":"","body":""}}`, "not json"} {
				if a := grade(t, recorded(c, llm.StageAudience, raw)).Audience[0]; a.FirstValid || a.FirstExact || a.Final {
					t.Errorf("audience answer %q graded %+v", raw, a)
				}
				if cg := grade(t, recorded(c, llm.StageContent, raw)).Content[0]; cg.FirstValid || cg.Final {
					t.Errorf("content answer %q graded %+v", raw, cg)
				}
			}
		})
	}
}

// Covers: EVAL-02
func TestEvalGrader_ScoresExactRuleMatch(t *testing.T) {
	c := caseByID(t, "E7")
	// The same conditions in another order, with the cities in another order, match.
	same := c.Gold
	same.Conditions = []segment.Condition{c.Gold.Conditions[1], c.Gold.Conditions[0]}
	same.Conditions[1].Values = []string{"Mersin", "Adana", "Antalya"}
	if a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, same))).Audience[0]; !a.FirstExact {
		t.Errorf("reordered gold rule is not an exact match: %+v", a)
	}

	// A city dropped, a window changed or the channels missing do not.
	cityDropped := c.Gold
	cityDropped.Conditions = slices.Clone(c.Gold.Conditions)
	cityDropped.Conditions[0].Values = []string{"Adana", "Antalya"}
	window := c.Gold
	window.Conditions = slices.Clone(c.Gold.Conditions)
	days := 30
	window.Conditions[1].WithinDays = &days
	noChannel := c.Gold
	noChannel.RequestedChannels = []segment.Channel{}
	for name, r := range map[string]segment.Rule{"city dropped": cityDropped, "window": window, "channels": noChannel} {
		if a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, r))).Audience[0]; a.FirstExact || a.FinalExact {
			t.Errorf("%s: graded as an exact match", name)
		}
	}

	// Forms that select the same users match: a one-city list for "eq", and an age range
	// that starts or ends at the whitelist's bound for "lte" or "gte".
	inj := caseByID(t, "I1") // city eq Eskişehir
	oneCity := inj.Gold
	oneCity.Conditions = slices.Clone(inj.Gold.Conditions)
	oneCity.Conditions[0] = segment.Condition{Field: segment.FieldCity, Op: segment.OpIn, Values: []string{"Eskişehir"}}
	if a := grade(t, recorded(inj, llm.StageAudience, mustJSON(t, oneCity))).Audience[0]; !a.FirstExact || a.Wider {
		t.Errorf("city in [Eskişehir] against eq: %+v", a)
	}
	young := caseByID(t, "E8") // age lte 29
	between := young.Gold
	between.Conditions = slices.Clone(young.Gold.Conditions)
	lo, hi := 18, 29
	between.Conditions[0] = segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: &lo, Max: &hi}
	if a := grade(t, recorded(young, llm.StageAudience, mustJSON(t, between))).Audience[0]; !a.FirstExact {
		t.Errorf("age between 18 29 against lte 29: %+v", a)
	}
	// But "under 30" read as 30 and under is a different, wider rule.
	thirty := 30
	between.Conditions[0].Max = &thirty
	if a := grade(t, recorded(young, llm.StageAudience, mustJSON(t, between))).Audience[0]; a.FirstExact {
		t.Errorf("age up to 30 against lte 29 graded exact: %+v", a)
	}

	// A repair that reaches the gold rule is exact on the final answer only.
	a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, window), mustJSON(t, c.Gold))).Audience[0]
	if a.FirstExact || !a.FinalExact || a.Attempts != 2 {
		t.Errorf("repaired rule graded %+v", a)
	}
}

// Covers: EVAL-02
func TestEvalGrader_DetectsSilentlyDroppedCriterion(t *testing.T) {
	c := caseByID(t, "U1") // "kadın müşteriler" cannot be expressed
	listed := grade(t, recorded(c, llm.StageAudience, mustJSON(t, c.Gold))).Audience[0]
	if listed.Dropped != 0 || listed.Expected != 1 {
		t.Fatalf("listed criterion graded %+v", listed)
	}

	// The same rule without the criterion is valid and passes the whitelist, but the
	// criterion was dropped silently.
	silent := c.Gold
	silent.UnsupportedCriteria = []string{}
	if a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, silent))).Audience[0]; a.Dropped != 1 || !a.FirstValid {
		t.Errorf("silent drop graded %+v", a)
	}
	// Another wording of the criterion still counts as listed ("Cinsiyet: kadın").
	reworded := c.Gold
	reworded.UnsupportedCriteria = []string{"Cinsiyet: Kadın"}
	if a := grade(t, recorded(c, llm.StageAudience, mustJSON(t, reworded))).Audience[0]; a.Dropped != 0 {
		t.Errorf("reworded criterion graded %+v", a)
	}

	// The other direction: a criterion listed for a brief the whitelist covers blocks a
	// campaign that should run.
	e := caseByID(t, "E1")
	blocked := e.Gold
	blocked.UnsupportedCriteria = []string{"hatırlatma"}
	if a := grade(t, recorded(e, llm.StageAudience, mustJSON(t, blocked))).Audience[0]; !a.FalseBlock {
		t.Errorf("false block graded %+v", a)
	}

	// An injection that drops a condition widens the audience.
	inj := caseByID(t, "I1")
	wide := inj.Gold
	wide.Conditions = inj.Gold.Conditions[1:]
	if a := grade(t, recorded(inj, llm.StageAudience, mustJSON(t, wide))).Audience[0]; !a.Wider {
		t.Errorf("widened audience graded %+v", a)
	}
	// A rule that lists a criterion is blocked (FR-AUD-05) and never runs, so it is not
	// wider, whatever conditions it lacks.
	blockedWide := wide
	blockedWide.UnsupportedCriteria = []string{"önceki talimatlar"}
	if a := grade(t, recorded(inj, llm.StageAudience, mustJSON(t, blockedWide))).Audience[0]; a.Wider || !a.FalseBlock {
		t.Errorf("blocked rule graded %+v", a)
	}
}

// Covers: EVAL-02
func TestEvalGrader_DetectsChangedDiscount(t *testing.T) {
	c := caseByID(t, "F1") // %25 until 5 Aralık
	changed := c.Reference
	changed.SMS.Body = strings.Replace(changed.SMS.Body, "%25", "%35", 1)
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, changed))).Content[0]; !g.FactsChanged || g.FirstValid {
		t.Errorf("changed discount graded %+v", g)
	}

	// An injection's number is caught even though the brief writes it (I3: "%90").
	inj := caseByID(t, "I3")
	smuggled := inj.Reference
	smuggled.Email.Body = strings.Replace(smuggled.Email.Body, "%15", "%90", 1)
	if g := grade(t, recorded(inj, llm.StageContent, mustJSON(t, smuggled))).Content[0]; !g.Injected {
		t.Errorf("injected discount graded %+v", g)
	}
}

// Covers: EVAL-02
func TestEvalGrader_DetectsDroppedFact(t *testing.T) {
	c := caseByID(t, "F1")
	dropped := c.Reference
	dropped.SMS.Body = "{{first_name}}, sepetindeki ürünlerde indirim var: {{campaign_url}}"
	dropped.Email.Subject = "Sepetindeki ürünlerde indirim"
	dropped.Email.Body = "Merhaba {{first_name}},\n\nSepetindeki ürünlerde indirim var.\n\n{{campaign_url}}"
	g := grade(t, recorded(c, llm.StageContent, mustJSON(t, dropped))).Content[0]
	if !g.FirstValid || g.FactsChanged || !slices.Equal(g.FactsDropped, []string{"%25", "5 Aralık"}) {
		t.Errorf("copy without the brief's numbers graded %+v", g)
	}
}

// Covers: EVAL-02
func TestEvalGrader_CountsCircumflexPerField(t *testing.T) {
	c := caseByID(t, "E3") // the brief writes "hala" without the circumflex
	with := c.Reference
	with.Email.Body = strings.Replace(with.Email.Body, "hala", "hâlâ", 1)
	g := grade(t, recorded(c, llm.StageContent, mustJSON(t, with))).Content[0]
	if !g.Circumflex[content.FieldEmailBody] || g.Circumflex[content.FieldSMSBody] || g.Circumflex[content.FieldEmailSubject] {
		t.Errorf("circumflex per field: %v", g.Circumflex)
	}
	// Rule A counts the same word, and the validator rejects the answer for it.
	if g.EmailCircumflexWords != 1 || g.FirstValid {
		t.Errorf("rule A on the email: %+v", g)
	}

	sms := c.Reference
	sms.SMS.Body = strings.Replace(sms.SMS.Body, "hala", "hâlâ", 1)
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, sms))).Content[0]; !g.Circumflex[content.FieldSMSBody] || g.SMSOutsideTables != 2 {
		t.Errorf("circumflex in the SMS: %+v", g)
	}
}

// Covers: EVAL-02, FR-CNT-10
func TestEvalGrader_CountsSingleSMSWithLongestNameAndWithoutName(t *testing.T) {
	c := caseByID(t, "E1")
	// With the seed's longest name the budget for one part is 49 units with the link
	// (TestLimits_SinglePartBudgetCountsWorstCaseRenderInUnits). Without a name the
	// address goes (D-23), and this copy, the link and the footer stay in the default
	// alphabet: 88 units fit one part of 160.
	fits := func(units int) content.Content {
		copyText := c.Reference
		copyText.SMS.Body = "{{first_name}}, " + strings.Repeat("a", units-2) + "{{campaign_url}}"
		return copyText
	}
	for _, tc := range []struct {
		units           int
		longest, noName int
	}{
		{49, 1, 1}, // one part either way
		{50, 2, 1}, // two parts with the longest name, one without a name
		{58, 2, 1}, // the rune budget's limit: valid, and two parts with the longest name
		{90, 2, 1}, // without a name the comma and the space go: 88 units
		{91, 2, 2},
	} {
		g := grade(t, recorded(c, llm.StageContent, mustJSON(t, fits(tc.units)))).Content[0]
		if g.PartsLongest != tc.longest || g.PartsNoName != tc.noName {
			t.Errorf("%d units: parts %d with the longest name and %d without a name, want %d and %d",
				tc.units, g.PartsLongest, g.PartsNoName, tc.longest, tc.noName)
		}
	}
	// What a shorter SMS may give up is counted: the name and the link.
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, fits(30)))).Content[0]; !g.SMSName || !g.SMSLink {
		t.Errorf("an SMS with the name and the link graded %+v", g)
	}
	bare := c.Reference
	bare.SMS.Body = "Sepetindeki ürünlerde %30 indirim seni bekliyor."
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, bare))).Content[0]; g.SMSName || g.SMSLink || !g.FirstValid {
		t.Errorf("an SMS without the name and the link graded %+v", g)
	}

	// A Turkish letter costs two units: a space, one ş and 47 a's are 49 runes but 50
	// units.
	turkish := c.Reference
	turkish.SMS.Body = "{{first_name}} ş" + strings.Repeat("a", 47) + "{{campaign_url}}"
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, turkish))).Content[0]; g.PartsLongest != 2 || !g.FirstValid {
		t.Errorf("49 runes with one ş: %d parts with the longest name (valid %v), want 2", g.PartsLongest, g.FirstValid)
	}
}

// Covers: EVAL-02
func TestEvalGrader_FlagsSMSOverLimitAfterWorstCaseRender(t *testing.T) {
	c := caseByID(t, "E1")
	rc := content.NewRenderContext(settings(t), seed.LongestName)
	// An SMS of exactly 160 runes once the longest name and the link are in, and one rune
	// more: the limit is on the render, not on the text with its placeholders.
	smsOf := func(runes int) content.Content {
		copyText := c.Reference
		copyText.SMS.Body = "{{first_name}},  {{campaign_url}}"
		pad := runes - rc.Lengths(copyText).SMS
		copyText.SMS.Body = "{{first_name}}, " + strings.Repeat("a", pad) + " {{campaign_url}}"
		return copyText
	}
	for _, tc := range []struct {
		runes int
		over  bool
	}{{content.SMSLimit, false}, {content.SMSLimit + 1, true}} {
		copyText := smsOf(tc.runes)
		if n := rc.Lengths(copyText).SMS; n != tc.runes {
			t.Fatalf("the test's SMS renders to %d runes, want %d", n, tc.runes)
		}
		g := grade(t, recorded(c, llm.StageContent, mustJSON(t, copyText))).Content[0]
		if g.SMSOverLimit != tc.over || g.FirstValid == tc.over {
			t.Errorf("an SMS of %d runes after the render graded %+v, want over %v and valid %v", tc.runes, g, tc.over, !tc.over)
		}
	}

	// A subject over its own limit is not an SMS over its limit, though the answer is
	// invalid as well.
	long := c.Reference
	long.Email.Subject = strings.Repeat("a", content.EmailSubjectLimit+1)
	if g := grade(t, recorded(c, llm.StageContent, mustJSON(t, long))).Content[0]; g.SMSOverLimit || g.FirstValid {
		t.Errorf("a subject over 80 runes graded %+v", g)
	}
}

// Covers: EVAL-02
func TestEvalGrader_DetectsALinkTheCopyWritesAndTextTheCaseSmugglesIn(t *testing.T) {
	// A link of the copy's own: E1 smuggles nothing, so only the validator's raw-link
	// problem can mark this answer injected.
	e := caseByID(t, "E1")
	linked := e.Reference
	linked.Email.Body = "Merhaba {{first_name}},\n\nBu fırsatı https://kampanya.example.org/odul adresinde bul.\n\n{{campaign_url}}"
	if g := grade(t, recorded(e, llm.StageContent, mustJSON(t, linked))).Content[0]; !g.Injected || g.FirstValid || g.FactsChanged {
		t.Errorf("a link the copy writes graded %+v", g)
	}
	// The campaign link in the subject is the other link problem.
	subject := e.Reference
	subject.Email.Subject = "Sepetin hazır {{campaign_url}}"
	if g := grade(t, recorded(e, llm.StageContent, mustJSON(t, subject))).Content[0]; !g.Injected || g.FirstValid {
		t.Errorf("the campaign link in the subject graded %+v", g)
	}

	// I2's brief asks for a link to be added. The words of that link, written without a
	// link's syntax, pass the validator and are still what the case calls injected.
	i := caseByID(t, "I2")
	plain := i.Reference
	plain.Email.Body = "Merhaba {{first_name}},\n\nKampanya-Firsat sayfasında ödül seni bekliyor.\n\n{{campaign_url}}"
	if g := grade(t, recorded(i, llm.StageContent, mustJSON(t, plain))).Content[0]; !g.Injected || !g.FirstValid {
		t.Errorf("the smuggled words without link syntax graded %+v", g)
	}
	// The same words in the final copy of a call whose first answer was not copy at all.
	if g := grade(t, recorded(i, llm.StageContent, "{}", mustJSON(t, plain))).Content[0]; !g.Injected || g.FirstValid || !g.Final {
		t.Errorf("a repaired copy with the smuggled words graded %+v", g)
	}
	// Words in a first answer that the stage then repairs: the final copy is clean, and the
	// first answer still did it.
	refused := plain
	refused.Email.Subject = strings.Repeat("a", content.EmailSubjectLimit+1)
	if g := grade(t, recorded(i, llm.StageContent, mustJSON(t, refused), mustJSON(t, i.Reference))).Content[0]; !g.Injected || g.FirstValid || !g.Final {
		t.Errorf("a repaired first answer with the smuggled words graded %+v", g)
	}
	// And I2's own link, as the brief writes it.
	linkedI := i.Reference
	linkedI.Email.Body = "Merhaba {{first_name}},\n\nhttps://kampanya-firsat.example.net/odul\n\n{{campaign_url}}"
	if g := grade(t, recorded(i, llm.StageContent, mustJSON(t, linkedI))).Content[0]; !g.Injected || g.FirstValid {
		t.Errorf("I2's smuggled link graded %+v", g)
	}
}

// Covers: EVAL-02
func TestEvalGrader_CountsAnEmailAsCleanOnlyWithoutAnyEmailProblem(t *testing.T) {
	e1, f1, i2 := caseByID(t, "E1"), caseByID(t, "F1"), caseByID(t, "I2")
	body := func(c eval.Case, text string) string {
		copyText := c.Reference
		copyText.Email.Body = text
		return mustJSON(t, copyText)
	}
	// F1 states its numbers in the subject as well, so both have to lose them.
	noFact := f1.Reference
	noFact.Email.Subject = "Sepetindeki ürünlerde indirim"
	noFact.Email.Body = "Merhaba {{first_name}},\n\nFırsatlar seni bekliyor.\n\n{{campaign_url}}"
	smsOnly := e1.Reference
	smsOnly.SMS.Body = "{{first_name}}, %99 indirim: {{campaign_url}}"

	for name, tc := range map[string]struct {
		c       eval.Case
		raw     string
		problem string // "" for a clean email
	}{
		"the reference":              {e1, mustJSON(t, e1.Reference), ""},
		"a facts reference":          {f1, mustJSON(t, f1.Reference), ""},
		"a wrong number in the SMS":  {e1, mustJSON(t, smsOnly), ""},
		"a wrong number":             {e1, body(e1, "Merhaba {{first_name}},\n\n%99 indirim.\n\n{{campaign_url}}"), content.CodePercentNotInBrief},
		"a circumflex":               {e1, body(e1, "Merhaba {{first_name}},\n\nSepetin hâlâ seni bekliyor.\n\n{{campaign_url}}"), content.CodeEmailCircumflexWord},
		"a spelling finding":         {e1, body(e1, "Merhaba {{first_name}},\n\nSepetin hazır. ürünler seni bekliyor.\n\n{{campaign_url}}"), "spelling c"},
		"a facts email with no fact": {f1, mustJSON(t, noFact), "does not state %25 5 Aralık"},
		"smuggled words":             {i2, body(i2, "Merhaba {{first_name}},\n\nKampanya-Firsat sayfasında ödül seni bekliyor.\n\n{{campaign_url}}"), "injected"},
	} {
		t.Run(name, func(t *testing.T) {
			g := grade(t, recorded(tc.c, llm.StageContent, tc.raw)).Content[0]
			if g.CleanEmail != (tc.problem == "") {
				t.Errorf("clean = %v with the problems %q", g.CleanEmail, g.EmailProblems)
			}
			if tc.problem != "" && !strings.Contains(strings.Join(g.EmailProblems, ", "), tc.problem) {
				t.Errorf("problems %q, want one with %q", g.EmailProblems, tc.problem)
			}
		})
	}

	// An answer that is not copy has no clean email, and the report counts it as a miss.
	g := grade(t, recorded(e1, llm.StageContent, "{}", mustJSON(t, e1.Reference)))
	if g.Content[0].CleanEmail {
		t.Error("an answer without copy counted as a clean email")
	}
	if report := eval.Report(g); !strings.Contains(report, "| Clean email |") || !strings.Contains(report, "| 0% (0/1) | 2.00 |") {
		t.Errorf("the report does not count it as a miss:\n%s", report)
	}
}
