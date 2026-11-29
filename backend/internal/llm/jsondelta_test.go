package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

// u starts a JSON u-escape in the fixtures below: "\x5C" is a backslash. The fixtures
// must hold the escapes themselves, not the characters they decode to.
const u = "\x5Cu"

// feed writes text in chunks of the given sizes (the last chunk takes the rest) and
// returns the text reported per path, concatenated in order.
func feed(p *DeltaParser, text string, sizes []int) map[string]string {
	got := map[string]string{}
	for i := 0; len(text) > 0; i++ {
		n := len(text)
		if i < len(sizes) && sizes[i] < n {
			n = sizes[i]
		}
		for _, d := range p.Write(text[:n]) {
			got[d.Path] += d.Text
		}
		text = text[n:]
	}
	return got
}

// Covers: FR-CNT-09
func TestIncrementalJSON_ExtractsDeltasAcrossChunkBoundaries(t *testing.T) {
	// Escapes (\" \n \\, u-escapes and a surrogate pair) and raw multi-byte characters.
	doc := `{"sms":{"body":"Merhaba {{first_name}}, \"%30\" indirim\n` + u + `0130stanbul ` + u + `d83d` + u + `de00 ` + u + `00e7 ş"},` +
		` "email":{"subject":"Ka` + u + `00e7` + u + `0131rma","body":"Sat` + u + `0131r 1\\nSat` + u + `0131r 2 ş ğ ı 🎉"}}`
	var want struct {
		SMS   struct{ Body string }
		Email struct{ Subject, Body string }
	}
	if err := json.Unmarshal([]byte(doc), &want); err != nil {
		t.Fatal(err)
	}
	wantPaths := map[string]string{"sms.body": want.SMS.Body, "email.subject": want.Email.Subject, "email.body": want.Email.Body}

	// Every split into two pieces, and every split into one-byte chunks: each cuts an
	// escape, a \u sequence, a surrogate pair or a multi-byte character somewhere.
	cases := [][]int{nil, ones(len(doc))}
	for i := 1; i < len(doc); i++ {
		cases = append(cases, []int{i})
	}
	for _, sizes := range cases {
		p := &DeltaParser{}
		got := feed(p, doc, sizes)
		if p.Err() != nil || !p.Complete() {
			t.Fatalf("sizes %v: err %v, complete %v", sizes, p.Err(), p.Complete())
		}
		for path, text := range wantPaths {
			if got[path] != text {
				t.Fatalf("sizes %v: %s = %q, want %q", sizes, path, got[path], text)
			}
		}
		if len(got) != len(wantPaths) {
			t.Fatalf("sizes %v: paths %v", sizes, got)
		}
	}
}

func ones(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = 1
	}
	return s
}

