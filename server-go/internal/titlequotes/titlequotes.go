// Package titlequotes is electron/title-quotes.ts: the quotes a model put
// around a whole title, dropped.
package titlequotes

import (
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

var pairs = map[rune]rune{'"': '"', '\'': '\'', '“': '”', '‘': '’', '「': '」', '`': '`'}

// UnquoteTitle is unquoteTitle: the quotes a model put around a whole
// title dropped, and only those: a quoted term inside keeps both its quotes
// (`Fix "foo"`), as does an apostrophe at either end (`users'`).
func UnquoteTitle(raw string) string {
	s := jsonx.TrimJS(raw)
	if s == "" {
		return s
	}
	open := []rune(s)[0]
	cl, ok := pairs[open]
	if ok && len(utf16.Encode([]rune(s))) >= 2 && strings.HasSuffix(s, string(cl)) {
		inner := strings.TrimSuffix(strings.TrimPrefix(s, string(open)), string(cl))
		// `"a" and "b"` is two quoted terms, not one quoted title.
		if !strings.ContainsRune(inner, open) && !strings.ContainsRune(inner, cl) {
			return jsonx.TrimJS(inner)
		}
	}
	return s
}
