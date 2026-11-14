// Package jsonx is JSON with JavaScript's semantics, for code that must
// read and write the same documents as the Node server byte for byte.
//
// Values are: nil (null), bool, float64 (every JS number), string, []any,
// and *Object. An *Object keeps JavaScript's own-property order: keys that
// are array indices ("0", "1", ... up to 2^32-2) first in ascending numeric
// order, then the other keys in insertion order. Re-assigning a key keeps
// its position; deleting and re-adding moves it to the end. That is what
// `JSON.parse` + spread + `JSON.stringify` do, so a Go port that edits a
// settings document produces the same text as the TypeScript it replaces.
//
// Parse is JSON.parse (duplicate keys: the last value wins, at the first
// key's position; numbers become float64). Marshal is JSON.stringify
// (numbers as Number.prototype.toString, non-finite numbers as null, no
// HTML escaping, U+2028/2029 left raw).
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Object is a JSON object with JavaScript property order.
type Object struct {
	idx  []string // array-index keys, kept sorted numerically
	keys []string // other keys, insertion order
	m    map[string]any
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{m: map[string]any{}} }

// arrayIndex reports whether k is a canonical array index (JS ToString(ToUint32(k)) === k, k != 2^32-1).
func arrayIndex(k string) (uint64, bool) {
	if k == "" || len(k) > 10 {
		return 0, false
	}
	if k != "0" && k[0] == '0' {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= 1<<32-1 {
		return 0, false
	}
	return n, true
}

// Len is the number of keys.
func (o *Object) Len() int { return len(o.m) }

// Has reports whether key is present (JS `key in o` for own keys).
func (o *Object) Has(k string) bool { _, ok := o.m[k]; return ok }

// Get returns the value for k (nil, false when absent).
func (o *Object) Get(k string) (any, bool) { v, ok := o.m[k]; return v, ok }

// Val returns the value for k, nil when absent (like JS `o[k]` giving undefined).
func (o *Object) Val(k string) any { return o.m[k] }

// Set assigns k, keeping its position when it already exists.
func (o *Object) Set(k string, v any) {
	if o.m == nil {
		o.m = map[string]any{}
	}
	if _, ok := o.m[k]; !ok {
		if n, isIdx := arrayIndex(k); isIdx {
			i := sort.Search(len(o.idx), func(i int) bool { m, _ := arrayIndex(o.idx[i]); return m >= n })
			o.idx = append(o.idx, "")
			copy(o.idx[i+1:], o.idx[i:])
			o.idx[i] = k
		} else {
			o.keys = append(o.keys, k)
		}
	}
	o.m[k] = v
}

// Delete removes k.
func (o *Object) Delete(k string) {
	if _, ok := o.m[k]; !ok {
		return
	}
	delete(o.m, k)
	list := &o.keys
	if _, isIdx := arrayIndex(k); isIdx {
		list = &o.idx
	}
	for i, kk := range *list {
		if kk == k {
			*list = append((*list)[:i], (*list)[i+1:]...)
			break
		}
	}
}

// Keys returns the keys in JS order (Object.keys).
func (o *Object) Keys() []string {
	out := make([]string, 0, len(o.idx)+len(o.keys))
	out = append(out, o.idx...)
	return append(out, o.keys...)
}

// Clone is a shallow copy (JS `{ ...o }`).
func (o *Object) Clone() *Object {
	c := &Object{idx: append([]string(nil), o.idx...), keys: append([]string(nil), o.keys...), m: make(map[string]any, len(o.m))}
	for k, v := range o.m {
		c.m[k] = v
	}
	return c
}

// DeepClone copies v recursively.
func DeepClone(v any) any {
	switch x := v.(type) {
	case *Object:
		c := x.Clone()
		for k, vv := range c.m {
			c.m[k] = DeepClone(vv)
		}
		return c
	case []any:
		c := make([]any, len(x))
		for i, vv := range x {
			c[i] = DeepClone(vv)
		}
		return c
	}
	return v
}

// AsObject returns v as an object when it is a non-array object.
func AsObject(v any) (*Object, bool) { o, ok := v.(*Object); return o, ok && o != nil }

// Truthy is JS truthiness for a JSON value.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return true
}

// IsJSObject is `v && typeof v === 'object'` (arrays included).
func IsJSObject(v any) bool {
	switch x := v.(type) {
	case *Object:
		return x != nil
	case []any:
		return true
	}
	return false
}

// ---- parse --------------------------------------------------------------

// ErrTrailing is returned when data has more than one JSON value.
var ErrTrailing = errors.New("jsonx: unexpected data after the JSON value")

// Parse decodes one JSON value (JSON.parse).
func Parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ErrTrailing
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return fromToken(dec, tok)
}

func fromToken(dec *json.Decoder, tok json.Token) (any, error) {
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := NewObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("jsonx: object key %v", kt)
				}
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			a := []any{}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				a = append(a, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return a, nil
		}
		return nil, fmt.Errorf("jsonx: unexpected %v", t)
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return nil, err
		}
		return f, nil // ErrRange: ±Inf or 0, as JS
	case string, bool, nil:
		return t, nil
	}
	return nil, fmt.Errorf("jsonx: unexpected token %v", tok)
}

// ---- marshal -----------------------------------------------------------

// Marshal encodes v as JSON.stringify would.
func Marshal(v any) []byte {
	var b bytes.Buffer
	write(&b, v)
	return b.Bytes()
}

