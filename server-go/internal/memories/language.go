package memories

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
)

// memoryLanguage names the language the user's own words are written in
// when it is one the extraction model tends to answer in English for:
// "Chinese", "Japanese" or "Korean", else "". The prompt's general
// "write in the user's language" rule with its English examples still had
// a Chinese conversation's memories come out in English (Discord:
// Lifesign), so the run names the language outright. Mirrors
// memoryLanguage in electron/memory-service.ts.
//
// Paths, URLs, identifiers and fenced code are not words the user writes
// in: a Chinese question about ~/Library/Application Support/ChatMemo
// counted every letter of the path as English and came out an English
// memory beside Chinese ones (Discord: Lifesign). Only their CJK
// characters count.
func memoryLanguage(text string) string {
	var han, kana, hangul, latin int
	for i, part := range strings.Split(text, "```") {
		code := i%2 == 1
		for _, tok := range strings.Fields(part) {
			codeish := code || strings.ContainsAny(tok, "/\\._`~=$@{}<>[]|#")
			for _, r := range tok {
				switch {
				case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
					kana++
				case unicode.Is(unicode.Hangul, r):
					hangul++
				case unicode.Is(unicode.Han, r):
					han++
				case !codeish && r < 0x80 && unicode.IsLetter(r):
					latin++
				}
			}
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

// memoriesLanguage is the language most of these memories are written in,
// "" when English (or anything else) has as many. A turn whose own words
// don't settle it (a pasted log, a one-word reply) writes in it, so the
// list stays in one language.
func memoriesLanguage(contents []string) string {
	votes := map[string]int{}
	for _, c := range contents {
		votes[memoryLanguage(c)]++
	}
	best := ""
	for _, l := range []string{"Chinese", "Japanese", "Korean"} {
		if votes[l] > votes[best] {
			best = l
		}
	}
	return best
}

// storedMemoriesLanguage is memoriesLanguage over the newest memories.
func storedMemoriesLanguage(ctx context.Context, db *sql.DB) string {
	rows, err := db.QueryContext(ctx, `SELECT "content" FROM "memories" ORDER BY "created_at" DESC LIMIT 40`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var contents []string
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			contents = append(contents, c)
		}
	}
	return memoriesLanguage(contents)
}

// memoryLanguageHint is the extraction prompt's line naming that language.
func memoryLanguageHint(userText string) string {
	return memoryLanguageLine(memoryLanguage(userText))
}

func memoryLanguageLine(lang string) string {
	if lang == "" {
		return ""
	}
	return "\n\nLANGUAGE: The user writes in " + lang + ". Write every memory's \"content\" in " + lang + ", not English, keeping names, code, file paths and product names as they are."
}
