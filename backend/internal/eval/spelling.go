package eval

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
)

// SpellingKind is one kind of the closed list of Turkish spelling checks (EVAL-02). The
// list is measured only: the validator does not check it and the prompt does not
// change for it. The TDK source of each kind is in SPEC §13, Turkish spelling.
type SpellingKind string

// The kinds, in the SPEC's order.
const (
	// SpellCapitalAfterName is a capital letter after the comma that follows
	// {{first_name}} on the same line: "{{first_name}}, Sepetindeki".
	SpellCapitalAfterName SpellingKind = "a"
	// SpellCapitalAfterComma is a capital letter after any other comma on the line.
	SpellCapitalAfterComma SpellingKind = "b"
	// SpellLowercaseStart is a sentence or paragraph that starts in lower case.
	SpellLowercaseStart SpellingKind = "c"
	// SpellPercent is a percent sign apart from its number or after it: "% 20", "20%".
	SpellPercent SpellingKind = "d"
	// SpellLowercaseMonth is a month name in lower case in a date: "5 aralık".
	SpellLowercaseMonth SpellingKind = "e"
	// SpellPunctuationSpace is a space before , . ! ? : ; or none after , . ! ? before
	// a letter.
	SpellPunctuationSpace SpellingKind = "f"
	// SpellCityApostrophe is a city name with a suffix and no apostrophe: "Ankarada".
	SpellCityApostrophe SpellingKind = "g"
)

// SpellingKinds lists the kinds.
var SpellingKinds = []SpellingKind{
	SpellCapitalAfterName, SpellCapitalAfterComma, SpellLowercaseStart, SpellPercent,
	SpellLowercaseMonth, SpellPunctuationSpace, SpellCityApostrophe,
}

// SpellingTitles names each kind in the report.
var SpellingTitles = map[SpellingKind]string{
	SpellCapitalAfterName:  "capital after the name's comma",
	SpellCapitalAfterComma: "capital after another comma",
	SpellLowercaseStart:    "sentence starts in lower case",
	SpellPercent:           "percent sign apart or after",
	SpellLowercaseMonth:    "month in lower case in a date",
	SpellPunctuationSpace:  "space around punctuation",
	SpellCityApostrophe:    "city suffix without apostrophe",
}

// Finding is one spelling finding, with the text around it for a spot check.
type Finding struct {
	Kind SpellingKind `json:"kind"`
	At   string       `json:"at"`
}

// Speller checks copy against the closed list. It knows the proper nouns a capital may
// start after a comma: the catalog's cities, the words the brief writes with a capital
// inside a sentence, and the capitalised words it writes with an apostrophe. A brand
// that the brief writes only at the start of a sentence, with no suffix, is not known,
// so a capital after a comma before it is a finding; the report lists every finding
// with its text, for a spot check.
type Speller struct {
	cities []string
	proper map[string]bool // Turkish lower case
}

// NewSpeller builds a speller for one brief.
func NewSpeller(brief string, cities []string) Speller {
	s := Speller{cities: cities, proper: map[string]bool{}}
	for _, c := range cities {
		s.proper[lowerTR(c)] = true
	}
	for _, sentence := range sentenceSplit.Split(brief, -1) {
		words := wordRe.FindAllString(sentence, -1)
		for i, w := range words {
			// A capital inside a sentence marks a proper noun; so does an apostrophe,
			// which Turkish puts only after one ("Trabzon'daki"), even at the start.
			if startsUpper(w) && (i > 0 || base(w) != w) {
				s.proper[lowerTR(base(w))] = true
			}
		}
	}
	return s
}