// MarshalString is Marshal as a string.
func MarshalString(v any) string { return string(Marshal(v)) }

func write(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case float64:
		b.WriteString(FormatNumber(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case string:
		writeString(b, x)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			write(b, e)
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, e)
		}
		b.WriteByte(']')
	case *Object:
		if x == nil {
			b.WriteString("null")
			return
		}
		b.WriteByte('{')
		for i, k := range x.Keys() {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, k)
			b.WriteByte(':')
			write(b, x.m[k])
		}
		b.WriteByte('}')
	default:
		// Foreign values (structs, maps): encoding/json, without HTML escaping.
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			b.WriteString("null")
			return
		}
		b.Write(bytes.TrimRight(buf.Bytes(), "\n"))
	}
}

// MarshalIndent encodes v as JSON.stringify(v, null, indent) would, for
// the values Parse returns (nil, bool, float64, string, []any, *Object).
// Other values are written compactly, as Marshal writes them.
func MarshalIndent(v any, indent string) []byte {
	var b bytes.Buffer
	writeIndent(&b, v, indent, "")
	return b.Bytes()
}

func writeIndent(b *bytes.Buffer, v any, indent, cur string) {
	switch x := v.(type) {
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		inner := cur + indent
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
			b.WriteString(inner)
			writeIndent(b, e, indent, inner)
		}
		b.WriteByte('\n')
		b.WriteString(cur)
		b.WriteByte(']')
	case *Object:
		if x == nil || x.Len() == 0 {
			write(b, v)
			return
		}
		inner := cur + indent
		b.WriteByte('{')
		for i, k := range x.Keys() {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
			b.WriteString(inner)
			writeString(b, k)
			b.WriteString(": ")
			writeIndent(b, x.m[k], indent, inner)
		}
		b.WriteByte('\n')
		b.WriteString(cur)
		b.WriteByte('}')
	default:
		write(b, v)
	}
}

const hexDigits = "0123456789abcdef"

// writeString quotes s like JSON.stringify (well-formed: invalid UTF-8
// becomes U+FFFD, as wellFormedJsonStringify does for lone surrogates).
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if c < 0x20 {
					b.WriteString(`\u00`)
					b.WriteByte(hexDigits[c>>4])
					b.WriteByte(hexDigits[c&0xf])
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString("�")
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
}

// FormatNumber is Number.prototype.toString() (radix 10) for a finite
// number; NaN and ±Infinity give "null", as in JSON.stringify.
func FormatNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0" // also -0
	}
	neg := f < 0
	if neg {
		f = -f
	}
	// Shortest round-trip digits and exponent: f = 0.d1d2...dk × 10^n.
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX
	mant, expStr, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expStr)
	k := len(digits)
	n := exp + 1
	var s string
	switch {
	case k <= n && n <= 21:
		s = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		s = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		s = "0." + strings.Repeat("0", -n) + digits
	default:
		sign := "+"
		if n-1 < 0 {
			sign = "-"
		}
		ev := n - 1
		if ev < 0 {
			ev = -ev
		}
		if k == 1 {
			s = digits + "e" + sign + strconv.Itoa(ev)
		} else {
			s = digits[:1] + "." + digits[1:] + "e" + sign + strconv.Itoa(ev)
		}
	}
	if neg {
		return "-" + s
	}
	return s
}

// ---- JS coercions ------------------------------------------------------

// jsWhitespace is the set String.prototype.trim and Number() strip.
func jsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// TrimJS is String.prototype.trim.
func TrimJS(s string) string { return strings.TrimFunc(s, jsWhitespace) }

// IsJSSpace reports whether r matches JS `\s`.
func IsJSSpace(r rune) bool { return jsWhitespace(r) }

// ToNumber is JS Number(v) for a JSON value.
func ToNumber(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case string:
		return StringToNumber(x)
	case []any:
		return StringToNumber(ToString(x))
	}
	return math.NaN() // objects: "[object Object]"
}

// ToString is JS String(v) for a JSON value.
func ToString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		if math.IsNaN(x) {
			return "NaN"
		}
		if math.IsInf(x, 1) {
			return "Infinity"
		}
		if math.IsInf(x, -1) {
			return "-Infinity"
		}
		return FormatNumber(x)
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e != nil {
				parts[i] = ToString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// StringToNumber is JS StringToNumber.
func StringToNumber(s string) float64 {
	s = TrimJS(s)
	if s == "" {
		return 0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			var f float64
			for _, c := range s[2:] {
				d := strings.IndexRune("0123456789abcdef", toLower(c))
				if d < 0 || d >= base {
					return math.NaN()
				}
				f = f*float64(base) + float64(d)
			}
			return f
		}
	}
	// StrDecimalLiteral: [+-] digits [. digits] [e[+-]digits], or [+-] . digits ...
	body := s
	if body[0] == '+' || body[0] == '-' {
		body = body[1:]
	}
	if body == "" {
		return math.NaN()
	}
	seenDigit, seenDot, seenE := false, false, false
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c >= '0' && c <= '9':
			seenDigit = true
		case c == '.' && !seenDot && !seenE:
			seenDot = true
		case (c == 'e' || c == 'E') && seenDigit && !seenE:
			seenE = true
			if i+1 < len(body) && (body[i+1] == '+' || body[i+1] == '-') {
				i++
			}
			if i+1 >= len(body) {
				return math.NaN()
			}
		default:
			return math.NaN()
		}
	}
	if !seenDigit {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return math.NaN()
	}
	return f
}

func toLower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}
