package content

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// NormalizeName is the form of a first name the messages use (FR-CNT-05, A-16): trimmed,
// inner runs of white space made one space, and title-cased with Turkish rules, so
// "ismail" is "İsmail" and "IŞIL" is "Işıl". An empty name becomes the fallback.
func NormalizeName(name, fallback string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return fallback
	}
	// A Caser keeps state, so each call makes its own.
	return cases.Title(language.Turkish).String(name)
}

// Links are the per-channel values {{campaign_url}} renders to (FR-CNT-06, FR-CNT-16).
type Links struct {
	SMS   string
	Email string
}

// Render fills the variables of one text. name is already normalised.
func Render(text, name, link string) string {
	return strings.NewReplacer(VarFirstName, name, VarCampaignURL, link).Replace(text)
}

// Message is one channel's message as the recipient gets it: the copy rendered, then
// the legal footer.
type Message struct {
	SMS          string
	EmailSubject string
	EmailBody    string
}

// RenderMessage renders c for one recipient's name, with the footer (FR-CNT-14).
func RenderMessage(c Content, name string, links Links, footer Footer, unsubscribeURL string) Message {
	return Message{
		SMS:          footer.AppendSMS(Render(c.SMS.Body, name, links.SMS)),
		EmailSubject: Render(c.Email.Subject, name, ""),
		EmailBody:    footer.AppendEmail(Render(c.Email.Body, name, links.Email), unsubscribeURL),
	}
}

func runes(s string) int { return utf8.RuneCountInString(s) }
