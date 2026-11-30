package content

import (
	"strconv"
)

// The limits (FR-CNT-03, A-11, A-38), in runes after a worst-case render, footer
// included. The SMS and subject limits come from CASE.
const (
	SMSLimit          = 160
	EmailSubjectLimit = 80
	EmailBodyLimit    = 2000
	// MinSMSBudget is the least SMS copy, without a link, that a generation may ask
	// for. Below it the generation stops before the LLM with sms_budget_too_small.
	MinSMSBudget = 30
	// MinSMSRoom is what the configuration must leave for the copy with the fallback
	// name and a link; startup fails below it (FR-CNT-14, §4.5).
	MinSMSRoom = 60
)

// RenderContext holds everything a worst-case render needs (FR-CNT-03). The content
// stream sends it with every attempt, so the live counters can count the same way
// before the copy is validated (FR-CNT-09). The names are already normalised.
type RenderContext struct {
	// LongestName is the audience's longest name; empty when the audience has none.
	LongestName string `json:"longest_name"`
	Fallback    string `json:"fallback"`
	// The links: before approval samples of the real length (SampleCode), after it the
	// campaign's own (NewRenderContextFor).
	SMSLink   string `json:"sms_link"`
	EmailLink string `json:"email_link"`
	// The footers as they are appended: the SMS one with its newline, the email one
	// with its blank line and a sample unsubscribe link.
	SMSFooter   string `json:"sms_footer"`
	EmailFooter string `json:"email_footer"`
}

// Settings are the configured values a render context comes from.
type Settings struct {
	Footer          Footer
	Fallback        string
	PublicBaseURL   string
	CampaignBaseURL string
}

// NewRenderContext builds the worst-case context for an audience whose longest first
// name is longestName (raw, as stored), with the sample code: before approval the
// campaign has none yet.
func NewRenderContext(s Settings, longestName string) RenderContext {
	return NewRenderContextFor(s, longestName, SampleCode)
}

// NewRenderContextFor builds it with the campaign's own code, which approval made: the
// links are then the ones that go out. The unsubscribe link keeps the sample token,
// since every recipient has their own.
func NewRenderContextFor(s Settings, longestName, code string) RenderContext {
	links := Links{SMS: ShortLink(s.PublicBaseURL, code), Email: CampaignURL(s.CampaignBaseURL, code, "email")}
	name := ""
	if longestName != "" {
		name = NormalizeName(longestName, s.Fallback)
	}
	return RenderContext{
		LongestName: name,
		Fallback:    s.Fallback,
		SMSLink:     links.SMS,
		EmailLink:   links.Email,
		SMSFooter:   s.Footer.AppendSMS(""),
		EmailFooter: s.Footer.AppendEmail("", UnsubscribeURL(s.PublicBaseURL, SampleToken)),
	}
}

// WorstName is the longer of the longest audience name and the fallback (FR-CNT-03).
func (rc RenderContext) WorstName() string {
	if runes(rc.LongestName) > runes(rc.Fallback) {
		return rc.LongestName
	}
	return rc.Fallback
}

// Render renders c as the recipient with the worst-case name gets it.
func (rc RenderContext) Render(c Content) Message {
	name := rc.WorstName()
	return Message{
		SMS:          Render(c.SMS.Body, name, rc.SMSLink) + rc.SMSFooter,
		EmailSubject: Render(c.Email.Subject, name, ""),
		EmailBody:    Render(c.Email.Body, name, rc.EmailLink) + rc.EmailFooter,
	}
}

// SMSBudget is how many runes of SMS copy fit beside one {{first_name}}, with and
// without {{campaign_url}} (§4.5). The prompt carries both numbers (FR-CNT-03).
type SMSBudget struct {
	WithLink    int `json:"with_link"`
	WithoutLink int `json:"without_link"`
}

// SMSBudget computes the budget of this context.
func (rc RenderContext) SMSBudget() SMSBudget {
	base := SMSLimit - runes(rc.SMSFooter) - runes(rc.WorstName())
	return SMSBudget{WithLink: base - runes(rc.SMSLink), WithoutLink: base}
}

// SinglePartBudget is how many units of SMS copy beside one {{first_name}} let the
// worst-case render go out as one SMS, with and without {{campaign_url}} (FR-CNT-03,
// the one-part prompt form). Units are counted as FR-CNT-10 counts: one Turkish GSM-7
// part holds 155, and ç, ğ, ı, İ, ş, Ğ, Ş and the extension characters count 2. Turkish
// copy nearly always needs one of those letters, so the budget assumes that table even
// when the name, the link and the footer would fit the default alphabet.
type SinglePartBudget struct {
	WithLink    int `json:"with_link"`
	WithoutLink int `json:"without_link"`
}

// SinglePartBudget computes the budget of this context. It is false when the name or
// the footer has a character outside both tables, since that SMS is UCS-2 whatever the
// copy says, or when nothing would be left for the copy.
func (rc RenderContext) SinglePartBudget() (SinglePartBudget, bool) {
	fixed, ok := septets(rc.WorstName()+rc.SMSFooter, turkishShift)
	link, linkOK := septets(rc.SMSLink, turkishShift)
	if !ok || !linkOK {
		return SinglePartBudget{}, false
	}
	without := turkishSingle - sum(fixed)
	b := SinglePartBudget{WithLink: without - sum(link), WithoutLink: without}
	return b, b.WithLink > 0
}

func sum(costs []int) int {
	total := 0
	for _, c := range costs {
		total += c
	}
	return total
}

// Budgets are the limits the content prompt gives for one audience (FR-CNT-03): how
// many runes of its own text each field may have beside one {{first_name}} and, in the
// bodies, one {{campaign_url}}, and what a further {{first_name}} costs.
type Budgets struct {
	SMS       SMSBudget
	Subject   int
	EmailBody int
	Name      int
}

// Budgets computes the prompt's limits from this context.
func (rc RenderContext) Budgets() Budgets {
	name := runes(rc.WorstName())
	return Budgets{
		SMS:       rc.SMSBudget(),
		Subject:   EmailSubjectLimit - name,
		EmailBody: EmailBodyLimit - runes(rc.EmailFooter) - name - runes(rc.EmailLink),
		Name:      name,
	}
}

// Lengths are the worst-case rune counts of a rendered message.
type Lengths struct {
	SMS          int `json:"sms"`
	EmailSubject int `json:"email_subject"`
	EmailBody    int `json:"email_body"`
}

// Lengths counts the worst-case render of c.
func (rc RenderContext) Lengths(c Content) Lengths {
	m := rc.Render(c)
	return Lengths{SMS: runes(m.SMS), EmailSubject: runes(m.EmailSubject), EmailBody: runes(m.EmailBody)}
}

// checkLimits reports every field whose worst-case render is over its limit.
func checkLimits(c Content, rc RenderContext) []Problem {
	n := rc.Lengths(c)
	var out []Problem
	over := func(field string, got, limit int, what string) {
		if got > limit {
			out = append(out, Problem{field, CodeTooLong, what + " " + strconv.Itoa(got) + " karakter; sınır " + strconv.Itoa(limit) +
				", " + strconv.Itoa(got-limit) + " karakter kısaltın"})
		}
	}
	over(FieldSMSBody, n.SMS, SMSLimit, "en uzun isim, bağlantı ve yasal metinle SMS")
	over(FieldEmailSubject, n.EmailSubject, EmailSubjectLimit, "en uzun isimle konu")
	over(FieldEmailBody, n.EmailBody, EmailBodyLimit, "en uzun isim, bağlantı ve yasal metinle e-posta")
	return out
}
