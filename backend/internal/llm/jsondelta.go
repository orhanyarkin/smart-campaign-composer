package llm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// DeltaParser reads one JSON value that arrives in chunks, as the text of a streamed
// answer does, and reports the text of its string values as it grows (FR-CNT-09). It is
// a complete JSON syntax checker as well: after the last chunk, Complete reports true
// and Err reports nil exactly when encoding/json's Valid would accept the whole text.
// The fuzz target FuzzIncrementalJSON_MatchesEncodingJSON holds it to both promises.
//
// The text it reports is decoded the way encoding/json decodes a string: escapes are
// resolved, an invalid UTF-8 byte or a lone surrogate becomes U+FFFD. It never reports
// half of a character, an escape or a surrogate pair: those wait for the next chunk.
//
// The streamed text is shown to the marketer while it arrives and is never used: only
// the validated answer is (D-03). So the parser has no notion of the content schema;
// the caller picks the paths it shows.
type DeltaParser struct {
	state  parseState
	stack  []frame
	err    error
	offset int // bytes read, for the error message

	// Inside a string.
	inKey  bool
	key    strings.Builder // the key being read
	text   strings.Builder // the value text not yet reported
	path   string          // the path of the value being read
	raw    []byte          // non-ASCII bytes not yet decoded
	escape escapeState
	hex    rune // the \u digits read so far
	nhex   int
	high   rune // a high surrogate waiting for its low half

	literal string // the rest of true, false or null
	number  numberState
	deltas  []FieldDelta
}

// FieldDelta is new text of the string value at Path. Path joins object keys with "."
// and writes array positions as "[i]", such as "email.subject" or "items[2].name"; a
// string at the top level has the path "".
type FieldDelta struct {
	Path string
	Text string
}

// MaxDepth is the deepest nesting the parser accepts, the same as encoding/json's.
const MaxDepth = 10000

type parseState uint8

const (
	stValue      parseState = iota // a value must come
	stValueOrEnd                   // after '[': a value or ']'
	stKeyOrEnd                     // after '{': a key or '}'
	stKey                          // after ',' in an object: a key
	stColon                        // after a key
	stCommaOrEnd                   // after a value in a container
	stString
	stLiteral
	stNumber
	stDone // the top-level value is complete
	stError
)

type escapeState uint8

const (
	escNone escapeState = iota
	escBackslash
	escUnicode
)

type numberState uint8

const (
	numMinus numberState = iota // after '-': a digit must come
	numZero                     // a leading 0
	numInt                      // digits after a leading 1-9
	numDot                      // after '.': a digit must come
	numFrac
	numE     // after 'e' or 'E'
	numESign // after the exponent's sign: a digit must come
	numExp
)

type frame struct {
	object bool
	key    string // the current key of an object
	index  int    // the current position in an array, -1 before the first value
}

var errSyntax = errors.New("llm: the streamed answer is not valid JSON")

// Write reads the next chunk and returns the text it completed, in order: at most one
// delta per string value and chunk. After a syntax error it returns nil.
func (p *DeltaParser) Write(chunk string) []FieldDelta {
	if p.state == stError {
		return nil
	}
	p.deltas = p.deltas[:0]
	for i := 0; i < len(chunk); i++ {
		p.step(chunk[i])
		if p.state == stError {
			return nil
		}
		p.offset++
	}
	if p.state == stString && !p.inKey {
		p.report()
	}
	if len(p.deltas) == 0 {
		return nil
	}
	out := make([]FieldDelta, len(p.deltas))
	copy(out, p.deltas)
	return out
}

// Err returns the syntax error that stopped the parser, or nil.
func (p *DeltaParser) Err() error { return p.err }

// Complete reports whether one whole JSON value has been read. A number at the top level
// is complete only because the input ended, so call Complete after the last chunk.
func (p *DeltaParser) Complete() bool {
	switch p.state {
	case stDone:
		return true
	case stNumber:
		return len(p.stack) == 0 && p.number.canEnd()
	}
	return false
}

func (n numberState) canEnd() bool {
	return n == numZero || n == numInt || n == numFrac || n == numExp
}

