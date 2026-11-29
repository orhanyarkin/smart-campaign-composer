package segment

import (
	"strconv"
	"strings"
)

// Description is the plain-Turkish account of a validated rule (FR-AUD-09). Code writes
// it from the rule alone, never from LLM text, so the marketer approves what will
// actually run. Sentence leads the audience screen; Conditions lists each condition on
// its own, so the marketer can check them one by one.
type Description struct {
	Sentence   string   `json:"sentence"`
	Conditions []string `json:"conditions"`
}

// Describe writes the description of r. Call it only on a rule that Validate accepted.
func Describe(r Rule) Description {
	var phrases []string
	d := Description{Conditions: []string{}}
	for _, c := range r.Conditions {
		phrase, line := describe(c)
		phrases = append(phrases, phrase)
		d.Conditions = append(d.Conditions, line)
	}
	switch len(phrases) {
	case 0:
		d.Sentence = "Koşul yok."
	case 1:
		d.Sentence = capitalize(phrases[0]) + " kullanıcılar."
	default:
		d.Sentence = capitalize(strings.Join(phrases[:len(phrases)-1], ", ")) + " ve " + phrases[len(phrases)-1] + " kullanıcılar."
	}
	return d
}

// describe returns the condition as a phrase that qualifies "kullanıcılar", and as a
// line of the condition list.
func describe(c Condition) (phrase, line string) {
	switch c.Field {
	case FieldCity:
		cities := c.Values
		if c.Op == OpEq {
			cities = []string{*c.Value}
		}
		return orList(cities[:len(cities)-1], locative(cities[len(cities)-1])) + "ki",
			"Şehir: " + strings.Join(cities, ", ")
	case FieldAge:
		var age string
		switch c.Op {
		case OpGte:
			age = strconv.Itoa(*c.Min) + " yaş ve üstü"
		case OpLte:
			age = strconv.Itoa(*c.Max) + " yaş ve altı"
		default:
			age = strconv.Itoa(*c.Min) + " ile " + strconv.Itoa(*c.Max) + " yaş arası"
		}
		return age, "Yaş: " + age
	}

	window := "son " + strconv.Itoa(*c.WithinDays) + " günde"
	e := events[c.Field]
	if c.Op == OpNone {
		return window + " " + e.none, e.label + ": " + window + " hiç yok"
	}
	return window + " en az " + strconv.Itoa(*c.Count) + " kez " + e.did,
		e.label + ": " + window + " en az " + strconv.Itoa(*c.Count) + " kez"
}

var events = map[Field]struct{ label, did, none string }{
	FieldCartAdd:     {"Sepete ekleme", "sepetine ürün ekleyen", "sepetine ürün eklemeyen"},
	FieldPurchase:    {"Satın alma", "alışveriş yapan", "alışveriş yapmayan"},
	FieldProductView: {"Ürün görüntüleme", "ürün görüntüleyen", "ürün görüntülemeyen"},
}

// orList joins the first names with commas and the last one (already suffixed) with
// "veya": "Ankara, İzmir veya Bursa'da".
func orList(first []string, last string) string {
	if len(first) == 0 {
		return last
	}
	return strings.Join(first, ", ") + " veya " + last
}

// locative adds the Turkish locative suffix to a proper name with an apostrophe:
// İstanbul'da, İzmir'de, Gaziantep'te. The vowel follows the last vowel of the name
// (a/ı/o/u -> a, e/i/ö/ü -> e), and the consonant hardens to t after a voiceless
// consonant (ç f h k p s ş t).
func locative(name string) string {
	vowel := "e"
	for _, r := range strings.ToLower(name) {
		switch r {
		case 'a', 'ı', 'o', 'u':
			vowel = "a"
		case 'e', 'i', 'ö', 'ü':
			vowel = "e"
		}
	}
	consonant := "d"
	if r := []rune(name); len(r) > 0 && strings.ContainsRune("çfhkpsştÇFHKPSŞT", r[len(r)-1]) {
		consonant = "t"
	}
	return name + "'" + consonant + vowel
}

// capitalize upper-cases the first letter the Turkish way (i -> İ, ı -> I).
func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	switch r[0] {
	case 'i':
		r[0] = 'İ'
	case 'ı':
		r[0] = 'I'
	default:
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	}
	return string(r)
}
