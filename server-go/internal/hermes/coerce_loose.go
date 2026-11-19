package hermes

// Loose structured-string parsing used by coerceBySchema: the module's
// parseLooseStructuredString (strict JSON, then the package's relaxed JSON
// parser "rjson", after Python-literal normalization) and
// parseXmlChildrenValue (line-oriented `<key>value</key>` children), with
// the rxml helper unescapeXml.

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func isPrototypeSensitiveKey(k string) bool {
	return k == "__proto__" || k == "constructor" || k == "prototype"
}

// isIdentChar is /[\w$]/ for one UTF-16 code unit; a byte of a multi-byte
// UTF-8 sequence stands for a non-ASCII unit, which never matches.
func isIdentChar(b byte) bool {
	return isASCIIAlnum(b) || b == '_' || b == '$'
}

var pythonLiterals = [...]struct{ token, json string }{
	{"True", "true"},
	{"False", "false"},
	{"None", "null"},
}

// normalizePythonLiterals replaces bare True/False/None with their JSON
// spellings, leaving quoted strings alone.
func normalizePythonLiterals(s string) string {
	var quote byte
	escaped := false
	var out *strings.Builder
	chunkStart := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch != 'T' && ch != 'F' && ch != 'N' {
			continue
		}
		for _, lit := range pythonLiterals {
			if !strings.HasPrefix(s[i:], lit.token) {
				continue
			}
			if i > 0 && isIdentChar(s[i-1]) {
				continue
			}
			if end := i + len(lit.token); end < len(s) && isIdentChar(s[end]) {
				continue
			}
			if out == nil {
				out = &strings.Builder{}
			}
			out.WriteString(s[chunkStart:i])
			out.WriteString(lit.json)
			i += len(lit.token) - 1
			chunkStart = i + 1
			break
		}
	}
	if out == nil {
		return s
	}
	out.WriteString(s[chunkStart:])
	return out.String()
}

func hasPrototypeSensitiveOwnKey(v any) bool {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if hasPrototypeSensitiveOwnKey(x) {
				return true
			}
		}
	case *jsjson.Object:
		if t == nil {
			return false
		}
		for _, k := range t.Keys() {
			if isPrototypeSensitiveKey(k) {
				return true
			}
			if hasPrototypeSensitiveOwnKey(objGet(t, k)) {
				return true
			}
		}
	}
	return false
}

// parseLooseStructuredString returns ok=false where the JS returns undefined.
func parseLooseStructuredString(s string) (any, bool) {
	first := jsTrimStart(s)
	if first == "" || (first[0] != '{' && first[0] != '[') {
		return nil, false
	}
	normalized := normalizePythonLiterals(s)
	if parsed, err := jsonParse(normalized); err == nil {
		if !hasPrototypeSensitiveOwnKey(parsed) {
			return parsed, true
		}
		return nil, false
	}
	parsed, sensitive, err := rjsonParsePrototypeSafe(normalized)
	if err != nil || sensitive || hasPrototypeSensitiveOwnKey(parsed) {
		return nil, false
	}
	return parsed, true
}

// ---- XML children ------------------------------------------------------

func isXMLNameStart(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b == '_'
}

func isXMLNameChar(b byte) bool {
	return isASCIIAlnum(b) || b == '_' || b == '.' || b == '-'
}

// xmlOpenTag matches /^<([A-Za-z_][\w.-]*)\s*>/ and returns the name and
// the rest of the line.
func xmlOpenTag(line string) (name, rest string, ok bool) {
	if len(line) < 2 || line[0] != '<' || !isXMLNameStart(line[1]) {
		return "", "", false
	}
	i := 2
	for i < len(line) && isXMLNameChar(line[i]) {
		i++
	}
	name = line[1:i]
	tail := strings.TrimLeftFunc(line[i:], jsonx.IsJSSpace)
	if tail == "" || tail[0] != '>' {
		return "", "", false
	}
	return name, tail[1:], true
}

