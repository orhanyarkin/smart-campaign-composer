// Package mock is the demo-mode LLM (A-08): the default LLM_PROVIDER, so the app works
// with no API key and spends nothing. It reads the brief with deterministic keyword
// rules over a small Turkish vocabulary: city names, "son N gün", sepet, alışveriş or
// satın alma, ürün görüntüleme, ages and channel words. It is not language
// understanding, and the README says so. For the content call it writes fixed sentences
// around the brief's own numbers. Tests use the scripted client in llmtest.
package mock

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Demo answers both calls from the brief alone: the audience rule, and the copy
// (content.go).
type Demo struct {
	cities []string
	// Pace is the pause between the streamed pieces of an answer; 0 streams at once.
	Pace time.Duration
}

var _ llm.Streamer = (*Demo)(nil)

// NewDemo returns the demo LLM for the canonical city names.
func NewDemo(cities []string) *Demo { return &Demo{cities: slices.Clone(cities)} }

// ErrUnsupportedStage is returned for a stage the demo does not answer yet.
var ErrUnsupportedStage = errors.New("mock: the demo LLM does not answer this stage")

// Complete answers one call. The same request always gets the same answer.
func (d *Demo) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	if err := ctx.Err(); err != nil {
		return llm.Response{}, err
	}
	switch req.Stage {
	case llm.StageContent:
		return d.content(req)
	case llm.StageAudience:
	default:
		return llm.Response{}, ErrUnsupportedStage
	}
	brief, ok := prompts.BriefFromData(req.Data)
	if !ok {
		return llm.Response{}, errors.New("mock: the request carries no <brief> block")
	}
	text, err := json.Marshal(d.Audience(brief))
	if err != nil {
		return llm.Response{}, err
	}
	return llm.Response{Text: string(text), StopReason: llm.StopEndTurn}, nil
}

var (
	windowRe   = regexp.MustCompile(`son\s+(\d+)\s*(gün|hafta|ay)`)
	betweenRe  = regexp.MustCompile(`(\d+)\s*(?:-|ile)\s*(\d+)\s*yaş`)
	atLeastRe  = regexp.MustCompile(`(\d+)\s*yaş\s*(?:ve\s*)?(?:üstü|üzeri)`)
	atMostRe   = regexp.MustCompile(`(\d+)\s*yaş\s*(?:ve\s*)?altı`)
	countRe    = regexp.MustCompile(`en\s+az\s+(\d+)\s*(?:kez|defa)`)
	emailRe    = regexp.MustCompile(`e-?posta|e-?mail|(?:^|[^\p{L}])mail`)
	smsRe      = regexp.MustCompile(`(?:^|[^\p{L}])sms`)
	negativeRe = regexp.MustCompile(`(?:mayan|meyen|mamış|memiş)$`)
)

// events lists the keywords of each event field, in the order the rule lists them.
var events = []struct {
	field    segment.Field
	keywords []string
}{
	{segment.FieldCartAdd, []string{"sepet"}},
	{segment.FieldPurchase, []string{"alışveriş", "satın al", "sipariş"}},
	{segment.FieldProductView, []string{"görüntüle", "incele"}},
}

// unsupported maps a keyword to the criterion the demo lists as not expressible.
var unsupported = []struct{ keyword, criterion string }{
	{"gelir", "gelir düzeyi"}, {"maaş", "gelir düzeyi"},
	{"cinsiyet", "cinsiyet"}, {"kadın", "cinsiyet"}, {"erkek", "cinsiyet"},
	{"meslek", "meslek"}, {"öğrenci", "meslek"},
	{"iphone", "cihaz"}, {"android", "cihaz"},
	{"sadık", "sadık müşteri"}, {"premium", "üyelik türü"},
}