func (p *DeltaParser) fail() {
	p.state = stError
	p.err = fmt.Errorf("%w (at byte %d)", errSyntax, p.offset)
	p.text.Reset()
	p.deltas = p.deltas[:0]
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func (p *DeltaParser) step(c byte) {
	switch p.state {
	case stString:
		p.stringByte(c)
	case stLiteral:
		if c != p.literal[0] {
			p.fail()
			return
		}
		p.literal = p.literal[1:]
		if p.literal == "" {
			p.endValue()
		}
	case stNumber:
		p.numberByte(c)
	case stValue, stValueOrEnd:
		switch {
		case isSpace(c):
		case c == ']' && p.state == stValueOrEnd:
			p.pop()
		default:
			p.beginValue(c)
		}
	case stKeyOrEnd, stKey:
		switch {
		case isSpace(c):
		case c == '"':
			p.state, p.inKey = stString, true
			p.key.Reset()
		case c == '}' && p.state == stKeyOrEnd:
			p.pop()
		default:
			p.fail()
		}
	case stColon:
		switch {
		case isSpace(c):
		case c == ':':
			p.state = stValue
		default:
			p.fail()
		}
	case stCommaOrEnd:
		top := &p.stack[len(p.stack)-1]
		switch {
		case isSpace(c):
		case c == ',' && top.object:
			p.state = stKey
		case c == ',':
			p.state = stValue
		case c == '}' && top.object, c == ']' && !top.object:
			p.pop()
		default:
			p.fail()
		}
	case stDone:
		if !isSpace(c) {
			p.fail()
		}
	}
}

// beginValue starts the value whose first byte is c.
func (p *DeltaParser) beginValue(c byte) {
	if n := len(p.stack); n > 0 && !p.stack[n-1].object {
		p.stack[n-1].index++
	}
	switch {
	case c == '"':
		p.state, p.inKey = stString, false
		p.path = p.currentPath()
	case c == '{':
		p.push(frame{object: true})
		p.state = stKeyOrEnd
	case c == '[':
		p.push(frame{index: -1})
		p.state = stValueOrEnd
	case c == '-':
		p.state, p.number = stNumber, numMinus
	case c == '0':
		p.state, p.number = stNumber, numZero
	case c >= '1' && c <= '9':
		p.state, p.number = stNumber, numInt
	case c == 't':
		p.state, p.literal = stLiteral, "rue"
	case c == 'f':
		p.state, p.literal = stLiteral, "alse"
	case c == 'n':
		p.state, p.literal = stLiteral, "ull"
	default:
		p.fail()
	}
}

func (p *DeltaParser) push(f frame) {
	p.stack = append(p.stack, f)
	if len(p.stack) > MaxDepth {
		p.fail()
	}
}

// pop closes the innermost container, which is a value of its parent.
func (p *DeltaParser) pop() {
	p.stack = p.stack[:len(p.stack)-1]
	p.endValue()
}

// endValue moves on after a complete value.
func (p *DeltaParser) endValue() {
	if len(p.stack) == 0 {
		p.state = stDone
		return
	}
	p.state = stCommaOrEnd
}

func (p *DeltaParser) currentPath() string {
	var b strings.Builder
	for _, f := range p.stack {
		if f.object {
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(f.key)
		} else {
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(f.index))
			b.WriteByte(']')
		}
	}
	return b.String()
}

func (p *DeltaParser) numberByte(c byte) {
	digit := c >= '0' && c <= '9'
	switch p.number {
	case numMinus:
		switch {
		case c == '0':
			p.number = numZero
		case digit:
			p.number = numInt
		default:
			p.fail()
		}
		return
	case numDot:
		if !digit {
			p.fail()
			return
		}
		p.number = numFrac
		return
	case numE:
		switch {
		case c == '+' || c == '-':
			p.number = numESign
		case digit:
			p.number = numExp
		default:
			p.fail()
		}
		return
	case numESign:
		if !digit {
			p.fail()
			return
		}
		p.number = numExp
		return
	}
	// numZero, numInt, numFrac, numExp: the number may end here.
	switch {
	case digit && p.number != numZero:
		return
	case c == '.' && (p.number == numZero || p.number == numInt):
		p.number = numDot
		return
	case (c == 'e' || c == 'E') && p.number != numExp:
		p.number = numE
		return
	}
	// The byte belongs to what follows the number.
	p.endValue()
	p.step(c)
}

