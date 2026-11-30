package eval

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
)

// The action before the link (EVAL-02, the user's request of 2026-11-30): does the SMS
// ask for one thing to do right before {{campaign_url}}, with a verb in the imperative,
// or does the link just stand there? It is measured only: the validator does not check
// it, and this list is not in the prompt, which states the principle in general words.
//
// A Turkish "sen" imperative is the bare stem of the verb ("al", "incele"), which no
// suffix rule tells from a noun, so the measure is a closed list of the verbs a call to
// action uses, in the "sen" form and the two "siz" forms ("alın", "alınız"). A verb the
// list lacks is a miss, and the report lists every miss for a person to read. A warning
// not to miss the offer ("kaçırma") is not an action, and is not on the list.

// actionStems are the verbs, as stems. A stem whose last consonant softens before a
// vowel names its "siz" stem after a slash ("keşfet/keşfed").
var actionStems = []string{
	"al", "incele", "keşfet/keşfed", "tamamla", "bak", "göz at", "gözat", "tıkla", "dokun", "seç",
	"gel", "gör", "kullan", "yakala", "kap", "başla", "dön", "katıl", "yap", "kazan", "öğren", "indir",
	"git/gid", "ekle", "doldur", "sipariş ver", "değerlendir", "faydalan", "yararlan", "dene", "oku",
	"izle", "hazırla", "kaydol", "üye ol", "ziyaret et/ziyaret ed", "harca", "uğra", "aç", "ayır",
	"bul", "tadına bak", "gez", "gir",
}

// actionForms holds every form of every stem, lower-cased the Turkish way.
var actionForms = buildActionForms()

func buildActionForms() map[string]bool {
	forms := map[string]bool{}
	for _, s := range actionStems {
		sen, siz, _ := strings.Cut(s, "/")
		if siz == "" {
			siz = sen
		}
		suffix := imperativeSuffix(siz)
		forms[sen] = true
		forms[siz+suffix] = true
		forms[siz+suffix+harmonyIz(suffix)] = true
	}
	return forms
}

// imperativeSuffix is the "siz" ending for a stem: "(y)In" with the vowel the stem's
// last vowel asks for ("alın", "inceleyin", "dokunun", "dönün").
func imperativeSuffix(stem string) string {
	last, _ := utf8.DecodeLastRuneInString(stem)
	vowel := harmony(stem)
	if strings.ContainsRune("aeıioöuü", last) {
		return "y" + string(vowel) + "n"
	}
	return string(vowel) + "n"
}

// harmonyIz is the "-iz" that makes the longer "siz" form: "alınız", "inceleyiniz".
func harmonyIz(suffix string) string {
	for _, r := range suffix {
		if strings.ContainsRune("ıiuü", r) {
			return string(r) + "z"
		}
	}
	return "iz"
}

// harmony is the high vowel that follows the stem's last vowel.
func harmony(stem string) rune {
	for i := len(stem); i > 0; {
		r, size := utf8.DecodeLastRuneInString(stem[:i])
		i -= size
		switch r {
		case 'a', 'ı':
			return 'ı'
		case 'e', 'i':
			return 'i'
		case 'o', 'u':
			return 'u'
		case 'ö', 'ü':
			return 'ü'
		}
	}
	return 'i'
}

// Action is what ActionBeforeLink read in an SMS: the clause that leads to the link,
// and the verb of the list it found there ("" for none).
type Action struct {
	Lead string
	Verb string
}

// ActionBeforeLink reports whether sms asks for an action right before its first
// {{campaign_url}}: a verb of the list in the clause that leads to the link, after the
// last sentence mark, comma or semicolon before it. When that sentence ends just before
// the link ("Hemen al! {{campaign_url}}"), it is the sentence before. It returns what it
// read, for the report, which lists the verbs it found as well as the misses, so a
// noun the list mistakes for a verb shows up too; and false when the SMS has no link.
func ActionBeforeLink(sms string) (bool, Action) {
	at := strings.Index(sms, content.VarCampaignURL)
	if at < 0 {
		return false, Action{}
	}
	lead := strings.TrimRightFunc(sms[:at], func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(":;,-–—>→", r)
	})
	lead = strings.TrimRight(lead, ".!?")
	if i := strings.LastIndexAny(lead, ".!?\n,;"); i >= 0 {
		lead = lead[i+1:]
	}
	lead = strings.TrimSpace(strings.ReplaceAll(lead, content.VarFirstName, ""))
	words := strings.FieldsFunc(strings.ToLowerSpecial(unicode.TurkishCase, lead), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
	for i := range words {
		for n := 3; n >= 1; n-- {
			if i+n <= len(words) && actionForms[strings.Join(words[i:i+n], " ")] {
				return true, Action{Lead: lead, Verb: strings.Join(words[i:i+n], " ")}
			}
		}
	}
	return false, Action{Lead: lead}
}