// Covers: FR-CNT-09
func TestIncrementalJSON_NeverReportsHalfACharacterOrEscape(t *testing.T) {
	p := &DeltaParser{}
	steps := []struct{ chunk, want string }{
		{`{"a":"x\`, "x"},        // the escape waits
		{`n\u00`, "\n"},          // the \u waits for its last digits
		{`e7\ud83d`, "ç"},        // the high surrogate waits for its low half
		{`\ude00` + "\xc5", "😀"}, // half of ş waits
		{"\x9f\"}", "ş"},
	}
	for _, s := range steps {
		var got string
		for _, d := range p.Write(s.chunk) {
			got += d.Text
		}
		if got != s.want {
			t.Fatalf("after %q: got %q, want %q", s.chunk, got, s.want)
		}
	}
	if !p.Complete() || p.Err() != nil {
		t.Fatalf("complete %v, err %v", p.Complete(), p.Err())
	}
}

// Covers: FR-CNT-09
func TestIncrementalJSON_StopsAtTheFirstSyntaxError(t *testing.T) {
	for _, doc := range []string{`{"a":"x" "b"}`, `{"a":tru}`, `{"a":01}`, `["a",]`, "{\"a\":\"\x01\"}", `{"a":"\q"}`, `{"a":"x"}}`} {
		p := &DeltaParser{}
		feed(p, doc, nil)
		if !errors.Is(p.Err(), errSyntax) || p.Complete() {
			t.Errorf("%q: err %v, complete %v", doc, p.Err(), p.Complete())
		}
		if p.Write(`"more"`) != nil {
			t.Errorf("%q: reported text after the error", doc)
		}
	}
}

// reference decodes a valid JSON text with encoding/json's tokenizer and returns every
// string value's text per path, concatenated in document order, the way DeltaParser
// reports it.
func reference(t *testing.T, doc []byte) map[string]string {
	t.Helper()
	type refFrame struct {
		object  bool
		key     string
		index   int
		wantKey bool
	}
	var stack []refFrame
	path := func() string {
		var b strings.Builder
		for _, f := range stack {
			if f.object {
				if b.Len() > 0 {
					b.WriteByte('.')
				}
				b.WriteString(f.key)
			} else {
				b.WriteString("[" + strconv.Itoa(f.index) + "]")
			}
		}
		return b.String()
	}
	begin := func() {
		if n := len(stack); n > 0 && !stack[n-1].object {
			stack[n-1].index++
		}
	}
	end := func() {
		if n := len(stack); n > 0 && stack[n-1].object {
			stack[n-1].wantKey = true
		}
	}
	out := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("reference decoder: %v", err)
		}
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{':
				begin()
				stack = append(stack, refFrame{object: true, wantKey: true})
			case '[':
				begin()
				stack = append(stack, refFrame{index: -1})
			default:
				stack = stack[:len(stack)-1]
				end()
			}
		case string:
			if n := len(stack); n > 0 && stack[n-1].object && stack[n-1].wantKey {
				stack[n-1].key, stack[n-1].wantKey = v, false
				continue
			}
			begin()
			out[path()] += v
			end()
		default:
			begin()
			end()
		}
	}
}

// sizesFrom turns fuzz bytes into chunk sizes of 1 to 16 bytes.
func sizesFrom(cuts []byte) []int {
	sizes := make([]int, len(cuts))
	for i, c := range cuts {
		sizes[i] = 1 + int(c%16)
	}
	return sizes
}

// Covers: FR-CNT-09
func FuzzIncrementalJSON_MatchesEncodingJSON(f *testing.F) {
	seeds := []string{
		`{"sms":{"body":"Merhaba {{first_name}}, %30 indirim: {{campaign_url}}"},"email":{"subject":"Kaçırma","body":"Satır 1\nSatır 2"}}`,
		`{"a":"` + u + `d83d` + u + `de00` + u + `d83d","b":"` + u + `dc00x","c":"` + u + `00"}`,
		`{"a":"` + u + `d83d\n` + u + `d83d` + u + `d83d` + u + `de00","b":"` + u + `00e7` + u + `0130` + u + `015f"}`,
		"{\"a\":\"\xe2\x82\xac \xe2\x82 \xed\xa0\x80 \xff\"}",
		`[1,-0.5e+3,0E1,true,false,null,"x",{"k":[[],{}]}]`,
		` "top" `, `12`, `-`, `{"a":01}`, `{"a" : "b" , "a":"c"}`, `{"a":"x"}}`, `[`, ``,
		`{"sm` + u + `0073":{"bo.dy":"\/\\\b\f\r\t"}}`,
	}
	for i, s := range seeds {
		f.Add([]byte(s), []byte{byte(i), 3, 0, 7, 1}, uint16(i*7))
	}
	f.Fuzz(func(t *testing.T, doc, cuts []byte, cut uint16) {
		sizes := sizesFrom(cuts)

		// The whole text: the parser accepts exactly what encoding/json accepts.
		p := &DeltaParser{}
		got := feed(p, string(doc), sizes)
		valid := json.Valid(doc)
		if accepted := p.Err() == nil && p.Complete(); accepted != valid {
			t.Fatalf("parser accepts %v, json.Valid %v (err %v)", accepted, valid, p.Err())
		}
		if !valid {
			return
		}
		want := reference(t, doc)
		if len(got) != len(nonEmpty(want)) {
			t.Fatalf("paths: got %q, want %q", got, want)
		}
		for path, text := range want {
			if got[path] != text {
				t.Fatalf("%q: got %q, want %q", path, got[path], text)
			}
		}

		// A stream that breaks off: whatever was reported is a prefix of the real text.
		n := int(cut) % (len(doc) + 1)
		q := &DeltaParser{}
		part := feed(q, string(doc[:n]), sizes)
		if q.Err() != nil {
			t.Fatalf("a prefix of valid JSON failed: %v", q.Err())
		}
		for path, text := range part {
			if !strings.HasPrefix(want[path], text) {
				t.Fatalf("prefix %d, %q: reported %q, not a prefix of %q", n, path, text, want[path])
			}
		}
	})
}

func nonEmpty(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v != "" {
			out[k] = v
		}
	}
	return out
}
