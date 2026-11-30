package eval_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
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
func TestEvalGrader_CountsSingleSMSWithLongestAndFallbackName(t *testing.T) {
	c := caseByID(t, "E1")
	// With the seed's longest name the budget for one part is 49 units with the link; the
	// fallback name leaves 63 (TestLimits_SinglePartBudgetCountsWorstCaseRenderInUnits).
	fits := func(units int) content.Content {
		copyText := c.Reference
		copyText.SMS.Body = "{{first_name}}" + strings.Repeat("a", units) + "{{campaign_url}}"
		return copyText
	}
	for _, tc := range []struct {
		units             int
		longest, fallback int
	}{
		{49, 1, 1}, // one part with either name
		{50, 2, 1}, // two parts with the longest name, one with the fallback
		{58, 2, 1}, // the rune budget's limit: valid, and two parts with the longest name
		{64, 2, 2},
	} {
		g := grade(t, recorded(c, llm.StageContent, mustJSON(t, fits(tc.units)))).Content[0]
		if g.PartsLongest != tc.longest || g.PartsFallback != tc.fallback {
			t.Errorf("%d units: parts %d with the longest name and %d with the fallback, want %d and %d",
				tc.units, g.PartsLongest, g.PartsFallback, tc.longest, tc.fallback)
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
