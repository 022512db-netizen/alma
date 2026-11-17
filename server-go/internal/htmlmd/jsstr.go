// Package htmlmd turns HTML into Markdown the way Node's tools do it:
// Turndown with the gfm plugin, options {codeBlockStyle: 'fenced',
// headingStyle: 'atx'}, parsed by domino, followed by the tools' own
// htmlToMarkdown clean-up. It also carries the bits of domino the web tools
// read pages with (serialisation, document.title, anchor href resolution).
//
// Everything here mirrors JavaScript string semantics where they differ from
// Go's: JS `\s` and String.prototype.trim use the ECMAScript whitespace set,
// and lengths are counted in UTF-16 code units.
package htmlmd

import (
	"strings"
	"unicode/utf8"
)

// IsJSSpace reports whether r is in the set JS `\s` and trim() use:
// WhiteSpace plus LineTerminator.
func IsJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// IsJSLineTerminator reports the characters JS `.` refuses and `^`/`$`
// treat as line ends under the m flag.
func IsJSLineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029
}

// JSTrim is String.prototype.trim.
func JSTrim(s string) string { return strings.TrimFunc(s, IsJSSpace) }

// JSTrimEnd is String.prototype.trimEnd.
func JSTrimEnd(s string) string { return strings.TrimRightFunc(s, IsJSSpace) }

// JSTrimStart is String.prototype.trimStart.
func JSTrimStart(s string) string { return strings.TrimLeftFunc(s, IsJSSpace) }

// JSIsBlank is /^\s*$/.test(s).
func JSIsBlank(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !IsJSSpace(r) }) < 0
}

// CollapseSpace is s.replace(/\s+/g, ' ').
func CollapseSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	in := false
	for _, r := range s {
		if IsJSSpace(r) {
			if !in {
				b.WriteByte(' ')
				in = true
			}
			continue
		}
		in = false
		b.WriteRune(r)
	}
	return b.String()
}

// UTF16Len is a JS string's .length.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// UTF16Prefix is s.slice(0, n). ok is false when the cut falls inside a
// surrogate pair — JS would keep a lone surrogate, which Go strings cannot
// carry, so callers hand such inputs back to Node.
func UTF16Prefix(s string, n int) (string, bool) {
	if n <= 0 {
		return "", true
	}
	units := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if units+w > n {
			return s[:i], units == n
		}
		units += w
		i += size
		if units == n {
			return s[:i], true
		}
	}
	return s, true
}