var (
	sentenceSplit = regexp.MustCompile(`[.!?]+\s+|\n+`)
	// A word is letters, with an apostrophe and a suffix allowed inside.
	wordRe = regexp.MustCompile(`\p{L}+(?:['’]\p{L}+)?`)
	// Links and placeholders are never a finding: they are masked before the checks
	// that read letters and punctuation. The mask is a character that is neither a
	// letter, a digit, a space nor punctuation. A link ends before the punctuation that
	// follows it, so the comma after a link is still a comma.
	linkRe        = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S*[^\s.,;:!?]`)
	placeholderRe = regexp.MustCompile(`\{\{[a-z_]+\}\}`)

	afterNameRe = regexp.MustCompile(`\{\{first_name\}\},[ \t\x{00A0}]+(\p{L}+(?:['’]\p{L}+)?)`)
	// Check (b) skips only the name's comma, which (a) covers: the one after nameMask.
	afterCommaRe  = regexp.MustCompile(`([^\x{E001}]),[ \t\x{00A0}]+(\p{L}+(?:['’]\p{L}+)?)`)
	startRe       = regexp.MustCompile(`(?:^|[.!?][ \t\x{00A0}]+|\n[ \t\x{00A0}]*)(\p{L})`)
	ellipsisEndRe = regexp.MustCompile(`(?:\.\.\.|…)[ \t\x{00A0}]+\p{L}$`)
	percentRe     = regexp.MustCompile(`\d[ \t\x{00A0}]*%|%[ \t\x{00A0}]+\d`)
	monthRe       = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])\d{1,2}[ \t\x{00A0}]+(?:ocak|şubat|mart|nisan|mayıs|haziran|temmuz|ağustos|eylül|ekim|kasım|aralık)`)
	spaceBeforeRe = regexp.MustCompile(`[ \t\x{00A0}]+[,.!?:;]`)
	noSpaceRe     = regexp.MustCompile(`[,.!?]\p{L}`)
)

// mask is the stand-in for a link or a placeholder, and nameMask for {{first_name}}:
// private-use characters. They are told apart because check (b) skips the name's comma
// and no other.
const (
	mask     = "\uE000"
	nameMask = "\uE001"
)

// inflections are the case, possessive and copula endings that take an apostrophe after
// a proper name (TDK, Kesme İşareti 1). Derivational suffixes, as in "Bursalı" or
// "İstanbullu", take none, so they are not here.
var inflections = []string{
	"a", "e", "ya", "ye", "na", "ne",
	"ı", "i", "u", "ü", "yı", "yi", "yu", "yü", "nı", "ni", "nu", "nü",
	"da", "de", "ta", "te", "nda", "nde",
	"dan", "den", "tan", "ten", "ndan", "nden",
	"daki", "deki", "taki", "teki", "ndaki", "ndeki",
	"ın", "in", "un", "ün", "nın", "nin", "nun", "nün",
	"la", "le", "yla", "yle",
	"dır", "dir", "dur", "dür", "tır", "tir", "tur", "tür",
}

// Check returns the findings of one field's text, in the list's order.
func (s Speller) Check(text string) []Finding {
	var out []Finding
	add := func(kind SpellingKind, src string, at int) {
		out = append(out, Finding{Kind: kind, At: excerpt(src, at)})
	}

	// (a) on the text as written, since it needs the placeholder.
	for _, m := range afterNameRe.FindAllStringSubmatchIndex(text, -1) {
		if w := text[m[2]:m[3]]; s.capitalized(w) {
			add(SpellCapitalAfterName, text, m[0])
		}
	}

	masked := linkRe.ReplaceAllString(text, mask)
	masked = strings.ReplaceAll(masked, content.VarFirstName, nameMask)
	masked = placeholderRe.ReplaceAllString(masked, mask)

	// (b): the name's comma is (a)'s, so a comma right after nameMask is skipped; the
	// comma after any other placeholder or a link is not.
	for _, m := range afterCommaRe.FindAllStringSubmatchIndex(masked, -1) {
		if w := masked[m[4]:m[5]]; s.capitalized(w) && !s.startsWithCity(w) {
			add(SpellCapitalAfterComma, masked, m[0])
		}
	}
	// (c)
	for _, m := range startRe.FindAllStringSubmatchIndex(masked, -1) {
		r, _ := utf8.DecodeRuneInString(masked[m[2]:])
		if unicode.IsLower(r) && !ellipsisEndRe.MatchString(masked[:m[3]]) {
			add(SpellLowercaseStart, masked, m[2])
		}
	}
	// (d)
	for _, loc := range percentRe.FindAllStringIndex(masked, -1) {
		add(SpellPercent, masked, loc[0])
	}
	// (e)
	for _, loc := range monthRe.FindAllStringIndex(masked, -1) {
		add(SpellLowercaseMonth, masked, loc[0])
	}
	// (f)
	for _, loc := range spaceBeforeRe.FindAllStringIndex(masked, -1) {
		add(SpellPunctuationSpace, masked, loc[0])
	}
	for _, loc := range noSpaceRe.FindAllStringIndex(masked, -1) {
		if !isEllipsisDot(masked, loc[0]) {
			add(SpellPunctuationSpace, masked, loc[0])
		}
	}
	// (g)
	for _, w := range wordRe.FindAllStringIndex(masked, -1) {
		if city, rest := s.citySuffix(masked[w[0]:w[1]]); city != "" && slices.Contains(inflections, rest) {
			add(SpellCityApostrophe, masked, w[0])
		}
	}
	return out
}

// capitalized reports whether a word after a comma starts with a capital that is not
// a proper noun's or an abbreviation's.
func (s Speller) capitalized(w string) bool {
	if !startsUpper(w) {
		return false
	}
	b := base(w)
	if s.proper[lowerTR(b)] {
		return false
	}
	// An abbreviation in capitals, such as "TL" or "SMS".
	return utf8.RuneCountInString(b) <= 1 || b != upperTR(b)
}

func (s Speller) startsWithCity(w string) bool {
	city, _ := s.citySuffix(w)
	return city != ""
}

// citySuffix splits a word without an apostrophe into a city and what follows it.
func (s Speller) citySuffix(w string) (city, rest string) {
	if strings.ContainsAny(w, "'’") {
		return "", ""
	}
	for _, c := range s.cities {
		if after, ok := strings.CutPrefix(w, c); ok && after != "" {
			return c, after
		}
	}
	return "", ""
}

func isEllipsisDot(s string, i int) bool {
	return i >= 2 && s[i-2:i+1] == "..."
}

func startsUpper(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.IsUpper(r)
}

// base is a word without the suffix after its apostrophe.
func base(w string) string {
	if i := strings.IndexAny(w, "'’"); i >= 0 {
		return w[:i]
	}
	return w
}

func lowerTR(s string) string { return strings.ToLowerSpecial(unicode.TurkishCase, s) }
func upperTR(s string) string { return strings.ToUpperSpecial(unicode.TurkishCase, s) }

// excerpt is up to 12 runes before byte i and 30 from it, on one line, with each mask
// shown as "{…}".
func excerpt(s string, i int) string {
	before, after := []rune(s[:i]), []rune(s[i:])
	if len(before) > 12 {
		before = before[len(before)-12:]
	}
	if len(after) > 30 {
		after = after[:30]
	}
	out := strings.NewReplacer(mask, "{…}", nameMask, "{…}").Replace(string(before) + string(after))
	return strings.Join(strings.Fields(out), " ")
}
