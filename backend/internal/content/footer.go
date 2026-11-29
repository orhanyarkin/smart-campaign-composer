package content

// Footer is the legal footer the backend appends to every message (FR-CNT-14, A-39): the
// SMS line from LEGAL_SMS_FOOTER, and the email sender identity from LEGAL_EMAIL_FOOTER
// followed by the unsubscribe link. The LLM never writes it, and the marketer cannot
// edit it.
type Footer struct {
	SMS   string
	Email string
}

// UnsubscribeLead introduces the unsubscribe link in the email footer.
const UnsubscribeLead = "E-posta listemizden çıkmak için: "

// AppendSMS adds the SMS footer after one newline (§4.5).
func (f Footer) AppendSMS(body string) string { return body + "\n" + f.SMS }

// AppendEmail adds the sender identity after a blank line, then the unsubscribe link.
func (f Footer) AppendEmail(body, unsubscribeURL string) string {
	return body + "\n\n" + f.Email + "\n" + UnsubscribeLead + unsubscribeURL
}

// SMSLength is how many runes the SMS footer adds, its newline included.
func (f Footer) SMSLength() int { return runes(f.AppendSMS("")) }

// EmailLength is how many runes the email footer adds for an unsubscribe link of the
// given length.
func (f Footer) EmailLength(unsubscribeURLRunes int) int {
	return runes(f.AppendEmail("", "")) + unsubscribeURLRunes
}
