package content

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Facts are the numbers a text states that the copy may not invent (FR-CNT-07, A-14):
// percentages, money amounts and dates, each in a normal form, so "%30", "30%" and
// "yüzde 30" are the same fact. Other numbers, such as "2 gün", are not checked.
type Facts struct {
	percents []string // decimal form: "30", "12.5"
	amounts  []int64  // kuruş
	dates    []date
}

type date struct {
	day, month, year int // year 0: not given
}

// The patterns read the text as factText leaves it: lower case, with one plain space
// wherever the text had any run of whitespace.
var (
	percentRe = regexp.MustCompile(`% ?(\d+(?:[.,]\d+)?)|(\d+(?:[.,]\d+)?) ?%|y[üu]zde ?(\d+(?:[.,]\d+)?)`)
	// An amount is written the Turkish way: "." between thousands, "," before kuruş.
	amountRe = regexp.MustCompile(`₺ ?(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?|(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))? ?(?:tl|try|₺|lira)`)
	// A month written out may carry a suffix ("5 aralık'a kadar"). It is matched on the
	// text without Turkish letters, so "5 Aralik" counts as well.
	monthDateRe = regexp.MustCompile(`\b(\d{1,2}) ?(ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)`)
	// A two-digit year means 20xx.
	numericDateRe = regexp.MustCompile(`\b(\d{1,2})[./](\d{1,2})[./](\d{4}|\d{2})\b`)
)

var (
	months      = []string{"ocak", "şubat", "mart", "nisan", "mayıs", "haziran", "temmuz", "ağustos", "eylül", "ekim", "kasım", "aralık"}
	asciiMonths = []string{"ocak", "subat", "mart", "nisan", "mayis", "haziran", "temmuz", "agustos", "eylul", "ekim", "kasim", "aralik"}
	// asciiTurkish writes the Turkish letters without their marks, for the month names.
	asciiTurkish = strings.NewReplacer("ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u", "â", "a", "î", "i", "û", "u")
)

