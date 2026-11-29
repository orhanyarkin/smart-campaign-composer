package content

import "strings"

// SMS encoding and parts (FR-CNT-10, S-09). The tables are those of 3GPP TS 23.038 as
// Android's GsmAlphabet.java has them; Turkish networks (MCC 286) turn the Turkish
// single shift table on and the locking shift table off (§13). This is information for
// the marketer and the eval; the rune limit stays the authority (FR-CNT-03).

// SMSEncoding is how an SMS goes over the air.
type SMSEncoding string

const (
	// EncodingGSM7 is the default GSM 7-bit alphabet with its extension table.
	EncodingGSM7 SMSEncoding = "gsm7"
	// EncodingGSM7Turkish is the default alphabet with the Turkish single shift table,
	// which a user data header announces in every part.
	EncodingGSM7Turkish SMSEncoding = "gsm7_turkish"
	// EncodingUCS2 is UTF-16, for a text with a character outside both tables.
	EncodingUCS2 SMSEncoding = "ucs2"
)

const (
	// gsmBasic is the default alphabet (6.2.1) without its escape: one septet each.
	gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	// gsmExtension is the default extension table (6.2.1.1): two septets each, the
	// escape and the character.
	gsmExtension = "\f^{}\\[~]|€"
	// turkishShift is the Turkish single shift table (A.2.1): the extension table plus
	// seven Turkish letters, two septets each. ç is here; Ç is in the default alphabet.
	turkishShift = gsmExtension + "ĞİŞçğış"
)

// The units one part holds: a single SMS, and each part of a concatenated one, whose
// header takes the rest (Android's UDH_SEPTET_COST_* constants).
const (
	gsm7Single, gsm7PerPart       = 160, 153
	turkishSingle, turkishPerPart = 155, 149
	ucs2Single, ucs2PerPart       = 70, 67
)

// SMSParts describes one SMS as sent.
type SMSParts struct {
	Encoding SMSEncoding `json:"encoding"`
	// Units are septets for the GSM encodings and UTF-16 code units for UCS-2.
	Units int `json:"units"`
	// Parts is how many messages it is sent as; an empty text has none.
	Parts int `json:"parts"`
}

// CountSMS picks the cheapest encoding that holds every character of text: the
// default alphabet, then the Turkish single shift table, then UCS-2.
func CountSMS(text string) SMSParts {
	if costs, ok := septets(text, gsmExtension); ok {
		return newSMSParts(EncodingGSM7, costs, gsm7Single, gsm7PerPart)
	}
	if costs, ok := septets(text, turkishShift); ok {
		return newSMSParts(EncodingGSM7Turkish, costs, turkishSingle, turkishPerPart)
	}
	costs := make([]int, 0, len(text))
	for _, r := range text {
		if r > 0xFFFF {
			costs = append(costs, 2) // a surrogate pair
		} else {
			costs = append(costs, 1)
		}
	}
	return newSMSParts(EncodingUCS2, costs, ucs2Single, ucs2PerPart)
}

// InSMSTables reports whether r is in the default alphabet or the Turkish single shift
// table, so an SMS made only of such runes never turns into UCS-2 (FR-CNT-17).
func InSMSTables(r rune) bool {
	return strings.ContainsRune(gsmBasic, r) || strings.ContainsRune(turkishShift, r)
}

// septets returns the septets of each rune of text with the given shift table, or false
// when a rune is in neither table.
func septets(text, shift string) ([]int, bool) {
	costs := make([]int, 0, len(text))
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmBasic, r):
			costs = append(costs, 1)
		case strings.ContainsRune(shift, r):
			costs = append(costs, 2)
		default:
			return nil, false
		}
	}
	return costs, true
}

// newSMSParts fills the parts in order. A character never straddles two parts: an
// escape and its character, or a surrogate pair, stay together, as phones split them.
func newSMSParts(enc SMSEncoding, costs []int, single, perPart int) SMSParts {
	total := 0
	for _, c := range costs {
		total += c
	}
	p := SMSParts{Encoding: enc, Units: total}
	switch {
	case total == 0:
	case total <= single:
		p.Parts = 1
	default:
		used := 0
		p.Parts = 1
		for _, c := range costs {
			if used+c > perPart {
				p.Parts++
				used = 0
			}
			used += c
		}
	}
	return p
}
