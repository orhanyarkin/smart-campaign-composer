// Package content holds the campaign copy and every check it must pass before anything
// uses it (FR-CNT): the strict shape, the template variables, links, numbers, the legal
// footer and the character limits after a worst-case render. The same checks run on the
// copy the LLM writes and, from slice 4, on the marketer's edits (FR-CNT-11).
//
// Messages are Turkish: the screen shows them next to the field, and the repair loop
// sends them back to the model (FR-CNT-08). They never quote model-written text, only
// values the checks parsed and formatted themselves, such as a number.
package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
)

// Content is one set of copy. Bodies may use {{first_name}} and {{campaign_url}}; the
// subject only {{first_name}} (FR-CNT-02).
type Content struct {
	SMS   SMS   `json:"sms"`
	Email Email `json:"email"`
}

// SMS is the SMS copy, without the legal footer, which the backend appends (FR-CNT-14).
type SMS struct {
	Body string `json:"body"`
}

// Email is the email copy, without the legal footer.
type Email struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// The field paths, as the stream and the errors name them, in the order they stream
// (FR-CNT-09).
const (
	FieldSMSBody      = "sms.body"
	FieldEmailSubject = "email.subject"
	FieldEmailBody    = "email.body"
)

// Fields lists the paths in stream order.
var Fields = []string{FieldSMSBody, FieldEmailSubject, FieldEmailBody}

// Hash names one set of copy: the sha256 of its JSON, in hex. Approval and edits name
// the copy they mean by it (FR-APR-01, FR-CNT-11).
func Hash(c Content) string {
	b, _ := json.Marshal(c) // three strings always marshal
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Text returns the text of a field path, or "" for an unknown one.
func (c Content) Text(field string) string {
	switch field {
	case FieldSMSBody:
		return c.SMS.Body
	case FieldEmailSubject:
		return c.Email.Subject
	case FieldEmailBody:
		return c.Email.Body
	}
	return ""
}

// Problem is one reason the copy is not acceptable. It has two readers (D-21): Message
// is the repair note sent back to the model (FR-CNT-08), and Code names the kind of
// problem, which the screen turns into a sentence for the marketer instead of showing
// the note.
type Problem struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The problem codes (D-21). They are part of the API: the web app has a sentence for
// each one, and web/src/testdata/problem_codes.json, which both sides test against,
// lists them.
const (
	CodeShape               = "shape"
	CodeEmpty               = "empty"
	CodeMultilineSubject    = "multiline_subject"
	CodeControlCharacter    = "control_character"
	CodePlaceholder         = "placeholder"
	CodeLinkInSubject       = "link_in_subject"
	CodeNameSuffix          = "name_suffix"
	CodeRawLink             = "raw_link"
	CodeOtherDigit          = "other_digit"
	CodePercentNotInBrief   = "percent_not_in_brief"
	CodeAmountNotInBrief    = "amount_not_in_brief"
	CodeDateNotInBrief      = "date_not_in_brief"
	CodeTooLong             = "too_long"
	CodeSMSCircumflex       = "sms_circumflex"
	CodeSMSTypographicMark  = "sms_typographic_mark"
	CodeSMSOutsideTables    = "sms_outside_tables"
	CodeEmailCircumflexWord = "email_circumflex_word"
)

// Codes lists every problem code, in the order above.
var Codes = []string{
	CodeShape, CodeEmpty, CodeMultilineSubject, CodeControlCharacter, CodePlaceholder,
	CodeLinkInSubject, CodeNameSuffix, CodeRawLink, CodeOtherDigit, CodePercentNotInBrief,
	CodeAmountNotInBrief, CodeDateNotInBrief, CodeTooLong, CodeSMSCircumflex,
	CodeSMSTypographicMark, CodeSMSOutsideTables, CodeEmailCircumflexWord,
}

// ErrShape is copy that does not have the content shape. Its text is fixed: a decoder's
// own message could repeat a key the model made up.
var ErrShape = errors.New(`the answer must be exactly {"sms":{"body":"..."},"email":{"subject":"...","body":"..."}} with string values`)

// Decode reads content strictly (FR-CNT-01): exactly the three fields as strings, with
// no unknown, missing, duplicated or differently cased key, and nothing after the
// object. encoding/json alone would accept a duplicate key (keeping the last) and a key
// in another case, so the shape is walked token by token.
func Decode(raw []byte) (Content, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var c Content
	err := decodeObject(dec, map[string]func() error{
		"sms": func() error {
			return decodeObject(dec, map[string]func() error{
				"body": func() error { return stringValue(dec, &c.SMS.Body) },
			})
		},
		"email": func() error {
			return decodeObject(dec, map[string]func() error{
				"subject": func() error { return stringValue(dec, &c.Email.Subject) },
				"body":    func() error { return stringValue(dec, &c.Email.Body) },
			})
		},
	})
	if err != nil {
		return Content{}, ErrShape
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Content{}, ErrShape
	}
	return c, nil
}

// decodeObject reads one JSON object whose keys are exactly those of fields, each once.
func decodeObject(dec *json.Decoder, fields map[string]func() error) error {
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ErrShape
	}
	seen := make(map[string]bool, len(fields))
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return ErrShape
		}
		key, _ := tok.(string)
		read, known := fields[key]
		if !known || seen[key] {
			return ErrShape
		}
		seen[key] = true
		if err := read(); err != nil {
			return err
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || len(seen) != len(fields) {
		return ErrShape
	}
	return nil
}

func stringValue(dec *json.Decoder, dst *string) error {
	tok, err := dec.Token()
	s, ok := tok.(string)
	if err != nil || !ok {
		return ErrShape
	}
	*dst = s
	return nil
}

// checkShape reports empty fields, a subject on more than one line and control
// characters (FR-CNT-01). A newline is allowed in the bodies; every other control
// character is refused, and so are the invisible format characters (unicode.Cf: the
// bidirectional controls, which can make text read differently from what it is, and the
// zero-width spaces and soft hyphen, which can hide a suffix, a link or a number from
// the other checks) and the line and paragraph separators.
func checkShape(c Content) []Problem {
	var out []Problem
	for _, f := range Fields {
		text := c.Text(f)
		switch {
		case strings.TrimSpace(text) == "":
			out = append(out, Problem{f, CodeEmpty, "boş olamaz"})
			continue
		case f == FieldEmailSubject && strings.ContainsAny(text, "\n\r"):
			out = append(out, Problem{f, CodeMultilineSubject, "tek satır olmalı"})
			continue
		}
		if strings.ContainsFunc(text, forbiddenControl) {
			out = append(out, Problem{f, CodeControlCharacter, "kontrol ya da görünmez biçim karakteri içeremez; yalnızca satır sonu (\\n) kullanılabilir"})
		}
	}
	return out
}

func forbiddenControl(r rune) bool {
	return r != '\n' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp))
}