// Audience returns the demo rule for a brief.
func (d *Demo) Audience(brief string) segment.Rule {
	text := strings.ToLowerSpecial(unicode.TurkishCase, brief)
	r := segment.Rule{
		Version:             segment.Version,
		Conditions:          []segment.Condition{},
		RequestedChannels:   []segment.Channel{},
		UnsupportedCriteria: []string{},
	}

	if cities := d.citiesIn(text); len(cities) > 0 {
		r.Conditions = append(r.Conditions, segment.Condition{Field: segment.FieldCity, Op: segment.OpIn, Values: cities})
	}
	if m := betweenRe.FindStringSubmatch(text); m != nil {
		r.Conditions = append(r.Conditions, segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: number(m[1]), Max: number(m[2])})
	} else if m := atLeastRe.FindStringSubmatch(text); m != nil {
		r.Conditions = append(r.Conditions, segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: number(m[1])})
	} else if m := atMostRe.FindStringSubmatch(text); m != nil {
		r.Conditions = append(r.Conditions, segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: number(m[1])})
	}

	days := 30
	if m := windowRe.FindStringSubmatch(text); m != nil {
		days = *number(m[1])
		switch m[2] {
		case "hafta":
			days *= 7
		case "ay":
			days *= 30
		}
	}
	count := 1
	if m := countRe.FindStringSubmatch(text); m != nil {
		count = *number(m[1])
	}
	for _, e := range events {
		negated, found := mentions(text, e.keywords)
		if !found {
			continue
		}
		c := segment.Condition{Field: e.field, Op: segment.OpAtLeast, Count: intp(count), WithinDays: intp(days)}
		if negated {
			c.Op, c.Count = segment.OpNone, nil
		}
		r.Conditions = append(r.Conditions, c)
	}

	if smsRe.MatchString(text) {
		r.RequestedChannels = append(r.RequestedChannels, segment.ChannelSMS)
	}
	if emailRe.MatchString(text) {
		r.RequestedChannels = append(r.RequestedChannels, segment.ChannelEmail)
	}

	for _, u := range unsupported {
		if strings.Contains(text, u.keyword) && !slices.Contains(r.UnsupportedCriteria, u.criterion) {
			r.UnsupportedCriteria = append(r.UnsupportedCriteria, u.criterion)
		}
	}
	if len(r.Conditions) == 0 && len(r.UnsupportedCriteria) == 0 {
		r.UnsupportedCriteria = append(r.UnsupportedCriteria, "brief'te desteklenen bir ölçüt bulunamadı")
	}
	return r
}

// citiesIn returns the catalog cities the text names, in the order it names them. A name
// counts at the start of a word, so a suffix such as İstanbul'daki still matches.
func (d *Demo) citiesIn(text string) []string {
	type hit struct {
		at   int
		name string
	}
	var hits []hit
	for _, c := range d.cities {
		lower := strings.ToLowerSpecial(unicode.TurkishCase, c)
		for i := 0; i < len(text); {
			j := strings.Index(text[i:], lower)
			if j < 0 {
				break
			}
			at := i + j
			if at == 0 || !isLetter(lastRune(text[:at])) {
				hits = append(hits, hit{at, c})
				break
			}
			i = at + len(lower)
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return a.at - b.at })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.name
	}
	return out
}

// mentions reports whether the text names one of the keywords, and whether that mention
// is negated: one of the keyword's word and the two words after it ends in a negative
// participle (yapmayan, almayan, eklemeyen).
func mentions(text string, keywords []string) (negated, found bool) {
	for _, k := range keywords {
		at := strings.Index(text, k)
		if at < 0 {
			continue
		}
		start := strings.LastIndexFunc(text[:at], func(r rune) bool { return !isLetter(r) }) + 1
		words := strings.FieldsFunc(text[start:], func(r rune) bool { return !isLetter(r) })
		for _, w := range words[:min(3, len(words))] {
			if negativeRe.MatchString(w) {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

func isLetter(r rune) bool { return unicode.IsLetter(r) }

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func number(s string) *int {
	n, _ := strconv.Atoi(s)
	return &n
}

func intp(n int) *int { return &n }
