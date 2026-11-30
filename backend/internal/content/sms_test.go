package content

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// limitVectors is the vector file the frontend's counter tests read too (FR-CNT-10).
type limitVectors struct {
	SMS []struct {
		Name   string `json:"name"`
		Text   string `json:"text"`
		Pieces []struct {
			Text  string `json:"text"`
			Times int    `json:"times"`
		} `json:"pieces"`
		SMSParts
	} `json:"sms"`
	Screen struct {
		RenderContext RenderContext `json:"render_context"`
		Cases         []struct {
			Name        string `json:"name"`
			LongestName string `json:"longest_name"`
			Copy        string `json:"copy"`
			Length      int    `json:"length"`
			SMSParts
		} `json:"cases"`
	} `json:"screen"`
}

func readLimitVectors(t *testing.T) limitVectors {
	t.Helper()
	// It lives in web/ because the frontend's test image holds only that directory.
	raw, err := os.ReadFile("../../../web/src/testdata/limits_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v limitVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.SMS) == 0 || len(v.Screen.Cases) == 0 {
		t.Fatal("the vector file has no cases")
	}
	return v
}

func wantSMS(t *testing.T, text string, enc SMSEncoding, units, parts int) {
	t.Helper()
	want := SMSParts{Encoding: enc, Units: units, Parts: parts}
	if got := CountSMS(text); got != want {
		t.Errorf("CountSMS(%q) = %+v, want %+v", text, got, want)
	}
}

// Covers: FR-CNT-10
func TestSMSSegments_GSM7SingleAndConcatenated(t *testing.T) {
	wantSMS(t, strings.Repeat("a", 160), EncodingGSM7, 160, 1)
	wantSMS(t, strings.Repeat("a", 161), EncodingGSM7, 161, 2)
	wantSMS(t, strings.Repeat("a", 306), EncodingGSM7, 306, 2)
	wantSMS(t, strings.Repeat("a", 307), EncodingGSM7, 307, 3)
}

// Covers: FR-CNT-10
func TestSMSSegments_TurkishLettersUseTurkishSingleShift(t *testing.T) {
	for _, r := range "ĞİŞçğış" {
		wantSMS(t, string(r), EncodingGSM7Turkish, 2, 1)
	}
	wantSMS(t, "ş"+strings.Repeat("a", 153), EncodingGSM7Turkish, 155, 1)
	wantSMS(t, "ş"+strings.Repeat("a", 154), EncodingGSM7Turkish, 156, 2)
	wantSMS(t, "ş"+strings.Repeat("a", 296), EncodingGSM7Turkish, 298, 2)
}

// Covers: FR-CNT-10
func TestSMSSegments_UmlautsStayGSM7(t *testing.T) {
	wantSMS(t, "Özgür Ümit Çelik, gülümse", EncodingGSM7, 25, 1)
}

// Covers: FR-CNT-10
func TestSMSSegments_ExtensionCharsCountTwo(t *testing.T) {
	wantSMS(t, "\f^{}\\[~]|€", EncodingGSM7, 20, 1)
	wantSMS(t, strings.Repeat("€", 80), EncodingGSM7, 160, 1)
	wantSMS(t, "ş€[", EncodingGSM7Turkish, 6, 1)
}

// Covers: FR-CNT-10
func TestSMSSegments_CircumflexForcesUCS2(t *testing.T) {
	for _, r := range "âîûÂÎÛ" {
		wantSMS(t, "Merhaba "+string(r), EncodingUCS2, 9, 1)
	}
	wantSMS(t, strings.Repeat("â", 70), EncodingUCS2, 70, 1)
	wantSMS(t, strings.Repeat("â", 71), EncodingUCS2, 71, 2)
	wantSMS(t, "😀", EncodingUCS2, 2, 1)
}

// Covers: FR-CNT-10
func TestSMSSegments_CharacterNeverStraddlesTwoParts(t *testing.T) {
	a := strings.Repeat
	wantSMS(t, a("a", 152)+"€"+a("a", 152), EncodingGSM7, 306, 3)
	wantSMS(t, a("a", 148)+"ş"+a("a", 148), EncodingGSM7Turkish, 298, 3)
	wantSMS(t, a("â", 66)+"😀"+a("â", 66), EncodingUCS2, 134, 3)
}

// Covers: FR-CNT-10
func TestSMSSegments_MatchSharedLimitVectors(t *testing.T) {
	for _, c := range readLimitVectors(t).SMS {
		text := c.Text
		for _, p := range c.Pieces {
			text += strings.Repeat(p.Text, p.Times)
		}
		if got := CountSMS(text); got != c.SMSParts {
			t.Errorf("%s: CountSMS = %+v, want %+v", c.Name, got, c.SMSParts)
		}
	}
}

// Covers: FR-CNT-10
func TestSMSSegments_CountTheWorstCaseRenderLikeTheScreen(t *testing.T) {
	v := readLimitVectors(t)
	for _, c := range v.Screen.Cases {
		rc := v.Screen.RenderContext
		rc.LongestName = c.LongestName
		copyText := Content{SMS: SMS{Body: c.Copy}}
		if got := rc.Lengths(copyText).SMS; got != c.Length {
			t.Errorf("%s: worst-case length %d, want %d", c.Name, got, c.Length)
		}
		if got := rc.SMSParts(copyText); got != c.SMSParts {
			t.Errorf("%s: SMSParts = %+v, want %+v", c.Name, got, c.SMSParts)
		}
	}
}
