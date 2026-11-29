package content

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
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

var (
	percentRe = regexp.MustCompile(`%\s?(\d+(?:[.,]\d+)?)|(\d+(?:[.,]\d+)?)\s?%|yüzde\s+(\d+(?:[.,]\d+)?)`)
	// An amount is written the Turkish way: "." between thousands, "," before kuruş.
	amountRe = regexp.MustCompile(`₺\s?(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?|(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?\s?(?:tl|try|₺|lira)`)
	// A month written out may carry a suffix ("5 aralık'a kadar").
	monthDateRe   = regexp.MustCompile(`\b(\d{1,2})\s+(ocak|şubat|mart|nisan|mayıs|haziran|temmuz|ağustos|eylül|ekim|kasım|aralık)`)
	numericDateRe = regexp.MustCompile(`\b(\d{1,2})[./](\d{1,2})[./](\d{4})\b`)
)

var months = []string{"ocak", "şubat", "mart", "nisan", "mayıs", "haziran", "temmuz", "ağustos", "eylül", "ekim", "kasım", "aralık"}

// ExtractFacts finds the facts a text states.
func ExtractFacts(text string) Facts {
	text = strings.ToLowerSpecial(unicode.TurkishCase, text)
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
	for _, m := range monthDateRe.FindAllStringSubmatch(text, -1) {
		f.dates = append(f.dates, date{day: atoi(m[1]), month: slices.Index(months, m[2]) + 1})
	}
	for _, m := range numericDateRe.FindAllStringSubmatch(text, -1) {
		f.dates = append(f.dates, date{day: atoi(m[1]), month: atoi(m[2]), year: atoi(m[3])})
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

// checkFacts reports every fact of the copy that the brief does not state.
func checkFacts(c Content, brief Facts) []Problem {
	var out []Problem
	for _, field := range Fields {
		got := ExtractFacts(c.Text(field))
		for _, p := range got.percents {
			if !slices.Contains(brief.percents, p) {
				out = append(out, Problem{field, "brief'te olmayan bir oran var: %" + strings.ReplaceAll(p, ".", ",") + "; yalnızca brief'teki oranları kullanın"})
			}
		}
		for _, a := range got.amounts {
			if !slices.Contains(brief.amounts, a) {
				out = append(out, Problem{field, "brief'te olmayan bir tutar var: " + formatKurus(a) + "; yalnızca brief'teki tutarları kullanın"})
			}
		}
		for _, d := range got.dates {
			if !slices.ContainsFunc(brief.dates, d.matches) {
				out = append(out, Problem{field, "brief'te olmayan bir tarih var: " + d.String() + "; yalnızca brief'teki tarihleri kullanın"})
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