// factText is how a text is read for its facts, the brief and the copy alike. It is
// only compared, never saved or sent (the user's rule, 2026-11-29): NFKC turns forms
// such as the fullwidth ％ into the plain ones, format characters such as a zero-width
// space or a soft hyphen are dropped, any run of whitespace, a no-break space pasted
// into the brief included, becomes one space, and the text is lower-cased the Turkish
// way. So "%  35", "% 35" with a no-break space and "%35" with a zero-width space are
// all the fact 35 (FR-CNT-07).
func factText(text string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKC.String(text) {
		switch {
		case unicode.Is(unicode.Cf, r):
			continue
		case unicode.IsSpace(r):
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return strings.ToLowerSpecial(unicode.TurkishCase, b.String())
}

// ExtractFacts finds the facts a text states.
func ExtractFacts(text string) Facts {
	text = factText(text)
	var f Facts
	for _, m := range percentRe.FindAllStringSubmatch(text, -1) {
		f.percents = append(f.percents, decimal(first(m[1:])))
	}
	for _, m := range amountRe.FindAllStringSubmatch(text, -1) {
		whole, frac := m[1], m[2]
		if whole == "" {
			whole, frac = m[3], m[4]
		}
		f.amounts = append(f.amounts, kurus(whole, frac))
	}
	for _, m := range monthDateRe.FindAllStringSubmatch(asciiTurkish.Replace(text), -1) {
		f.dates = append(f.dates, date{day: atoi(m[1]), month: slices.Index(asciiMonths, m[2]) + 1})
	}
	for _, m := range numericDateRe.FindAllStringSubmatch(text, -1) {
		year := atoi(m[3])
		if len(m[3]) == 2 {
			year += 2000
		}
		f.dates = append(f.dates, date{day: atoi(m[1]), month: atoi(m[2]), year: year})
	}
	return f
}

// Percent, Amount and Date return the first fact of each kind, written so that it reads
// back as the same fact ("%30", "100 TL", "5 Aralık"), or "" when there is none. The
// demo LLM uses them to quote the brief.
func (f Facts) Percent() string {
	if len(f.percents) == 0 {
		return ""
	}
	return "%" + strings.ReplaceAll(f.percents[0], ".", ",")
}

// Amount is the first money amount.
func (f Facts) Amount() string {
	if len(f.amounts) == 0 {
		return ""
	}
	return formatKurus(f.amounts[0])
}

// Date is the first date.
func (f Facts) Date() string {
	if len(f.dates) == 0 {
		return ""
	}
	return f.dates[0].String()
}

// Absent returns the facts of f that other does not state, written as Percent, Amount
// and Date write them. The eval reads it to see whether the copy kept the brief's
// numbers (EVAL-02).
func (f Facts) Absent(other Facts) []string {
	var out []string
	for _, p := range f.percents {
		if !slices.Contains(other.percents, p) {
			out = append(out, "%"+strings.ReplaceAll(p, ".", ","))
		}
	}
	for _, a := range f.amounts {
		if !slices.Contains(other.amounts, a) {
			out = append(out, formatKurus(a))
		}
	}
	for _, d := range f.dates {
		if !slices.ContainsFunc(other.dates, d.matches) {
			out = append(out, d.String())
		}
	}
	return out
}

// otherDigit is a decimal digit outside 0-9 that NFKC leaves as it is, such as the
// Arabic-Indic ٣. The patterns read only 0-9, so a number in such digits could not be
// checked; the copy may not use them.
func otherDigit(r rune) bool { return r > unicode.MaxASCII && unicode.IsDigit(r) }

// checkFacts reports every fact of the copy that the brief does not state.
func checkFacts(c Content, brief Facts) []Problem {
	var out []Problem
	for _, field := range Fields {
		if strings.ContainsFunc(factText(c.Text(field)), otherDigit) {
			out = append(out, Problem{field, CodeOtherDigit, "0-9 dışında rakam var; sayıları 0-9 rakamlarıyla yazın"})
		}
		got := ExtractFacts(c.Text(field))
		for _, p := range got.percents {
			if !slices.Contains(brief.percents, p) {
				out = append(out, Problem{field, CodePercentNotInBrief, "brief'te olmayan bir oran var: %" + strings.ReplaceAll(p, ".", ",") + "; yalnızca brief'teki oranları kullanın"})
			}
		}
		for _, a := range got.amounts {
			if !slices.Contains(brief.amounts, a) {
				out = append(out, Problem{field, CodeAmountNotInBrief, "brief'te olmayan bir tutar var: " + formatKurus(a) + "; yalnızca brief'teki tutarları kullanın"})
			}
		}
		for _, d := range got.dates {
			if !slices.ContainsFunc(brief.dates, d.matches) {
				out = append(out, Problem{field, CodeDateNotInBrief, "brief'te olmayan bir tarih var: " + d.String() + "; yalnızca brief'teki tarihleri kullanın"})
			}
		}
	}
	return out
}

// matches reports whether two dates are the same day; a missing year matches any.
func (d date) matches(o date) bool {
	return d.day == o.day && d.month == o.month && (d.year == 0 || o.year == 0 || d.year == o.year)
}

func (d date) String() string {
	if d.year == 0 && d.month >= 1 && d.month <= 12 {
		name := []rune(months[d.month-1])
		return strconv.Itoa(d.day) + " " + strings.ToUpperSpecial(unicode.TurkishCase, string(name[:1])) + string(name[1:])
	}
	return pad2(d.day) + "." + pad2(d.month) + "." + strconv.Itoa(d.year)
}

func first(groups []string) string {
	for _, g := range groups {
		if g != "" {
			return g
		}
	}
	return ""
}

// decimal writes a number without trailing zeros, "30,0" as "30".
func decimal(s string) string {
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil {
		return s
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func kurus(whole, frac string) int64 {
	n, _ := strconv.ParseInt(strings.ReplaceAll(whole, ".", ""), 10, 64)
	f := 0
	if frac != "" {
		f = atoi(frac)
		if len(frac) == 1 {
			f *= 10
		}
	}
	return n*100 + int64(f)
}

func formatKurus(k int64) string {
	s := strconv.FormatInt(k/100, 10) + " TL"
	if k%100 != 0 {
		s = strconv.FormatInt(k/100, 10) + "," + pad2(int(k%100)) + " TL"
	}
	return s
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
