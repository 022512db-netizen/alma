package embedrun

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// wordPiece is the BERT side of tokenizer.json as transformers.js runs it
// (all-MiniLM-L6-v2): BertNormalizer, BertPreTokenizer and the greedy
// longest-match WordPiece model. Unknown words are not fused.
type wordPiece struct {
	prefix   string // continuing_subword_prefix
	unk      string
	maxChars int
	clean    bool // clean_text
	chinese  bool // handle_chinese_chars
	lower    bool
	strip    bool // accents stripped after the (optional) lowercasing
}

func (t *tokenizer) parseWordPiece(j *tokJSON) error {
	m := j.Model
	var vocab map[string]int
	if err := json.Unmarshal(m.Vocab.raw, &vocab); err != nil || len(vocab) == 0 {
		return fmt.Errorf("embedrun: WordPiece vocab")
	}
	if m.UnkToken == nil || m.Prefix == nil {
		return fmt.Errorf("embedrun: WordPiece unk_token or prefix")
	}
	unkID, ok := vocab[*m.UnkToken]
	if !ok {
		return fmt.Errorf("embedrun: WordPiece unk_token %q", *m.UnkToken)
	}
	wp := &wordPiece{prefix: *m.Prefix, unk: *m.UnkToken, maxChars: 100}
	if m.MaxChars != nil {
		wp.maxChars = int(*m.MaxChars)
	}
	n := j.Normalizer
	if n == nil || n.Type != "BertNormalizer" {
		return fmt.Errorf("embedrun: tokenizer normalizer")
	}
	wp.clean, wp.chinese, wp.lower = n.CleanText, n.Chinese, n.Lowercase
	// strip_accents null strips when lowercasing and not otherwise.
	if wp.lower {
		wp.strip = n.StripAccents == nil || *n.StripAccents
	} else {
		wp.strip = n.StripAccents != nil && *n.StripAccents
	}
	if p := j.PreTokenizer; p == nil || p.Type != "BertPreTokenizer" {
		return fmt.Errorf("embedrun: tokenizer pre-tokenizer")
	}
	t.ids = vocab // nothing is in ids yet: the added tokens come after
	t.unkID, t.wp = unkID, wp
	return nil
}

// jsSpace is one code point of JavaScript's \s (and of String.trim).
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// bertControl is BertNormalizer._is_control past tab, newline and return:
// a Cc, Cf, Co or Cs code point.
func bertControl(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs)
}

// cjkUnit is is_chinese_char on one UTF-16 unit: _tokenize_chinese_chars
// walks units, so the astral ranges never match.
func cjkUnit(r rune) bool {
	return r >= 0x4E00 && r <= 0x9FFF || r >= 0x3400 && r <= 0x4DBF || r >= 0xF900 && r <= 0xFAFF
}

// normalize is BertNormalizer.normalize.
func (w *wordPiece) normalize(s string) string {
	var b strings.Builder
	if w.clean {
		for _, r := range s {
			switch {
			case r == 0 || r == 0xFFFD:
			case r != '\t' && r != '\n' && r != '\r' && bertControl(r):
			case jsSpace(r):
				b.WriteByte(' ')
			default:
				b.WriteRune(r)
			}
		}
		s = b.String()
	}
	if w.chinese {
		b.Reset()
		for _, r := range s {
			if cjkUnit(r) {
				b.WriteByte(' ')
				b.WriteRune(r)
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		}
		s = b.String()
	}
	if w.lower {
		s = jsLower(s)
	}
	if w.strip {
		s = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, norm.NFD.String(s))
	}
	return s
}

// jsLower is String.prototype.toLowerCase: the simple mappings plus the
// two context-free full ones a lowercase takes, dotted capital I and the
// final sigma.
func jsLower(s string) string {
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range rs {
		switch r {
		case 0x130:
			b.WriteRune('i')
			b.WriteRune(0x307)
		case 0x3A3:
			if finalSigma(rs, i) {
				b.WriteRune(0x3C2)
			} else {
				b.WriteRune(0x3C3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// finalSigma is the Final_Sigma context of the capital sigma at i: a cased
// letter before it and none after it, case-ignorable code points skipped.
func finalSigma(rs []rune, i int) bool {
	before := false
	for k := i - 1; k >= 0; k-- {
		if caseIgnorable(rs[k]) {
			continue
		}
		before = casedRune(rs[k])
		break
	}
	if !before {
		return false
	}
	for k := i + 1; k < len(rs); k++ {
		if caseIgnorable(rs[k]) {
			continue
		}
		return !casedRune(rs[k])
	}
	return true
}

func casedRune(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.In(r, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', 0xB7, 0x387, 0x55F, 0x5F4, 0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// bertPunct is one code point of BertPreTokenizer's punctuation class:
// \p{P} and the ASCII symbols.
func bertPunct(r rune) bool {
	return unicode.IsPunct(r) || r >= 0x21 && r <= 0x2F || r >= 0x3A && r <= 0x40 ||
		r >= 0x5B && r <= 0x60 || r >= 0x7B && r <= 0x7E
}

// bertWords is BertPreTokenizer: runs of neither space nor punctuation,
// and each punctuation mark alone.
func bertWords(s string) []string {
	var out []string
	start := -1
	for i, r := range s {
		if jsSpace(r) || bertPunct(r) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			if !jsSpace(r) {
				out = append(out, string(r))
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// tokens is WordPieceTokenizer.encode: each word cut greedily into the
// longest pieces ids holds, continuations prefixed; a word with no cut, or
// longer than maxChars code points, is the unknown token.
func (w *wordPiece) tokens(words []string, ids map[string]int) []string {
	var out []string
	for _, word := range words {
		chars := []rune(word)
		if len(chars) > w.maxChars {
			out = append(out, w.unk)
			continue
		}
		var subs []string
		for start := 0; start < len(chars); {
			end, cur := len(chars), ""
			for ; start < end; end-- {
				sub := string(chars[start:end])
				if start > 0 {
					sub = w.prefix + sub
				}
				if _, ok := ids[sub]; ok {
					cur = sub
					break
				}
			}
			if cur == "" {
				subs = nil
				break
			}
			subs = append(subs, cur)
			start = end
		}
		if subs == nil {
			out = append(out, w.unk)
		} else {
			out = append(out, subs...)
		}
	}
	return out
}
