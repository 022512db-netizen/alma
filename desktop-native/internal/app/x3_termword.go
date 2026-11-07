package app

import (
	"runtime"
	"unicode"
)

// The word a double click on the terminal takes, as origin's does: its
// screen is web text (src/components/herdr/ScreenView.tsx TerminalText,
// whitespace-pre spans), so Chromium's word selection decides, not
// xterm's wordSeparator. Measured in Electron's Chromium on macOS, Linux
// and Windows (x3-out/wordsel):
//   - letters, digits and "_" make a word; "." splits letters
//     (README.md is README . md) but joins digits (3.14, v1.2.3), as ","
//     does (1,000), and an apostrophe joins letters (it's);
//   - every other symbol is a word of its own ("&&" takes one "&");
//   - a run of the same white space is one word;
//   - kana, kanji and hangul are words apart from each other and from
//     Latin text (Chromium also splits Han text by its dictionary, which
//     this doesn't);
//   - on Windows a word takes the white space after it.

type x3WordClass int

const (
	x3WcOther x3WordClass = iota
	x3WcSpace
	x3WcWord // Latin and other alphabets, digits, "_"
	x3WcHan
	x3WcHiragana
	x3WcKatakana
	x3WcHangul
)

func x3WordClassOf(r rune) x3WordClass {
	switch {
	case unicode.IsSpace(r):
		return x3WcSpace
	case unicode.Is(unicode.Han, r):
		return x3WcHan
	case unicode.Is(unicode.Hiragana, r):
		return x3WcHiragana
	case unicode.Is(unicode.Katakana, r) || r == 'ー':
		return x3WcKatakana
	case unicode.Is(unicode.Hangul, r):
		return x3WcHangul
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		return x3WcWord
	}
	return x3WcOther
}

// x3WordJoin says whether t[i], a symbol, joins the word characters on
// both sides of it into one word.
func x3WordJoin(t []rune, i int) bool {
	if i <= 0 || i >= len(t)-1 || x3WordClassOf(t[i-1]) != x3WcWord || x3WordClassOf(t[i+1]) != x3WcWord {
		return false
	}
	switch t[i] {
	case '.', ',':
		return unicode.IsDigit(t[i-1]) && unicode.IsDigit(t[i+1])
	case '\'', '’':
		return unicode.IsLetter(t[i-1]) && unicode.IsLetter(t[i+1])
	}
	return false
}

// x3WordAt is hdtWordAt (hdt_screen_sel.go): the word around rune i of t.
func x3WordAt(t []rune, i int) (from, to int) {
	return x3WordAtOn(t, i, runtime.GOOS == "windows")
}

func x3WordAtOn(t []rune, i int, trailingSpace bool) (from, to int) {
	if i < 0 || i >= len(t) {
		return i, i
	}
	from, to = i, i+1
	c := x3WordClassOf(t[i])
	switch {
	case c == x3WcSpace:
		for from > 0 && t[from-1] == t[i] {
			from--
		}
		for to < len(t) && t[to] == t[i] {
			to++
		}
		return from, to
	case c == x3WcOther && !x3WordJoin(t, i):
		// a symbol of its own
	default:
		if c == x3WcOther { // a joining "." "," or "'": the word around it
			c = x3WcWord
		}
		in := func(k int) bool {
			return x3WordClassOf(t[k]) == c || (c == x3WcWord && x3WordJoin(t, k))
		}
		for from > 0 && in(from-1) {
			from--
		}
		for to < len(t) && in(to) {
			to++
		}
	}
	if trailingSpace {
		for to < len(t) && x3WordClassOf(t[to]) == x3WcSpace {
			to++
		}
	}
	return from, to
}
