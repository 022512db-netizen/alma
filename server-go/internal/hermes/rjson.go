package hermes

// A port of the relaxed-JSON parser `parse` from @ai-sdk-tool/parser 5.1.4
// (dist/rjson-BojM3Ft0.js), with the options its callers use: the defaults
// (relaxed lexer, not tolerant, duplicate keys rejected) and, for the
// prototype-sensitive-keys check, the same with a reviver.
//
// The JS lexes with a list of anchored regexes tried in order (first match
// wins, not the longest), turns string tokens into values with JSON.parse,
// blanks trailing commas, drops whitespace/comment tokens and runs a strict
// JSON grammar over the tokens. This file does the same over the UTF-8 text.
//
// Two values cannot be held the way JS holds them, and both are mapped to what
// JSON.stringify makes of them: a number that overflows to ±Infinity becomes
// nil (stringified as null), and -0 becomes 0. A lone surrogate from a \u
// escape becomes U+FFFD, since a Go string cannot carry one.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

const (
	rjSpace  = ' '
	rjString = 's'
	rjNumber = 'n'
	rjAtom   = 'a'
	rjEOF    = 'E'
)

type rjToken struct {
	typ byte // one of {}[],: or rjSpace/rjString/rjNumber/rjAtom/rjEOF
	val any
}

// rjsonReviver is the JS reviver: called with each object key / array index
// (as a string) and finally "" for the root. Returning jsjson.Undefined drops
// an object pair.
type rjsonReviver func(key string, value any) any

// rjsonParse is `parse(text)` with default options.
func rjsonParse(text string) (any, error) {
	return rjsonParseReviver(text, nil)
}

// rjsonParseReviver is `parse(text, {relaxed: true, reviver})`. A nil reviver
// is the same as rjsonParse.
func rjsonParseReviver(text string, reviver rjsonReviver) (any, error) {
	toks, err := rjsonLex(text)
	if err != nil {
		return nil, err
	}
	toks = rjsonStripTrailingComma(toks)
	kept := toks[:0]
	for _, t := range toks {
		if t.typ != rjSpace {
			kept = append(kept, t)
		}
	}
	p := &rjParser{toks: kept, reviver: reviver}
	return p.parseAny(true)
}

func isPrototypeSensitiveArgumentKey(key string) bool {
	return key == "__proto__" || key == "constructor" || key == "prototype"
}

// ParseRelaxedJSON parses relaxed JSON (single quotes, unquoted keys,
// trailing commas, comments) while dropping prototype-sensitive keys
// (__proto__, constructor, prototype). Exported for tool-call input repair
// and leaked text tool-call recovery.
func ParseRelaxedJSON(text string) (value any, sawPrototypeSensitiveKey bool, err error) {
	return rjsonParsePrototypeSafe(text)
}

// rjsonParsePrototypeSafe is parseRelaxedJsonText: it parses with a reviver
// that drops every __proto__/constructor/prototype pair and reports whether it
// saw one (also when the parse then fails).
func rjsonParsePrototypeSafe(text string) (value any, sawPrototypeSensitiveKey bool, err error) {
	value, err = rjsonParseReviver(text, func(key string, v any) any {
		if isPrototypeSensitiveArgumentKey(key) {
			sawPrototypeSensitiveKey = true
			return jsjson.Undefined
		}
		return v
	})
	return value, sawPrototypeSensitiveKey, err
}

// ---- lexer ----

func rjsonLex(s string) ([]rjToken, error) {
	var toks []rjToken
	for i := 0; i < len(s); {
		tok, n, err := rjsonNextToken(s[i:])
		if err != nil {
			return nil, err
		}
		if n == 0 {
			r, _ := utf8.DecodeRuneInString(s[i:])
			return nil, fmt.Errorf("rjson: unexpected character: %q", r)
		}
		toks = append(toks, tok)
		i += n
	}
	return toks, nil
}

func rjsonNextToken(s string) (rjToken, int, error) {
	// WHITESPACE_REGEX
	if n := jsSpacePrefix(s); n > 0 {
		return rjToken{typ: rjSpace}, n, nil
	}
	// { } [ ] , :
	switch s[0] {
	case '{', '}', '[', ']', ',', ':':
		return rjToken{typ: s[0]}, 1, nil
	}
	// KEYWORD_REGEX
	switch {
	case strings.HasPrefix(s, "true"):
		return rjToken{typ: rjAtom, val: true}, 4, nil
	case strings.HasPrefix(s, "false"):
		return rjToken{typ: rjAtom, val: false}, 5, nil
	case strings.HasPrefix(s, "null"):
		return rjToken{typ: rjAtom, val: nil}, 4, nil
	}
	// NUMBER_REGEX
	if n := rjsonNumberPrefix(s); n > 0 {
		return rjToken{typ: rjNumber, val: rjsonNumberValue(s[:n])}, n, nil
	}
	// STRING_DOUBLE_REGEX / STRING_SINGLE_REGEX, then JSON.parse of the body.
	if s[0] == '"' || s[0] == '\'' {
		if n := rjsonQuotedPrefix(s, s[0]); n > 0 {
			v, err := rjsonDecodeString(s[1 : n-1])
			if err != nil {
				return rjToken{}, 0, err
			}
			return rjToken{typ: rjString, val: v}, n, nil
		}
	}
	// COMMENT_SINGLE_REGEX, COMMENT_MULTI_REGEX
	if strings.HasPrefix(s, "//") {
		if n := rjsonLineComment(s); n > 0 {
			return rjToken{typ: rjSpace}, n, nil
		}
	}
	if strings.HasPrefix(s, "/*") {
		if j := strings.Index(s[2:], "*/"); j >= 0 {
			return rjToken{typ: rjSpace}, j + 4, nil
		}
	}
	// IDENTIFIER_REGEX
	n := 0
	for n < len(s) && rjsonIdentByte(s[n]) {
		n++
	}
	if n > 0 {
		return rjToken{typ: rjString, val: s[:n]}, n, nil
	}
	return rjToken{}, 0, nil
}

