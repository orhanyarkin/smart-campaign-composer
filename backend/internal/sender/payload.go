package sender

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
)

// Identity is who the messages come from (A-43): the SMS sender ID (D-25), and the
// email address SENDER_NAME sends from.
type Identity struct {
	SMSSenderID      string
	EmailFromAddress string
}

// Recipient is one delivery's recipient as the send reads them now (FR-SND-05).
type Recipient struct {
	FirstName string
	Phone     string
	Email     string
	// UnsubscribeToken is the email delivery's token (A-40).
	UnsubscribeToken string
}

// Message is one rendered delivery: the request body, and for an SMS its parts.
type Message struct {
	Payload  []byte
	SMSParts int
	// Problem, when not empty, is why the render is over a limit (FR-SND-05): the
	// delivery fails as failed_validation and nothing is sent.
	Problem string
}

// Build renders the approved copy c for one recipient of channel, with the campaign's
// code, and builds its request (FR-SND-03, FR-SND-05): the name as the recipient has it
// now, the footer, the links, the sender's identity and the language. A render over a
// limit is a Problem, never cut.
func Build(channel string, c content.Content, code string, r Recipient, s content.Settings, id Identity) (Message, error) {
	links := content.Links{SMS: content.ShortLink(s.PublicBaseURL, code), Email: content.CampaignURL(s.CampaignBaseURL, code, "email")}
	name := content.NormalizeName(r.FirstName)
	switch channel {
	case "sms":
		m := content.RenderMessage(c, name, links, s.Footer, "")
		if n := utf8.RuneCountInString(m.SMS); n > content.SMSLimit {
			return Message{Problem: fmt.Sprintf("the SMS is %d characters after rendering; the limit is %d", n, content.SMSLimit)}, nil
		}
		payload, err := encode(provider.SMS{To: r.Phone, From: id.SMSSenderID, Text: m.SMS, Language: provider.Language})
		// The parts are counted on the text that goes out (FR-SND-05, FR-CNT-10).
		return Message{Payload: payload, SMSParts: content.CountSMS(m.SMS).Parts}, err
	case "email":
		m := content.RenderMessage(c, name, links, s.Footer, content.UnsubscribeURL(s.PublicBaseURL, r.UnsubscribeToken))
		if n := utf8.RuneCountInString(m.EmailSubject); n > content.EmailSubjectLimit {
			return Message{Problem: fmt.Sprintf("the subject is %d characters after rendering; the limit is %d", n, content.EmailSubjectLimit)}, nil
		}
		if n := utf8.RuneCountInString(m.EmailBody); n > content.EmailBodyLimit {
			return Message{Problem: fmt.Sprintf("the email body is %d characters after rendering; the limit is %d", n, content.EmailBodyLimit)}, nil
		}
		payload, err := encode(provider.Email{
			To:       r.Email,
			From:     provider.Address{Name: s.Footer.Sender, Email: id.EmailFromAddress},
			Subject:  m.EmailSubject,
			Text:     m.EmailBody,
			Headers:  content.UnsubscribeHeaders(s.PublicBaseURL, r.UnsubscribeToken),
			Language: provider.Language,
		})
		return Message{Payload: payload}, err
	}
	return Message{}, fmt.Errorf("unknown channel %q", channel)
}

// encode writes v as JSON without escaping <, > and &, so the unsubscribe header reads
// as it is sent.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
