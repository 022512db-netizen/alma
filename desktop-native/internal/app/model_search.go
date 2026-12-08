package app

import (
	"strings"
	"unicode"
)

// modelMatch reports whether a lowercased model search q hits any field:
// as typed, or with separators dropped on both sides, so "opus55" and
// "opus 5.5" find claude-opus-5-5 and "gpt4o" finds GPT-4o (X: @ajia1206).
func modelMatch(q string, fields ...string) bool {
	if q == "" {
		return true
	}
	nq := modelSearchKey(q)
	for _, f := range fields {
		lf := strings.ToLower(f)
		if strings.Contains(lf, q) || nq != "" && strings.Contains(modelSearchKey(lf), nq) {
			return true
		}
	}
	return false
}

// modelSearchKey keeps only the letters and digits of s.
func modelSearchKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