// The string byte handling follows encoding/json's unquote, so the reported text equals
// what json.Unmarshal would decode.
func (p *DeltaParser) stringByte(c byte) {
	switch p.escape {
	case escBackslash:
		p.escape = escNone
		var r rune
		switch c {
		case '"', '\\', '/':
			r = rune(c)
		case 'b':
			r = '\b'
		case 'f':
			r = '\f'
		case 'n':
			r = '\n'
		case 'r':
			r = '\r'
		case 't':
			r = '\t'
		case 'u':
			p.escape, p.hex, p.nhex = escUnicode, 0, 0
			return
		default:
			p.fail()
			return
		}
		p.writeRune(r)
		return
	case escUnicode:
		var v rune
		switch {
		case c >= '0' && c <= '9':
			v = rune(c - '0')
		case c >= 'a' && c <= 'f':
			v = rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = rune(c-'A') + 10
		default:
			p.fail()
			return
		}
		p.hex = p.hex<<4 | v
		if p.nhex++; p.nhex == 4 {
			p.escape = escNone
			p.unicodeEscape(p.hex)
		}
		return
	}
	switch {
	case c == '"':
		p.flushRaw(true)
		p.resolveHigh()
		p.endString()
	case c == '\\':
		p.flushRaw(true)
		p.escape = escBackslash
	case c < 0x20:
		p.fail()
	case c < utf8.RuneSelf:
		p.writeRune(rune(c))
	default:
		p.resolveHigh()
		p.raw = append(p.raw, c)
		p.flushRaw(false)
	}
}

// unicodeEscape handles a decoded \uXXXX. A high surrogate waits for a low one; any
// other surrogate is U+FFFD, as encoding/json makes it.
func (p *DeltaParser) unicodeEscape(r rune) {
	if p.high != 0 {
		high := p.high
		p.high = 0
		if pair := utf16.DecodeRune(high, r); pair != utf8.RuneError {
			p.put(pair)
			return
		}
		p.put(utf8.RuneError)
	}
	switch {
	case r >= 0xD800 && r < 0xDC00:
		p.high = r
	case r >= 0xDC00 && r < 0xE000:
		p.put(utf8.RuneError)
	default:
		p.put(r)
	}
}

// resolveHigh turns a high surrogate that no low half followed into U+FFFD.
func (p *DeltaParser) resolveHigh() {
	if p.high != 0 {
		p.high = 0
		p.put(utf8.RuneError)
	}
}

// writeRune writes one decoded character that is not part of a surrogate pair.
func (p *DeltaParser) writeRune(r rune) {
	p.flushRaw(true)
	p.resolveHigh()
	p.put(r)
}

// flushRaw decodes the pending non-ASCII bytes. Unless all is set, it keeps a tail that
// may still become a whole character with the next byte.
func (p *DeltaParser) flushRaw(all bool) {
	raw := p.raw
	for len(raw) > 0 {
		if !all && !utf8.FullRune(raw) {
			break
		}
		r, size := utf8.DecodeRune(raw)
		p.put(r) // an invalid byte decodes as U+FFFD, size 1
		raw = raw[size:]
	}
	p.raw = append(p.raw[:0], raw...)
}

// put writes one decoded character to the key or the value being read.
func (p *DeltaParser) put(r rune) {
	_, _ = p.sink().WriteRune(r) // a strings.Builder never fails
}

func (p *DeltaParser) sink() *strings.Builder {
	if p.inKey {
		return &p.key
	}
	return &p.text
}

func (p *DeltaParser) endString() {
	if p.inKey {
		p.stack[len(p.stack)-1].key = p.key.String()
		p.state = stColon
		return
	}
	p.report()
	p.endValue()
}

// report hands the value text read so far to the caller.
func (p *DeltaParser) report() {
	if p.text.Len() == 0 {
		return
	}
	p.deltas = append(p.deltas, FieldDelta{Path: p.path, Text: p.text.String()})
	p.text.Reset()
}
