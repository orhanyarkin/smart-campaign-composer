package content

// Footer is what the backend appends to every message (FR-CNT-14, A-39): the SMS line
// from LEGAL_SMS_FOOTER; and in the email the sender's name from SENDER_NAME as its
// signature, then the sender identity from LEGAL_EMAIL_FOOTER and the unsubscribe link.
// The LLM never writes it, and the marketer cannot edit it.
type Footer struct {
	SMS   string
	Email string
	// Sender is the name the customer knows the sender by; it signs the email.
	Sender string
}

// UnsubscribeLead introduces the unsubscribe link in the email footer.
const UnsubscribeLead = "E-posta listemizden çıkmak için: "

// AppendSMS adds the SMS footer after one newline (§4.5).
func (f Footer) AppendSMS(body string) string { return body + "\n" + f.SMS }

// AppendEmail signs the body with the sender's name after a blank line, then adds the
// sender identity after another, and the unsubscribe link. The model writes no closing
// of its own, so every email ends the same way, naming who sent it.
func (f Footer) AppendEmail(body, unsubscribeURL string) string {
	if f.Sender != "" {
		body += "\n\n" + f.Sender
	}
	return body + "\n\n" + f.Email + "\n" + UnsubscribeLead + unsubscribeURL
}

// SMSLength is how many runes the SMS footer adds, its newline included.
func (f Footer) SMSLength() int { return runes(f.AppendSMS("")) }
