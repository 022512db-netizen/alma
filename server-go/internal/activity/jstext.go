package activity

import (
	"bytes"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// JS string helpers shared by the report, suggestions and analyzer ports
// (B87b).

// u16 is a JS string as UTF-16 code units: what .slice and .length see,
// and what can hold the lone surrogate a slice leaves when it cuts a pair.
type u16 []uint16

func toU16(s string) u16 { return utf16.Encode([]rune(s)) }

// String is the text with each lone surrogate as U+FFFD: what
// wellFormedJsonStringify (res.json) sends.
func (u u16) String() string { return string(utf16.Decode(u)) }

// sqlText is the bytes better-sqlite3 stores for the string in a TEXT
// column: UTF-8, with each lone surrogate as its own three-byte sequence
// (ED A0 BD for \ud83d), which reads back as one U+FFFD per byte.
func (u u16) sqlText() string {
	if !u.lone() {
		return u.String()
	}
	b := make([]byte, 0, len(u)*3)
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			b = utf8.AppendRune(b, utf16.DecodeRune(rune(c), rune(u[i+1])))
			i++
			continue
		}
		if isSurrogate(c) {
			b = append(b, 0xE0|byte(c>>12), 0x80|byte(c>>6&0x3F), 0x80|byte(c&0x3F))
			continue
		}
		b = utf8.AppendRune(b, rune(c))
	}
	return string(b)
}

// slice is .slice(0, n).
func (u u16) slice(n int) u16 {
	if len(u) > n {
		return u[:n]
	}
	return u
}

// trim is .trim(): every JS whitespace character is in the BMP.
func (u u16) trim() u16 {
	i, j := 0, len(u)
	for i < j && jsonx.IsJSSpace(rune(u[i])) {
		i++
	}
	for j > i && jsonx.IsJSSpace(rune(u[j-1])) {
		j--
	}
	return u[i:j]
}

func isSurrogate(c uint16) bool { return c >= 0xD800 && c <= 0xDFFF }

// lone reports whether u holds a surrogate that is not half of a pair.
func (u u16) lone() bool {
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			i++
			continue
		}
		if isSurrogate(c) {
			return true
		}
	}
	return false
}

// jsSlice is s.slice(0, n) for a string headed somewhere this port can only
// write well-formed text (a prompt, a cached report); ok is false when the
// cut would split a surrogate pair.
func jsSlice(s string, n int) (string, bool) {
	u := toU16(s)
	if len(u) <= n {
		return s, true
	}
	if c := u[n-1]; n > 0 && c >= 0xD800 && c <= 0xDBFF {
		return "", false
	}
	return string(utf16.Decode(u[:n])), true
}

// jsLowerOK is toLowerCase for text without İ (U+0130, two code points in
// JS) or Σ (U+03A3, context-dependent in JS); ok is false for those.
func jsLowerOK(s string) (string, bool) {
	if strings.ContainsAny(s, "İΣ") {
		return "", false
	}
	return strings.Map(unicode.ToLower, s), true
}

// isoString is new Date(ms).toISOString(); ok is false where it throws.
func isoString(ms float64) (string, bool) {
	t := math.Trunc(ms)
	if math.IsNaN(t) || math.Abs(t) > 8.64e15 {
		return "", false
	}
	tm := time.UnixMilli(int64(t)).UTC()
	if tm.Year() < 0 || tm.Year() > 9999 {
		return "", false
	}
	return tm.Format("2006-01-02T15:04:05.000Z"), true
}

// stripFenceStart is .replace(/^```(?:json)?\s*/i, ”).
func stripFenceStart(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = s[3:]
	if len(s) >= 4 && strings.EqualFold(s[:4], "json") {
		s = s[4:]
	}
	return strings.TrimLeftFunc(s, jsonx.IsJSSpace)
}

// stripFenceEnd is .replace(/```\s*$/i, ”): the first ``` followed only by
// whitespace up to the end.
func stripFenceEnd(s string) string {
	for i := 0; i+3 <= len(s); i++ {
		if s[i:i+3] == "```" && strings.TrimLeftFunc(s[i+3:], jsonx.IsJSSpace) == "" {
			return s[:i]
		}
	}
	return s
}

// ---- JSON.stringify over values that may hold u16 ---------------------

// stringifyJS is JSON.stringify (not the well-formed variant): a u16 with
// a lone surrogate writes it as a lowercase \udxxx escape. Other values go
// through jsonx.Marshal.
func stringifyJS(v any) string {
	var b bytes.Buffer
	writeJS(&b, v)
	return b.String()
}

func writeJS(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case u16:
		writeU16(b, x)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJS(b, e)
		}
		b.WriteByte(']')
	case *jsonx.Object:
		b.WriteByte('{')
		for i, k := range x.Keys() {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(jsonx.Marshal(k))
			b.WriteByte(':')
			writeJS(b, x.Val(k))
		}
		b.WriteByte('}')
	default:
		b.Write(jsonx.Marshal(v))
	}
}

const hexLower = "0123456789abcdef"

func writeU16(b *bytes.Buffer, u u16) {
	b.WriteByte('"')
	start := 0
	flush := func(end int) {
		if end > start {
			s := string(utf16.Decode(u[start:end])) // well-formed here
			q := jsonx.Marshal(s)
			b.Write(q[1 : len(q)-1])
		}
	}
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			i++
			continue
		}
		if isSurrogate(c) {
			flush(i)
			b.WriteString(`\u`)
			b.WriteByte(hexLower[c>>12])
			b.WriteByte(hexLower[c>>8&0xf])
			b.WriteByte(hexLower[c>>4&0xf])
			b.WriteByte(hexLower[c&0xf])
			start = i + 1
		}
	}
	flush(len(u))
	b.WriteByte('"')
}

// wellFormed is v with every u16 as its well-formed string.
func wellFormed(v any) any {
	switch x := v.(type) {
	case u16:
		return x.String()
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = wellFormed(e)
		}
		return out
	case *jsonx.Object:
		o := jsonx.NewObject()
		for _, k := range x.Keys() {
			o.Set(k, wellFormed(x.Val(k)))
		}
		return o
	}
	return v
}
