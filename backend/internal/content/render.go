package content

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// NormalizeName is the form of a first name the messages use (FR-CNT-05, A-16): trimmed,
// inner runs of white space made one space, and title-cased with Turkish rules, so
// "ismail" is "İsmail" and "IŞIL" is "Işıl". An empty or blank name stays empty: the
// message then leaves out the form of address (DropName), and no word stands in for it
// (D-23).
func NormalizeName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return ""
	}
	// A Caser keeps state, so each call makes its own.
	return cases.Title(language.Turkish).String(name)
}

// Links are the per-channel values {{campaign_url}} renders to (FR-CNT-06, FR-CNT-16).
type Links struct {
	SMS   string
	Email string
}

// Render fills the variables of one text. name is already normalised; an empty name
// drops the form of address (DropName).
func Render(text, name, link string) string {
	if name == "" {
		text = DropName(text)
	}
	return strings.NewReplacer(VarFirstName, name, VarCampaignURL, link).Replace(text)
}

// DropName is a text as a recipient without a first name gets it (FR-CNT-05, D-23):
// each {{first_name}} goes, together with what ties it to the sentence, and no word
// stands in for it.
//   - Where the name opens a sentence, the mark that closed the address and the
//     spaces go too, and the next letter becomes a capital, the Turkish way:
//     "{{first_name}}, sepetinde ..." becomes "Sepetinde ...". A line that held only the
//     name goes with its line break.
//   - Inside a sentence the spaces before it go, and a comma before it, or the comma
//     after it when no word comes before it ("Müjde - {{first_name}}, ..."):
//     "Merhaba {{first_name}}," becomes "Merhaba,", and "senin için, {{first_name}}!"
//     becomes "senin için!".
//
// It never adds a rune. A capital can still cost an SMS part, since İ moves a text in
// the default alphabet to the Turkish table, so the worst case counts both renders
// (RenderContext.Lengths, FR-CNT-03). web/src/composables/useLimits.ts does the same,
// and web/src/testdata/name_vectors.json pins both.
func DropName(text string) string {
	for {
		i := strings.Index(text, VarFirstName)
		if i < 0 {
			return text
		}
		head, tail := text[:i], text[i+len(VarFirstName):]
		before := strings.TrimRight(head, " \t")
		if opensSentence(before) {
			// The mark that closed the address goes with it, whichever it was: a comma,
			// an exclamation mark, a full stop, a colon, a dash (the slice-reviewer, 07b).
			tail = strings.TrimLeft(strings.TrimLeft(tail, " \t"), addressMarks)
			tail = strings.TrimLeft(tail, " \t")
			switch {
			case tail == "":
				text = strings.TrimRight(before, " \t\n")
			case tail[0] == '\n':
				if before == "" || strings.HasSuffix(before, "\n") {
					// The name was a line of its own: the line goes.
					tail = strings.TrimLeft(tail, "\n")
				}
				text = before + upperFirst(tail)
			default:
				text = head + upperFirst(tail)
			}
			continue
		}
		switch {
		case strings.HasSuffix(before, ","):
			before = strings.TrimRight(strings.TrimSuffix(before, ","), " \t")
		case strings.HasPrefix(tail, ",") && !endsInWord(before):
			// "Müjde - {{first_name}}, ...": no word before the name to keep the comma.
			tail = tail[1:]
		}
		text = before + tail
	}
}

// addressMarks are the marks that close an address opening a sentence ("{{first_name}},"
// "{{first_name}}!" "{{first_name}}:" "{{first_name}} -"); without the name they go too.
const addressMarks = ",!.:;?-–—"

// opensSentence reports whether a name after this text starts a sentence: at the start,
// after a line break, or after a sentence mark or a colon.
func opensSentence(before string) bool {
	if before == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(before)
	return strings.ContainsRune(".!?:\n", r)
}

func endsInWord(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// upperFirst makes the first letter after any leading white space a capital, with
// Turkish rules ("i" becomes "İ"), when it is a lower-case letter whose capital is one
// letter. It uses the full case mapping, as the screen's toLocaleUpperCase('tr') does,
// so a letter whose capital is two letters ("ß", "ᾳ") stays as it is on both sides.
func upperFirst(s string) string {
	i := strings.IndexFunc(s, func(r rune) bool { return !unicode.IsSpace(r) })
	if i < 0 {
		return s
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	if !unicode.IsLower(r) {
		return s
	}
	upper := cases.Upper(language.Turkish).String(string(r))
	if utf8.RuneCountInString(upper) != 1 {
		return s
	}
	return s[:i] + upper + s[i+size:]
}

// Message is one channel's message as the recipient gets it: the copy rendered, then
// the legal footer.
type Message struct {
	SMS          string
	EmailSubject string
	EmailBody    string
}

// RenderMessage renders c for one recipient's name, with the footer (FR-CNT-14). An
// empty name renders without the form of address.
func RenderMessage(c Content, name string, links Links, footer Footer, unsubscribeURL string) Message {
	return Message{
		SMS:          footer.AppendSMS(Render(c.SMS.Body, name, links.SMS)),
		EmailSubject: Render(c.Email.Subject, name, ""),
		EmailBody:    footer.AppendEmail(Render(c.Email.Body, name, links.Email), unsubscribeURL),
	}
}

func runes(s string) int { return utf8.RuneCountInString(s) }
