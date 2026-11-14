package jsjson

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// BestEffortParse is best-effort-json-parser's parse: JSON.parse, else a
// lenient read of as much as the text holds (unclosed strings, objects and
// arrays, cut-off literals, unquoted strings). ok is false where the JS
// parse throws.
func BestEffortParse(s string) (v any, ok bool) {
	if s == "" {
		return "", true
	}
	s = trailingBackslashes.ReplaceAllStringFunc(s, func(m string) string {
		if len(m)%2 == 0 {
			return m
		}
		return m[:len(m)-1]
	})
	if v, err := DecodeString(s); err == nil {
		return v, true
	}
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(bepFail); !is {
				panic(r)
			}
			v, ok = nil, false
		}
	}()
	var data any
	if t := bepTrimLeft(s); t != "" && t[0] == ':' {
		data, _ = bepAny(s, nil)
	} else {
		data, _ = bepAny(s, func(s string) (any, string) { return bepUnquoted(s, " ") })
	}
	return data, true
}

var trailingBackslashes = regexp.MustCompile(`\\+$`)

type bepFail struct{}

func bepTrimLeft(s string) string {
	return strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF })
}

func bepAny(s string, fallback func(string) (any, string)) (any, string) {
	if s == "" {
		if fallback != nil {
			return fallback(s)
		}
		panic(bepFail{})
	}
	switch c := s[0]; {
	case c == ' ' || c == '\r' || c == '\n' || c == '\t':
		return bepAny(bepTrimLeft(s), nil)
	case c == '[':
		return bepArray(s)
	case c == '{':
		return bepObject(s)
	case c == '"':
		return bepString(s, '"')
	case c == '\'':
		return bepString(s, '\'')
	case c == 't':
		return bepToken(s, "true", true)
	case c == 'f':
		return bepToken(s, "false", false)
	case c == 'n':
		return bepToken(s, "null", nil)
	case isNumChar(c):
		return bepNumber(s)
	}
	if fallback != nil {
		return fallback(s)
	}
	panic(bepFail{})
}

func isNumChar(c byte) bool { return c >= '0' && c <= '9' || c == '.' || c == '-' }

func bepArray(s string) (any, string) {
	s = bepTrimLeft(s[1:])
	acc := []any{}
	for len(s) > 0 {
		if s[0] == ']' {
			s = s[1:]
			break
		}
		v, rest := bepAny(s, func(s string) (any, string) { return bepUnquoted(s, ",", "]") })
		acc = append(acc, v)
		s = bepTrimLeft(rest)
		if len(s) > 0 && s[0] == ',' {
			s = bepTrimLeft(s[1:])
		}
	}
	return acc, s
}

func bepNumber(s string) (any, string) {
	i := 0
	for i < len(s) && isNumChar(s[i]) {
		i++
	}
	num, rest := s[:i], s[i:]
	if num == "-" {
		return math.Copysign(0, -1), rest
	}
	if f, err := strconv.ParseFloat(num, 64); err == nil {
		return f, rest
	}
	return num, rest // +s is NaN: kept as the text
}

var bepEscapes = strings.NewReplacer("\n", `\n`, "\t", `\t`, "\r", `\r`)

func bepString(s string, q byte) (any, string) {
	body, rest := s, ""
	closed := false
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == q {
			body, rest, closed = s[:i+1], s[i+1:], true
			break
		}
	}
	inner := body[1:]
	if closed {
		inner = body[1 : len(body)-1]
	}
	v, err := DecodeString(`"` + bepEscapes.Replace(inner) + `"`)
	if err != nil {
		panic(bepFail{})
	}
	return v, rest
}

func bepUnquoted(s string, delims ...string) (any, string) {
	idx := len(s)
	for _, d := range delims {
		if i := strings.Index(s, d); i >= 0 && i < idx {
			idx = i
		}
	}
	return strings.TrimSpace(s[:idx]), s[idx:]
}

func bepObject(s string) (any, string) {
	s = bepTrimLeft(s[1:])
	acc := NewObject()
	for len(s) > 0 {
		if s[0] == '}' {
			s = s[1:]
			break
		}
		var key any
		switch s[0] {
		case '"', '\'':
			key, s = bepString(s, s[0])
		default:
			key, s = bepUnquoted(s, ":", "}")
		}
		k, _ := key.(string)
		s = bepTrimLeft(s)
		if len(s) == 0 || s[0] != ':' {
			acc.Set(k, Undefined)
			break
		}
		s = bepTrimLeft(s[1:])
		if len(s) == 0 {
			acc.Set(k, Undefined)
			break
		}
		v, rest := bepAny(s, nil)
		acc.Set(k, v)
		s = bepTrimLeft(rest)
		if len(s) > 0 && s[0] == ',' {
			s = bepTrimLeft(s[1:])
		}
	}
	return acc, s
}

func bepToken(s, tok string, val any) (any, string) {
	for i := len(tok); i >= 1; i-- {
		if strings.HasPrefix(s, tok[:i]) {
			return val, s[i:]
		}
	}
	panic(bepFail{})
}
