package memories

import "unicode"

// memoryLanguage names the language the user's own words are written in
// when it is one the extraction model tends to answer in English for:
// "Chinese", "Japanese" or "Korean", else "". The prompt's general
// "write in the user's language" rule with its English examples still had
// a Chinese conversation's memories come out in English (Discord:
// Lifesign), so the run names the language outright. Mirrors
// memoryLanguage in electron/memory-service.ts.
func memoryLanguage(text string) string {
	var han, kana, hangul, latin int
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
		case r < 0x80 && unicode.IsLetter(r):
			latin++
		}
	}
	// One CJK character carries about a word: a Chinese sentence with a
	// few product names in it is still Chinese.
	cjk := han + kana + hangul
	if cjk < 4 || cjk*4 < latin {
		return ""
	}
	switch {
	case kana >= 2:
		return "Japanese"
	case hangul > han:
		return "Korean"
	}
	return "Chinese"
}

// memoryLanguageHint is the extraction prompt's line naming that language.
func memoryLanguageHint(userText string) string {
	lang := memoryLanguage(userText)
	if lang == "" {
		return ""
	}
	return "\n\nLANGUAGE: The user writes in " + lang + ". Write every memory's \"content\" in " + lang + ", not English, keeping names, code, file paths and product names as they are."
}