// isJSSpace is JS's \s: WhiteSpace and LineTerminator.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func jsSpacePrefix(s string) int {
	n := 0
	for n < len(s) {
		r, w := utf8.DecodeRuneInString(s[n:])
		if r == utf8.RuneError && w == 1 || !isJSSpace(r) {
			break
		}
		n += w
	}
	return n
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// rjsonNumberPrefix matches /^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/.
func rjsonNumberPrefix(s string) int {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	start := i
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i == start {
		return 0
	}
	if i+1 < len(s) && s[i] == '.' && isDigit(s[i+1]) {
		i += 2
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && isDigit(s[j]) {
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			i = j
		}
	}
	return i
}

// rjsonNumberValue is Number.parseFloat of a decimal literal, mapped to the
// value JSON.stringify writes: ±Infinity → nil (null), -0 → 0.
func rjsonNumberValue(lit string) any {
	f, _ := strconv.ParseFloat(lit, 64) // ErrRange still yields ±Inf / 0
	if math.IsInf(f, 0) {
		return nil
	}
	if f == 0 {
		return float64(0)
	}
	return f
}

func isHex(c byte) bool {
	return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// rjsonQuotedPrefix matches a string quoted with q whose escapes are \q, \b,
// \n, \r, \t, \f, \\, \/ and \uXXXX; it returns the length including both
// quotes, or 0.
func rjsonQuotedPrefix(s string, q byte) int {
	for i := 1; i < len(s); {
		switch c := s[i]; c {
		case q:
			return i + 1
		case '\\':
			if i+1 >= len(s) {
				return 0
			}
			switch s[i+1] {
			case q, 'b', 'n', 'r', 't', 'f', '\\', '/':
				i += 2
			case 'u':
				if i+6 > len(s) || !isHex(s[i+2]) || !isHex(s[i+3]) || !isHex(s[i+4]) || !isHex(s[i+5]) {
					return 0
				}
				i += 6
			default:
				return 0
			}
		default:
			i++
		}
	}
	return 0
}

// rjsonDecodeString is JSON.parse of an already-matched string body: raw
// control characters are an error, \u escapes pair up into UTF-16 surrogate
// pairs, and a lone surrogate becomes U+FFFD.
func rjsonDecodeString(body string) (string, error) {
	if !strings.ContainsAny(body, "\\") {
		for i := 0; i < len(body); i++ {
			if body[i] < 0x20 {
				return "", fmt.Errorf("rjson: bad control character in string literal")
			}
		}
		return body, nil
	}
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); {
		c := body[i]
		if c < 0x20 {
			return "", fmt.Errorf("rjson: bad control character in string literal")
		}
		if c != '\\' {
			b.WriteByte(c)
			i++
			continue
		}
		e := body[i+1]
		i += 2
		switch e {
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			u := rjsonHex4(body[i : i+4])
			i += 4
			if u >= 0xD800 && u <= 0xDBFF && i+6 <= len(body) && body[i] == '\\' && body[i+1] == 'u' {
				if lo := rjsonHex4(body[i+2 : i+6]); lo >= 0xDC00 && lo <= 0xDFFF {
					b.WriteRune(rune((u-0xD800)<<10|(lo-0xDC00)) + 0x10000)
					i += 6
					continue
				}
			}
			if u >= 0xD800 && u <= 0xDFFF {
				b.WriteRune(utf8.RuneError)
			} else {
				b.WriteRune(rune(u))
			}
		default: // " ' \ /
			b.WriteByte(e)
		}
	}
	return b.String(), nil
}

func rjsonHex4(s string) uint32 {
	v, _ := strconv.ParseUint(s, 16, 32)
	return uint32(v)
}

// rjsonLineComment matches /^\/\/.*?(?:\r\n|\r|\n)/: `.` stops at   and
//   too, and a comment with no line break after it is no comment.
func rjsonLineComment(s string) int {
	for i := 2; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n':
			return i + 1
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				return i + 2
			}
			return i + 1
		case 0x2028, 0x2029:
			return 0
		}
		i += w
	}
	return 0
}

// rjsonIdentByte is the class [$a-zA-Z0-9_\-+.*?!|&%^/#\\].
func rjsonIdentByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', isDigit(c):
		return true
	}
	return strings.IndexByte("$_-+.*?!|&%^/#\\", c) >= 0
}