// matchXmlChildLine is XML_CHILD_VALUE_CLOSED_RE ?? XML_CHILD_VALUE_OPEN_RE.
func matchXmlChildLine(line string) (key, value string, ok bool) {
	name, rest, ok := xmlOpenTag(line)
	if !ok {
		return "", "", false
	}
	lt := strings.IndexByte(rest, '<')
	if lt >= 0 {
		// closed: ([^<]*)<\/\1\s*>$
		tail := rest[lt:]
		if !strings.HasPrefix(tail, "</"+name) {
			return "", "", false
		}
		tail = strings.TrimLeftFunc(tail[2+len(name):], jsonx.IsJSSpace)
		if tail != ">" {
			return "", "", false
		}
		return name, rest[:lt], true
	}
	// open: ([^<]*\S[^<]*)$
	if strings.TrimLeftFunc(rest, jsonx.IsJSSpace) == "" {
		return "", "", false
	}
	return name, rest, true
}

// parseXmlChildrenValue returns nil where the JS returns null.
func parseXmlChildrenValue(s string) *jsjson.Object {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if t := jsTrim(line); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 || lines[0][0] != '<' {
		return nil
	}
	record := jsjson.NewObject()
	for _, line := range lines {
		key, raw, ok := matchXmlChildLine(line)
		if !ok {
			return nil
		}
		if isPrototypeSensitiveKey(key) {
			return nil
		}
		value := unescapeXml(jsTrim(raw))
		existing, has := record.Get(key)
		switch {
		case !has:
			record.Set(key, value)
		default:
			if arr, ok := existing.([]any); ok {
				record.Set(key, append(arr, value))
			} else {
				record.Set(key, []any{existing, value})
			}
		}
	}
	return record
}

// decodeXmlCharRef is decodeXmlCharacterReference for the digits of one
// `&#x…;` or `&#…;` match; ok=false keeps the match as written.
func decodeXmlCharRef(digits string, base int) (string, bool) {
	trimmed := strings.TrimLeft(digits, "0")
	if trimmed == "" {
		trimmed = "0"
	}
	if len(trimmed) > 8 {
		return "", false
	}
	cp, err := strconv.ParseUint(trimmed, base, 64)
	if err != nil || cp > 0x10FFFF {
		return "", false
	}
	// String.fromCodePoint of a surrogate yields a lone UTF-16 unit, which a
	// Go string cannot hold; it becomes U+FFFD here.
	return string(rune(cp)), true
}

// unescapeXml decodes numeric character references, then the five
// predefined entities, in the JS order (so "&amp;lt;" becomes "&lt;").
func unescapeXml(text string) string {
	if strings.Contains(text, "&#") {
		var b strings.Builder
		i := 0
		for i < len(text) {
			if text[i] == '&' && i+1 < len(text) && text[i+1] == '#' {
				j := i + 2
				if j < len(text) && text[j] == 'x' {
					k := j + 1
					for k < len(text) && isHexDigit(text[k]) {
						k++
					}
					if k > j+1 && k < len(text) && text[k] == ';' {
						if dec, ok := decodeXmlCharRef(text[j+1:k], 16); ok {
							b.WriteString(dec)
						} else {
							b.WriteString(text[i : k+1])
						}
						i = k + 1
						continue
					}
				}
				k := j
				for k < len(text) && isASCIIDigit(text[k]) {
					k++
				}
				if k > j && k < len(text) && text[k] == ';' {
					if dec, ok := decodeXmlCharRef(text[j:k], 10); ok {
						b.WriteString(dec)
					} else {
						b.WriteString(text[i : k+1])
					}
					i = k + 1
					continue
				}
			}
			b.WriteByte(text[i])
			i++
		}
		text = b.String()
	}
	text = strings.ReplaceAll(text, "&lt;", "<")
	text = strings.ReplaceAll(text, "&gt;", ">")
	text = strings.ReplaceAll(text, "&quot;", "\"")
	text = strings.ReplaceAll(text, "&apos;", "'")
	return strings.ReplaceAll(text, "&amp;", "&")
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func isHexDigit(b byte) bool {
	return isASCIIDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}