func rjsonPrevNonSpace(toks []rjToken, i int) int {
	for ; i >= 0; i-- {
		if toks[i].typ != rjSpace {
			return i
		}
	}
	return -1
}

// rjsonStripTrailingComma blanks a comma that comes right before ] or } and
// after something other than [ or {.
func rjsonStripTrailingComma(toks []rjToken) []rjToken {
	res := make([]rjToken, 0, len(toks))
	for idx, t := range toks {
		if idx > 0 && (t.typ == ']' || t.typ == '}') {
			if p := rjsonPrevNonSpace(res, len(res)-1); p >= 0 && res[p].typ == ',' {
				if q := rjsonPrevNonSpace(res, p-1); q >= 0 && res[q].typ != '[' && res[q].typ != '{' {
					res[p] = rjToken{typ: rjSpace}
				}
			}
		}
		res = append(res, t)
	}
	return res
}

// ---- parser (non-tolerant) ----

type rjParser struct {
	toks    []rjToken
	pos     int
	reviver rjsonReviver
}

func (p *rjParser) pop() rjToken {
	p.pos++
	if p.pos-1 < len(p.toks) {
		return p.toks[p.pos-1]
	}
	return rjToken{typ: rjEOF}
}

func rjsonUnexpected(t rjToken, expected string) error {
	var desc string
	switch t.typ {
	case rjString, rjNumber, rjAtom:
		desc = fmt.Sprintf("%c %v", t.typ, t.val)
	case rjEOF:
		desc = "end-of-file"
	default:
		desc = "'" + string(t.typ) + "'"
	}
	return fmt.Errorf("rjson: unexpected token: %s, expected %s", desc, expected)
}

// skipPunctuation: a token in valid, eof, or a non-punctuation token passes;
// stray punctuation is an error.
func (p *rjParser) skipPunctuation(valid string) (rjToken, error) {
	t := p.pop()
	if t.typ == rjEOF || strings.IndexByte(valid, t.typ) >= 0 {
		return t, nil
	}
	if strings.IndexByte(",:]}", t.typ) >= 0 {
		return t, rjsonUnexpected(t, "'[', '{', number, string or atom")
	}
	return t, nil
}

func (p *rjParser) parseAny(end bool) (any, error) {
	t, err := p.skipPunctuation("")
	if err != nil {
		return nil, err
	}
	var ret any
	switch t.typ {
	case '{':
		ret, err = p.parseObject()
	case '[':
		ret, err = p.parseArray()
	case rjString, rjNumber, rjAtom:
		ret = t.val
	default:
		return nil, rjsonUnexpected(t, "json value")
	}
	if err != nil {
		return nil, err
	}
	if end {
		if p.reviver != nil {
			ret = p.reviver("", ret)
		}
		if p.pos < len(p.toks) {
			return nil, rjsonUnexpected(p.toks[p.pos], "end-of-input")
		}
	}
	return ret, nil
}

func (p *rjParser) parseObject() (any, error) {
	obj := jsjson.NewObject()
	t, err := p.skipPunctuation(":}")
	if err != nil {
		return nil, err
	}
	switch t.typ {
	case rjEOF:
		return nil, rjsonUnexpected(t, "'}' or string key")
	case '}':
		return obj, nil
	}
	p.pos--
	for {
		if err := p.parsePair(obj); err != nil {
			return nil, err
		}
		switch t := p.pop(); t.typ {
		case '}':
			return obj, nil
		case ',':
		default:
			return nil, rjsonUnexpected(t, "',' or '}'")
		}
	}
}

func (p *rjParser) parsePair(obj *jsjson.Object) error {
	t, err := p.skipPunctuation(":sna")
	if err != nil {
		return err
	}
	if t.typ != rjString {
		return rjsonUnexpected(t, "string key")
	}
	key := t.val.(string)
	if obj.Has(key) {
		return fmt.Errorf("rjson: duplicate key: %s", key)
	}
	if c := p.pop(); c.typ != ':' {
		return rjsonUnexpected(c, "':'")
	}
	v, err := p.parseAny(false)
	if err != nil {
		return err
	}
	if p.reviver != nil {
		v = p.reviver(key, v)
	}
	if !jsjson.IsUndefined(v) {
		obj.Set(key, v)
	}
	return nil
}

func (p *rjParser) parseArray() (any, error) {
	arr := []any{}
	t, err := p.skipPunctuation("]")
	if err != nil {
		return nil, err
	}
	switch t.typ {
	case rjEOF:
		return nil, rjsonUnexpected(t, "']' or json value")
	case ']':
		return arr, nil
	}
	p.pos--
	for {
		v, err := p.parseAny(false)
		if err != nil {
			return nil, err
		}
		if p.reviver != nil {
			v = p.reviver(strconv.Itoa(len(arr)), v)
		}
		arr = append(arr, v)
		switch t := p.pop(); t.typ {
		case ']':
			return arr, nil
		case ',':
		default:
			return nil, rjsonUnexpected(t, "',' or ']'")
		}
	}
}
